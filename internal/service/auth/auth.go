// Package auth implements login, session refresh/rotation, logout, the request principal, password
// change/reset, and session management.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	authstorage "github.com/example/siakad-backend/internal/storage/auth"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/jwtauth"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/password"
	"github.com/example/siakad-backend/pkg/ratelimit"
	"github.com/example/siakad-backend/pkg/reqctx"
)

const (
	Module      = "Auth"
	entityUser  = "app_user"
	maxUALength = 255
)

// Rate-limit rules (on top of the per-account lockout stored in the database).
var (
	ruleLoginIPIdentity = ratelimit.Rule{Name: "login-ip-identity", Max: 10, Window: 5 * time.Minute}
	ruleLoginIP         = ratelimit.Rule{Name: "login-ip", Max: 100, Window: 15 * time.Minute}
	ruleForgotIP        = ratelimit.Rule{Name: "forgot-ip", Max: 10, Window: 15 * time.Minute}
	ruleForgotIdentity  = ratelimit.Rule{Name: "forgot-identity", Max: 3, Window: 15 * time.Minute}
	ruleResetIP         = ratelimit.Rule{Name: "reset-ip", Max: 20, Window: 15 * time.Minute}
	ruleChangePassword  = ratelimit.Rule{Name: "change-password", Max: 5, Window: 15 * time.Minute}
)

// Config holds auth timings and limits.
type Config struct {
	AccessTTL         time.Duration
	RefreshTTL        time.Duration
	SessionMaxAge     time.Duration
	RefreshReuseGrace time.Duration
	MaxFailedLogins   int
	LockoutDuration   time.Duration
	PasswordResetTTL  time.Duration
	ActivationTTL     time.Duration
	FrontendBaseURL   string
}

// Deps are the collaborators of the auth service.
type Deps struct {
	Log       *logger.Logger
	TokenAuth *jwtauth.JWTAuth
	Limiter   ratelimit.Counter
	Mailer    mailer.Mailer
	Audit     auditRecorder
	// Now overrides the clock (tests). Defaults to time.Now in UTC.
	Now func() time.Time
}

// Service implements authentication and session management.
type Service struct {
	cfg       Config
	log       *logger.Logger
	storage   storage
	tokenAuth *jwtauth.JWTAuth
	limiter   ratelimit.Counter
	mailer    mailer.Mailer
	audit     auditRecorder
	now       func() time.Time
	dummyHash string
	bg        sync.WaitGroup
}

// SessionResult is a successful login/refresh: the JSON body plus the refresh token, which the HTTP
// layer sets as an HttpOnly cookie.
type SessionResult struct {
	Response         authdto.AuthResponse
	RefreshToken     string
	RefreshExpiresAt time.Time
}

// NewService constructs the auth Service backed by MySQL storage.
func NewService(cfg Config, storageDB *mysqldb.Storage, deps Deps) *Service {
	return NewServiceWithStorage(cfg, authstorage.NewStorage(storageDB), deps)
}

// NewServiceWithStorage constructs the auth Service with an injected storage (tests).
func NewServiceWithStorage(cfg Config, store storage, deps Deps) *Service {
	if cfg.AccessTTL <= 0 {
		cfg.AccessTTL = 15 * time.Minute
	}
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 7 * 24 * time.Hour
	}
	if cfg.SessionMaxAge <= 0 {
		cfg.SessionMaxAge = 30 * 24 * time.Hour
	}
	if cfg.MaxFailedLogins <= 0 {
		cfg.MaxFailedLogins = 5
	}
	if cfg.LockoutDuration <= 0 {
		cfg.LockoutDuration = 15 * time.Minute
	}
	if cfg.PasswordResetTTL <= 0 {
		cfg.PasswordResetTTL = 30 * time.Minute
	}
	if cfg.ActivationTTL <= 0 {
		cfg.ActivationTTL = 7 * 24 * time.Hour
	}
	now := deps.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	limiter := deps.Limiter
	if limiter == nil {
		limiter = ratelimit.NewMemory()
	}
	log := deps.Log
	if log == nil {
		log = logger.NewNop()
	}
	// Verified against unknown usernames so "no such user" takes as long as "wrong password".
	dummy, _ := password.Hash("timing-equaliser-not-a-real-password-1")
	return &Service{
		cfg:       cfg,
		log:       log.WithModule("service", Module),
		storage:   store,
		tokenAuth: deps.TokenAuth,
		limiter:   limiter,
		mailer:    deps.Mailer,
		audit:     deps.Audit,
		now:       now,
		dummyHash: dummy,
	}
}

