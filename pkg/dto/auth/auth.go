package auth

import (
	"time"

	"github.com/example/siakad-backend/pkg/principal"
)

// ---- Requests --------------------------------------------------------------------------------

// LoginRequest models POST /api/v1/auth/login. Username accepts username, NIM/NIP, or email.
type LoginRequest struct {
	Username string `json:"username" validate:"required,max=254"`
	Password string `json:"password" validate:"required,max=128"`
}

// ChangePasswordRequest models POST /api/v1/me/password.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword" validate:"required,max=128"`
	NewPassword     string `json:"newPassword" validate:"required,max=128"`
}

// ForgotPasswordRequest models POST /api/v1/auth/password/forgot.
type ForgotPasswordRequest struct {
	Identity string `json:"identity" validate:"required,max=254"`
}

// ResetPasswordRequest models POST /api/v1/auth/password/reset.
type ResetPasswordRequest struct {
	Token       string `json:"token" validate:"required,max=200"`
	NewPassword string `json:"newPassword" validate:"required,max=128"`
}

// ---- Responses -------------------------------------------------------------------------------

// UserInfo is the current user with effective roles and permissions (GET /me, login, refresh).
type UserInfo struct {
	ID                 string           `json:"id"`
	Username           string           `json:"username"`
	Email              *string          `json:"email"`
	FullName           string           `json:"fullName"`
	Roles              []principal.Role `json:"roles"`
	Permissions        []string         `json:"permissions"`
	MustChangePassword bool             `json:"mustChangePassword"`
	// StudentID is set when the account belongs to a student (self-service menu & pages).
	StudentID *string `json:"studentId"`
}

// AuthResponse models POST /auth/login and /auth/refresh. The refresh token is only ever sent as an
// HttpOnly cookie, never in the body.
type AuthResponse struct {
	AccessToken string   `json:"accessToken"`
	TokenType   string   `json:"tokenType"`
	ExpiresIn   int      `json:"expiresIn"`
	User        UserInfo `json:"user"`
}

// SessionInfo is one active login (device/browser) of a user.
type SessionInfo struct {
	ID         string    `json:"id"`
	IPAddress  *string   `json:"ipAddress"`
	UserAgent  *string   `json:"userAgent"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Current    bool      `json:"current"`
}

// RevokeResult reports how many sessions were revoked.
type RevokeResult struct {
	Revoked int64 `json:"revoked"`
}

// MessageResponse is a simple acknowledgement.
type MessageResponse struct {
	Message string `json:"message"`
}

// ---- Storage records -------------------------------------------------------------------------

// UserCredential is what login needs to know about a user.
type UserCredential struct {
	ID                 string
	Username           string
	Email              *string
	FullName           string
	PasswordHash       string
	Status             string
	MustChangePassword bool
	FailedLoginCount   int
	LockedUntil        *time.Time
}

// PrincipalRow joins a user with one of their sessions.
type PrincipalRow struct {
	UserID             string
	Username           string
	Email              *string
	FullName           string
	Status             string
	MustChangePassword bool
	SessionExpiresAt   time.Time
	SessionRevokedAt   *time.Time
	StudentID          *string
}

// SessionRecord is a user_session row.
type SessionRecord struct {
	ID         string
	UserID     string
	IPAddress  *string
	UserAgent  *string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// RefreshTokenRecord is a new refresh_token row.
type RefreshTokenRecord struct {
	ID        string
	SessionID string
	TokenHash string
	ExpiresAt time.Time
}

// RefreshTokenState is a refresh token joined with its session.
type RefreshTokenState struct {
	TokenID          string
	SessionID        string
	UserID           string
	TokenExpiresAt   time.Time
	RotatedAt        *time.Time
	SessionExpiresAt time.Time
	SessionRevokedAt *time.Time
}

// PasswordResetRecord is a password_reset_token row.
type PasswordResetRecord struct {
	ID          string
	UserID      string
	TokenHash   string
	ExpiresAt   time.Time
	UsedAt      *time.Time
	RequestedIP *string
}

// Session revoke reasons (user_session.revoke_reason).
const (
	RevokeLogout          = "LOGOUT"
	RevokeByUser          = "USER_REVOKED"
	RevokeByAdmin         = "ADMIN_REVOKED"
	RevokePasswordChanged = "PASSWORD_CHANGED"
	RevokePasswordReset   = "PASSWORD_RESET"
	RevokeUserDisabled    = "USER_DISABLED"
	RevokeReuseDetected   = "REUSE_DETECTED"
)

// User statuses (app_user.status).
const (
	StatusActive   = "ACTIVE"
	StatusDisabled = "DISABLED"
)
