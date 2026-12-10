package auth

import (
	"context"
	"time"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/principal"
)

// storage is the persistence contract of the auth service (implemented by internal/storage/auth).
type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error

	FindCredentialByIdentity(ctx context.Context, identity string) (*authdto.UserCredential, error)
	FindCredentialByID(ctx context.Context, userID string) (*authdto.UserCredential, error)
	RegisterFailedLogin(ctx context.Context, userID string, maxFailures int, lockUntil time.Time) (*time.Time, error)
	MarkLoginSuccess(ctx context.Context, userID string, at time.Time) error
	Unlock(ctx context.Context, userID string, actorID *string) (bool, error)
	UpdatePassword(ctx context.Context, userID, hash string, mustChange bool, at time.Time, actorID *string) error

	FindPrincipal(ctx context.Context, userID, sessionID string) (*authdto.PrincipalRow, error)
	ListUserRoles(ctx context.Context, userID string) ([]principal.Role, error)
	ListUserPermissions(ctx context.Context, userID string) ([]string, error)
	ListAllPermissionCodes(ctx context.Context) ([]string, error)

	CreateSession(ctx context.Context, rec authdto.SessionRecord) error
	CreateRefreshToken(ctx context.Context, rec authdto.RefreshTokenRecord) error
	FindRefreshToken(ctx context.Context, tokenHash string) (*authdto.RefreshTokenState, error)
	RotateRefreshToken(ctx context.Context, oldTokenID string, next authdto.RefreshTokenRecord, at time.Time) error
	TouchSession(ctx context.Context, sessionID string, ip, userAgent *string, at time.Time) error
	RevokeSession(ctx context.Context, sessionID, userID, reason string, at time.Time) (bool, error)
	RevokeUserSessions(ctx context.Context, userID, reason, exceptSessionID string, at time.Time) (int64, error)
	ListActiveSessions(ctx context.Context, userID string, now time.Time) ([]authdto.SessionRecord, error)

	CreatePasswordResetToken(ctx context.Context, rec authdto.PasswordResetRecord) error
	FindPasswordResetToken(ctx context.Context, tokenHash string) (*authdto.PasswordResetRecord, error)
	MarkPasswordResetTokenUsed(ctx context.Context, tokenID string, at time.Time) error
	InvalidatePasswordResetTokens(ctx context.Context, userID string, at time.Time) error
}

// auditRecorder writes audit_log entries (implemented by internal/service/audit).
type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