// AccessTTL returns the access token lifetime.
func (svc *Service) AccessTTL() time.Duration { return svc.cfg.AccessTTL }

// Wait blocks until background work (email delivery) has finished. Used by tests and shutdown.
func (svc *Service) Wait() { svc.bg.Wait() }

// ---- Login -----------------------------------------------------------------------------------

// Login authenticates by username (NIM/NIP) or email and opens a new session.
func (svc *Service) Login(ctx context.Context, req authdto.LoginRequest) (*SessionResult, error) {
	now := svc.now()
	identity := strings.TrimSpace(req.Username)
	ip := reqctx.ClientIP(ctx)
	ipIdentityKey := ip + "|" + strings.ToLower(identity)

	if svc.blocked(ctx, ruleLoginIPIdentity, ipIdentityKey) || svc.blocked(ctx, ruleLoginIP, ip) {
		svc.record(ctx, nil, "AUTH_LOGIN_RATE_LIMITED", identity, nil, nil)
		return nil, apperror.TooManyRequests("AUTH_RATE_LIMITED",
			"Terlalu banyak percobaan masuk yang gagal. Silakan coba beberapa menit lagi.")
	}

	cred, err := svc.storage.FindCredentialByIdentity(ctx, identity)
	if errors.Is(err, authstorage.ErrUserNotFound) {
		_, _ = password.Verify(req.Password, svc.dummyHash)
		svc.hitLoginLimits(ctx, ip, ipIdentityKey)
		svc.record(ctx, nil, "AUTH_LOGIN_FAILED", identity, nil, map[string]any{"reason": "user_not_found"})
		return nil, invalidCredentials()
	}
	if err != nil {
		return nil, fmt.Errorf("find credential: %w", err)
	}

	// A locked account is rejected before the password is checked, so guessing cannot continue.
	if cred.LockedUntil != nil && now.Before(*cred.LockedUntil) {
		svc.record(ctx, &cred.ID, "AUTH_LOGIN_LOCKED", cred.ID, nil, nil)
		return nil, accountLocked(*cred.LockedUntil, now)
	}

	ok, verifyErr := password.Verify(req.Password, cred.PasswordHash)
	if verifyErr != nil {
		svc.log.Warn("invalid password hash format", zap.String("userId", cred.ID), zap.Error(verifyErr))
	}
	if !ok {
		svc.hitLoginLimits(ctx, ip, ipIdentityKey)
		lockedUntil, lockErr := svc.storage.RegisterFailedLogin(ctx, cred.ID, svc.cfg.MaxFailedLogins, now.Add(svc.cfg.LockoutDuration))
		if lockErr != nil {
			svc.log.Error("failed to register failed login", zap.String("userId", cred.ID), zap.Error(lockErr))
		}
		if lockedUntil != nil {
			svc.record(ctx, &cred.ID, "AUTH_ACCOUNT_LOCKED", cred.ID, nil, map[string]any{"lockedUntil": lockedUntil})
			return nil, accountLocked(*lockedUntil, now)
		}
		svc.record(ctx, &cred.ID, "AUTH_LOGIN_FAILED", cred.ID, nil, map[string]any{"reason": "wrong_password"})
		return nil, invalidCredentials()
	}

	if cred.Status != authdto.StatusActive {
		svc.record(ctx, &cred.ID, "AUTH_LOGIN_BLOCKED", cred.ID, nil, map[string]any{"status": cred.Status})
		return nil, apperror.Forbidden("AUTH_ACCOUNT_DISABLED",
			"Akun Anda dinonaktifkan. Hubungi administrator.")
	}

	_ = svc.limiter.Reset(ctx, ruleLoginIPIdentity, ipIdentityKey)

	sessionID := ids.New()
	rawRefresh, refreshHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	sessionExpires := now.Add(svc.cfg.SessionMaxAge)
	refreshExpires := minTime(now.Add(svc.cfg.RefreshTTL), sessionExpires)

	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.MarkLoginSuccess(ctx, cred.ID, now); err != nil {
			return err
		}
		if err := svc.storage.CreateSession(ctx, authdto.SessionRecord{
			ID:         sessionID,
			UserID:     cred.ID,
			IPAddress:  optional(ip),
			UserAgent:  optional(truncate(reqctx.UserAgent(ctx), maxUALength)),
			CreatedAt:  now,
			LastSeenAt: now,
			ExpiresAt:  sessionExpires,
		}); err != nil {
			return err
		}
		if err := svc.storage.CreateRefreshToken(ctx, authdto.RefreshTokenRecord{
			ID: ids.New(), SessionID: sessionID, TokenHash: refreshHash, ExpiresAt: refreshExpires,
		}); err != nil {
			return err
		}
		return svc.recordTx(ctx, &cred.ID, "AUTH_LOGIN_SUCCESS", cred.ID, nil, map[string]any{"sessionId": sessionID})
	})
	if err != nil {
		return nil, fmt.Errorf("open session: %w", err)
	}

	return svc.sessionResult(ctx, cred.ID, sessionID, rawRefresh, refreshExpires)
}

