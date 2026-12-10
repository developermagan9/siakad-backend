package auth

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"

	authstorage "github.com/example/siakad-backend/internal/storage/auth"
	"github.com/example/siakad-backend/pkg/apperror"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/password"
	"github.com/example/siakad-backend/pkg/principal"
	"github.com/example/siakad-backend/pkg/reqctx"
)

// ChangePassword changes the caller's password. Every other session of the user is ended; the
// current one stays signed in. It also clears the "must change password" flag.
func (svc *Service) ChangePassword(ctx context.Context, p *principal.Principal, req authdto.ChangePasswordRequest) error {
	now := svc.now()
	if svc.blocked(ctx, ruleChangePassword, p.UserID) {
		return apperror.TooManyRequests("AUTH_RATE_LIMITED",
			"Terlalu banyak percobaan. Silakan coba beberapa menit lagi.")
	}
	cred, err := svc.storage.FindCredentialByID(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("find credential: %w", err)
	}
	if ok, _ := password.Verify(req.CurrentPassword, cred.PasswordHash); !ok {
		svc.hit(ctx, ruleChangePassword, p.UserID)
		return apperror.FieldInvalid("currentPassword", "Kata sandi saat ini salah.")
	}
	if msg := password.CheckPolicy(req.NewPassword, cred.Username); msg != "" {
		return apperror.FieldInvalid("newPassword", msg)
	}
	if req.NewPassword == req.CurrentPassword {
		return apperror.FieldInvalid("newPassword", "Kata sandi baru harus berbeda dari kata sandi saat ini.")
	}
	hash, err := password.Hash(req.NewPassword)
	if err != nil {
		return err
	}
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.UpdatePassword(ctx, p.UserID, hash, false, now, &p.UserID); err != nil {
			return err
		}
		revoked, err := svc.storage.RevokeUserSessions(ctx, p.UserID, authdto.RevokePasswordChanged, p.SessionID, now)
		if err != nil {
			return err
		}
		if err := svc.storage.InvalidatePasswordResetTokens(ctx, p.UserID, now); err != nil {
			return err
		}
		return svc.recordTx(ctx, &p.UserID, "AUTH_PASSWORD_CHANGED", p.UserID, nil,
			map[string]any{"otherSessionsRevoked": revoked, "wasForced": cred.MustChangePassword})
	})
}

// AdminSetPassword sets a temporary password chosen by an administrator: the user must change it at
// next login and every session is ended. The caller (user module) checks permissions and audits.
func (svc *Service) AdminSetPassword(ctx context.Context, userID, username, newPassword string, actorID *string) error {
	if msg := password.CheckPolicy(newPassword, username); msg != "" {
		return apperror.FieldInvalid("newPassword", msg)
	}
	hash, err := password.Hash(newPassword)
	if err != nil {
		return err
	}
	now := svc.now()
	if err := svc.storage.UpdatePassword(ctx, userID, hash, true, now, actorID); err != nil {
		return err
	}
	if _, err := svc.storage.RevokeUserSessions(ctx, userID, authdto.RevokePasswordReset, "", now); err != nil {
		return err
	}
	return svc.storage.InvalidatePasswordResetTokens(ctx, userID, now)
}

// forgotPasswordMessage is returned whether or not the account exists, so the endpoint cannot be
// used to discover which usernames/emails are registered.
const forgotPasswordMessage = "Jika akun ditemukan dan memiliki email terdaftar, tautan untuk mengatur ulang kata sandi telah dikirim. Periksa kotak masuk Anda."

// ForgotPassword emails a single-use reset link to the account's address.
func (svc *Service) ForgotPassword(ctx context.Context, identity string) (string, error) {
	now := svc.now()
	identity = strings.TrimSpace(identity)
	ip := reqctx.ClientIP(ctx)
	if svc.blocked(ctx, ruleForgotIP, ip) {
		return "", apperror.TooManyRequests("AUTH_RATE_LIMITED",
			"Terlalu banyak permintaan reset kata sandi. Silakan coba beberapa menit lagi.")
	}
	svc.hit(ctx, ruleForgotIP, ip)
	if svc.blocked(ctx, ruleForgotIdentity, identity) {
		return forgotPasswordMessage, nil
	}
	svc.hit(ctx, ruleForgotIdentity, identity)

	cred, err := svc.storage.FindCredentialByIdentity(ctx, identity)
	if errors.Is(err, authstorage.ErrUserNotFound) {
		return forgotPasswordMessage, nil
	}
	if err != nil {
		return "", fmt.Errorf("find credential: %w", err)
	}
	if cred.Status != authdto.StatusActive || cred.Email == nil || *cred.Email == "" {
		reason := "no_email"
		if cred.Status != authdto.StatusActive {
			reason = "inactive"
		}
		svc.record(ctx, &cred.ID, "AUTH_PASSWORD_RESET_REQUESTED", cred.ID, nil,
			map[string]any{"sent": false, "reason": reason})
		return forgotPasswordMessage, nil
	}
	if svc.mailer == nil || !svc.mailer.Enabled() {
		svc.log.Warn("password reset requested but mail is disabled", zap.String("userId", cred.ID))
		return forgotPasswordMessage, nil
	}

	raw, digest, err := newOpaqueToken()
	if err != nil {
		return "", err
	}
	expires := now.Add(svc.cfg.PasswordResetTTL)
	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.InvalidatePasswordResetTokens(ctx, cred.ID, now); err != nil {
			return err
		}
		if err := svc.storage.CreatePasswordResetToken(ctx, authdto.PasswordResetRecord{
			ID: ids.New(), UserID: cred.ID, TokenHash: digest, ExpiresAt: expires, RequestedIP: optional(ip),
		}); err != nil {
			return err
		}
		return svc.recordTx(ctx, &cred.ID, "AUTH_PASSWORD_RESET_REQUESTED", cred.ID, nil, map[string]any{"sent": true})
	})
	if err != nil {
		return "", fmt.Errorf("create reset token: %w", err)
	}

	// Sent in the background so the response time does not reveal whether the account exists.
	msg := svc.resetEmail(cred, raw)
	svc.bg.Add(1)
	go func(ctx context.Context) {
		defer svc.bg.Done()
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := svc.mailer.Send(ctx, msg); err != nil {
			svc.log.Error("failed to send password reset email", zap.String("userId", cred.ID), zap.Error(err))
		}
	}(reqctx.Detached(ctx))
	return forgotPasswordMessage, nil
}

