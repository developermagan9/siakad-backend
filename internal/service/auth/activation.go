package auth

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"time"

	"go.uber.org/zap"

	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/password"
	"github.com/example/siakad-backend/pkg/reqctx"
)

// ActivationEmailAvailable reports whether new accounts can be activated by email.
func (svc *Service) ActivationEmailAvailable() bool {
	return svc.mailer != nil && svc.mailer.Enabled()
}

// PrepareActivation creates a single-use "set your password" token for a new account inside the
// caller's transaction. It returns a function that sends the email; call it only after the
// transaction has committed, so no link is mailed for an account that was rolled back.
func (svc *Service) PrepareActivation(ctx context.Context, userID string, actorID *string) (func(), error) {
	now := svc.now()
	cred, err := svc.storage.FindCredentialByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find credential: %w", err)
	}
	if cred.Email == nil || *cred.Email == "" {
		return nil, fmt.Errorf("account %s has no email", userID)
	}
	raw, digest, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	if err := svc.storage.InvalidatePasswordResetTokens(ctx, userID, now); err != nil {
		return nil, err
	}
	if err := svc.storage.CreatePasswordResetToken(ctx, authdto.PasswordResetRecord{
		ID: ids.New(), UserID: userID, TokenHash: digest, ExpiresAt: now.Add(svc.cfg.ActivationTTL),
		RequestedIP: optional(reqctx.ClientIP(ctx)),
	}); err != nil {
		return nil, err
	}
	if err := svc.recordTx(ctx, actorID, "AUTH_ACTIVATION_SENT", userID, nil, map[string]any{"email": *cred.Email}); err != nil {
		return nil, err
	}

	msg := svc.activationEmail(cred, raw)
	return func() {
		if !svc.ActivationEmailAvailable() {
			svc.log.Warn("account activation prepared but mail is disabled", zap.String("userId", userID))
			return
		}
		svc.bg.Add(1)
		go func(ctx context.Context) {
			defer svc.bg.Done()
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if err := svc.mailer.Send(ctx, msg); err != nil {
				svc.log.Error("failed to send activation email", zap.String("userId", userID), zap.Error(err))
			}
		}(reqctx.Detached(ctx))
	}, nil
}

// IssueTemporaryPassword sets a new random temporary password (must be changed at next login), ends
// every session, and returns the password so an administrator can hand it over. The caller audits.
func (svc *Service) IssueTemporaryPassword(ctx context.Context, userID string, actorID *string) (string, error) {
	cred, err := svc.storage.FindCredentialByID(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("find credential: %w", err)
	}
	plain := password.Generate(12)
	if err := svc.AdminSetPassword(ctx, userID, cred.Username, plain, actorID); err != nil {
		return "", err
	}
	return plain, nil
}

func (svc *Service) activationEmail(cred *authdto.UserCredential, rawToken string) mailer.Message {
	link := svc.cfg.FrontendBaseURL + "/reset-password?token=" + url.QueryEscape(rawToken)
	days := int(svc.cfg.ActivationTTL.Hours() / 24)
	text := fmt.Sprintf(`Halo %s,

Akun SIAKAD Universitas Sanata Dharma Anda telah dibuat.
Username: %s

Buat kata sandi Anda melalui tautan berikut (berlaku %d hari, hanya dapat dipakai satu kali):

%s

Setelah kata sandi dibuat, masuk ke SIAKAD dengan username di atas.

SIAKAD Universitas Sanata Dharma
`, cred.FullName, cred.Username, days, link)
	htmlBody := fmt.Sprintf(`<p>Halo %s,</p>
<p>Akun SIAKAD Universitas Sanata Dharma Anda telah dibuat.<br>Username: <strong>%s</strong></p>
<p>Buat kata sandi Anda melalui tombol berikut (berlaku %d hari, hanya dapat dipakai satu kali):</p>
<p><a href="%s" style="display:inline-block;padding:10px 18px;background:#800000;color:#ffffff;text-decoration:none;border-radius:6px">Buat kata sandi</a></p>
<p>Atau salin tautan ini ke browser:<br><span style="word-break:break-all">%s</span></p>
<p>SIAKAD Universitas Sanata Dharma</p>`,
		html.EscapeString(cred.FullName), html.EscapeString(cred.Username), days,
		html.EscapeString(link), html.EscapeString(link))
	return mailer.Message{To: *cred.Email, Subject: "Aktivasi akun SIAKAD", Text: text, HTML: htmlBody}
}