// ---- Refresh ---------------------------------------------------------------------------------

// Refresh rotates the refresh token and issues a new access token.
//
// Reusing an already-rotated token normally means it was stolen, so the whole session is revoked.
// The exception is a reuse within RefreshReuseGrace (two browser tabs refreshing at the same moment
// with the same cookie): that returns 409 AUTH_REFRESH_STALE without revoking anything, and the
// client simply retries with the newer cookie.
func (svc *Service) Refresh(ctx context.Context, rawRefresh string) (*SessionResult, error) {
	now := svc.now()
	if strings.TrimSpace(rawRefresh) == "" {
		return nil, apperror.Unauthorized("AUTH_REFRESH_MISSING", "Sesi tidak ditemukan. Silakan masuk kembali.")
	}

	state, err := svc.storage.FindRefreshToken(ctx, hashToken(rawRefresh))
	if errors.Is(err, authstorage.ErrRefreshTokenNotFound) {
		return nil, apperror.Unauthorized("AUTH_REFRESH_INVALID", "Sesi tidak valid. Silakan masuk kembali.")
	}
	if err != nil {
		return nil, fmt.Errorf("find refresh token: %w", err)
	}
	if state.SessionRevokedAt != nil {
		return nil, sessionRevoked()
	}
	if state.RotatedAt != nil {
		if now.Sub(*state.RotatedAt) <= svc.cfg.RefreshReuseGrace {
			return nil, refreshStale()
		}
		if _, err := svc.storage.RevokeSession(ctx, state.SessionID, "", authdto.RevokeReuseDetected, now); err != nil {
			svc.log.Error("failed to revoke session after refresh token reuse", zap.Error(err))
		}
		svc.record(ctx, &state.UserID, "AUTH_REFRESH_REUSED", state.UserID, nil, map[string]any{"sessionId": state.SessionID})
		return nil, apperror.Unauthorized("AUTH_REFRESH_REUSED",
			"Sesi dihentikan karena terdeteksi pemakaian ulang token. Silakan masuk kembali.")
	}
	if !now.Before(state.TokenExpiresAt) || !now.Before(state.SessionExpiresAt) {
		return nil, apperror.Unauthorized("AUTH_SESSION_EXPIRED", "Sesi Anda telah berakhir. Silakan masuk kembali.")
	}

	cred, err := svc.storage.FindCredentialByID(ctx, state.UserID)
	if err != nil {
		return nil, fmt.Errorf("find credential: %w", err)
	}
	if cred.Status != authdto.StatusActive {
		_, _ = svc.storage.RevokeSession(ctx, state.SessionID, "", authdto.RevokeUserDisabled, now)
		return nil, accountDisabledSession()
	}

	rawNext, nextHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	refreshExpires := minTime(now.Add(svc.cfg.RefreshTTL), state.SessionExpiresAt)
	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.RotateRefreshToken(ctx, state.TokenID, authdto.RefreshTokenRecord{
			ID: ids.New(), SessionID: state.SessionID, TokenHash: nextHash, ExpiresAt: refreshExpires,
		}, now); err != nil {
			return err
		}
		return svc.storage.TouchSession(ctx, state.SessionID,
			optional(reqctx.ClientIP(ctx)), optional(truncate(reqctx.UserAgent(ctx), maxUALength)), now)
	})
	if errors.Is(err, authstorage.ErrRefreshTokenRotated) {
		return nil, refreshStale()
	}
	if err != nil {
		return nil, fmt.Errorf("rotate refresh token: %w", err)
	}

	return svc.sessionResult(ctx, state.UserID, state.SessionID, rawNext, refreshExpires)
}

// ---- Logout ----------------------------------------------------------------------------------