// ResetPassword sets a new password using a token from the reset email. All sessions are ended.
func (svc *Service) ResetPassword(ctx context.Context, req authdto.ResetPasswordRequest) error {
	now := svc.now()
	ip := reqctx.ClientIP(ctx)
	if svc.blocked(ctx, ruleResetIP, ip) {
		return apperror.TooManyRequests("AUTH_RATE_LIMITED", "Terlalu banyak percobaan. Silakan coba beberapa menit lagi.")
	}
	svc.hit(ctx, ruleResetIP, ip)

	invalid := apperror.BadRequest("AUTH_RESET_TOKEN_INVALID",
		"Tautan reset kata sandi tidak valid atau sudah kedaluwarsa. Silakan minta tautan baru.")
	rec, err := svc.storage.FindPasswordResetToken(ctx, hashToken(strings.TrimSpace(req.Token)))
	if errors.Is(err, authstorage.ErrResetTokenNotFound) {
		return invalid
	}
	if err != nil {
		return fmt.Errorf("find reset token: %w", err)
	}
	if rec.UsedAt != nil || !now.Before(rec.ExpiresAt) {
		return invalid
	}
	cred, err := svc.storage.FindCredentialByID(ctx, rec.UserID)
	if err != nil {
		return fmt.Errorf("find credential: %w", err)
	}
	if cred.Status != authdto.StatusActive {
		return invalid
	}
	if msg := password.CheckPolicy(req.NewPassword, cred.Username); msg != "" {
		return apperror.FieldInvalid("newPassword", msg)
	}
	hash, err := password.Hash(req.NewPassword)
	if err != nil {
		return err
	}
	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.MarkPasswordResetTokenUsed(ctx, rec.ID, now); err != nil {
			return err
		}
		if err := svc.storage.UpdatePassword(ctx, cred.ID, hash, false, now, &cred.ID); err != nil {
			return err
		}
		if _, err := svc.storage.RevokeUserSessions(ctx, cred.ID, authdto.RevokePasswordReset, "", now); err != nil {
			return err
		}
		if err := svc.storage.InvalidatePasswordResetTokens(ctx, cred.ID, now); err != nil {
			return err
		}
		return svc.recordTx(ctx, &cred.ID, "AUTH_PASSWORD_RESET", cred.ID, nil, nil)
	})
	if errors.Is(err, authstorage.ErrResetTokenAlreadyUsed) {
		return invalid
	}
	return err
}

func (svc *Service) resetEmail(cred *authdto.UserCredential, rawToken string) mailer.Message {
	link := svc.cfg.FrontendBaseURL + "/reset-password?token=" + url.QueryEscape(rawToken)
	minutes := int(svc.cfg.PasswordResetTTL.Minutes())
	text := fmt.Sprintf(`Halo %s,

Kami menerima permintaan untuk mengatur ulang kata sandi akun SIAKAD Anda (%s).
Buka tautan berikut dalam %d menit untuk membuat kata sandi baru:

%s

Tautan hanya dapat dipakai satu kali. Jika Anda tidak meminta reset kata sandi, abaikan email ini;
kata sandi Anda tidak berubah.

SIAKAD Universitas Sanata Dharma
`, cred.FullName, cred.Username, minutes, link)
	htmlBody := fmt.Sprintf(`<p>Halo %s,</p>
<p>Kami menerima permintaan untuk mengatur ulang kata sandi akun SIAKAD Anda (<strong>%s</strong>).
Klik tombol berikut dalam %d menit untuk membuat kata sandi baru:</p>
<p><a href="%s" style="display:inline-block;padding:10px 18px;background:#800000;color:#ffffff;text-decoration:none;border-radius:6px">Atur ulang kata sandi</a></p>
<p>Atau salin tautan ini ke browser:<br><span style="word-break:break-all">%s</span></p>
<p>Tautan hanya dapat dipakai satu kali. Jika Anda tidak meminta reset kata sandi, abaikan email ini; kata sandi Anda tidak berubah.</p>
<p>SIAKAD Universitas Sanata Dharma</p>`,
		html.EscapeString(cred.FullName), html.EscapeString(cred.Username), minutes,
		html.EscapeString(link), html.EscapeString(link))
	return mailer.Message{
		To:      *cred.Email,
		Subject: "Atur ulang kata sandi SIAKAD",
		Text:    text,
		HTML:    htmlBody,
	}
}