// Logout revokes the session identified by the refresh token cookie, or by the access token when
// there is no cookie. It never fails from the caller's point of view.
func (svc *Service) Logout(ctx context.Context, rawRefresh string, claims *jwtauth.Claims) {
	now := svc.now()
	var userID, sessionID string
	if strings.TrimSpace(rawRefresh) != "" {
		if state, err := svc.storage.FindRefreshToken(ctx, hashToken(rawRefresh)); err == nil {
			userID, sessionID = state.UserID, state.SessionID
		}
	}
	if sessionID == "" && claims != nil {
		userID, sessionID = claims.UserID, claims.SessionID
	}
	if sessionID == "" {
		return
	}
	revoked, err := svc.storage.RevokeSession(ctx, sessionID, userID, authdto.RevokeLogout, now)
	if err != nil {
		svc.log.Warn("failed to revoke session on logout", zap.Error(err))
		return
	}
	if revoked {
		svc.record(ctx, &userID, "AUTH_LOGOUT", userID, nil, map[string]any{"sessionId": sessionID})
	}
}

// ---- Helpers ---------------------------------------------------------------------------------

func (svc *Service) sessionResult(ctx context.Context, userID, sessionID, rawRefresh string, refreshExpires time.Time) (*SessionResult, error) {
	p, err := svc.LoadPrincipal(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	token, err := svc.tokenAuth.Issue(userID, p.Username, sessionID, ids.New(), svc.now(), svc.cfg.AccessTTL)
	if err != nil {
		return nil, fmt.Errorf("issue access token: %w", err)
	}
	return &SessionResult{
		Response: authdto.AuthResponse{
			AccessToken: token,
			TokenType:   "Bearer",
			ExpiresIn:   int(svc.cfg.AccessTTL.Seconds()),
			User:        UserInfo(p),
		},
		RefreshToken:     rawRefresh,
		RefreshExpiresAt: refreshExpires,
	}, nil
}

func (svc *Service) blocked(ctx context.Context, rule ratelimit.Rule, key string) bool {
	blocked, err := svc.limiter.Blocked(ctx, rule, key)
	if err != nil {
		// Fail open on limiter outage (e.g. Redis down); the per-account lockout still applies.
		svc.log.Warn("rate limiter unavailable", zap.String("rule", rule.Name), zap.Error(err))
		return false
	}
	return blocked
}

func (svc *Service) hit(ctx context.Context, rule ratelimit.Rule, key string) {
	if err := svc.limiter.Hit(ctx, rule, key); err != nil {
		svc.log.Warn("rate limiter unavailable", zap.String("rule", rule.Name), zap.Error(err))
	}
}

func (svc *Service) hitLoginLimits(ctx context.Context, ip, ipIdentityKey string) {
	svc.hit(ctx, ruleLoginIPIdentity, ipIdentityKey)
	svc.hit(ctx, ruleLoginIP, ip)
}

// record writes an audit entry outside any transaction; failures are logged, not returned.
func (svc *Service) record(ctx context.Context, actorID *string, action, entityID string, before, after any) {
	if err := svc.recordTx(ctx, actorID, action, entityID, before, after); err != nil {
		svc.log.Warn("failed to write audit log", zap.String("action", action), zap.Error(err))
	}
}

// recordTx writes an audit entry and returns the error so a surrounding transaction rolls back.
func (svc *Service) recordTx(ctx context.Context, actorID *string, action, entityID string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{
		ActorID: actorID, Action: action, Entity: entityUser, EntityID: entityID, Before: before, After: after,
	})
}

func invalidCredentials() *apperror.Error {
	return apperror.Unauthorized("AUTH_INVALID_CREDENTIALS", "Username atau kata sandi salah.")
}

func accountLocked(until, now time.Time) *apperror.Error {
	minutes := int(math.Ceil(until.Sub(now).Minutes()))
	if minutes < 1 {
		minutes = 1
	}
	return apperror.Forbidden("AUTH_ACCOUNT_LOCKED", fmt.Sprintf(
		"Akun terkunci sementara karena terlalu banyak percobaan masuk yang gagal. Coba lagi dalam %d menit atau hubungi administrator.",
		minutes))
}

func sessionRevoked() *apperror.Error {
	return apperror.Unauthorized("AUTH_SESSION_REVOKED", "Sesi Anda telah diakhiri. Silakan masuk kembali.")
}

func accountDisabledSession() *apperror.Error {
	return apperror.Unauthorized("AUTH_ACCOUNT_DISABLED", "Akun Anda dinonaktifkan. Hubungi administrator.")
}

func refreshStale() *apperror.Error {
	return apperror.Conflict("AUTH_REFRESH_STALE", "Sesi baru saja diperbarui di tab lain. Coba lagi.")
}

// newOpaqueToken returns a random 256-bit token and its SHA-256 hex digest (only the digest is stored).
func newOpaqueToken() (raw, digest string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashToken(raw), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
