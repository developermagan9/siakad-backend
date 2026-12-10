package user

import (
	"time"

	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/principal"
)

type UserStatus string

func (UserStatus) Enum() []any { return []any{"ACTIVE", "DISABLED"} }

// ---- Requests --------------------------------------------------------------------------------

// CreateUserRequest models POST /api/v1/users. The password is temporary: the user must change it
// at first login.
type CreateUserRequest struct {
	Username string   `json:"username" validate:"required,username"`
	FullName string   `json:"fullName" validate:"required,max=150"`
	Email    *string  `json:"email" validate:"omitempty,email,max=254"`
	Password string   `json:"password" validate:"required,max=128"`
	RoleIDs  []string `json:"roleIds" validate:"max=20,dive,uuid"`
}

// UpdateUserRequest models PATCH /api/v1/users/{id} (optimistic locking via version).
type UpdateUserRequest struct {
	Username string  `json:"username" validate:"required,username"`
	FullName string  `json:"fullName" validate:"required,max=150"`
	Email    *string `json:"email" validate:"omitempty,email,max=254"`
	Version  *int64  `json:"version" validate:"required"`
}

// SetRolesRequest models PUT /api/v1/users/{id}/roles. An empty list removes every role.
type SetRolesRequest struct {
	RoleIDs []string `json:"roleIds" validate:"required,max=20,dive,uuid"`
}

// SetStatusRequest models PUT /api/v1/users/{id}/status.
type SetStatusRequest struct {
	Status UserStatus `json:"status" validate:"required,oneof=ACTIVE DISABLED"`
}

// AdminResetPasswordRequest models POST /api/v1/users/{id}/reset-password.
type AdminResetPasswordRequest struct {
	NewPassword string `json:"newPassword" validate:"required,max=128"`
}

// ---- Responses -------------------------------------------------------------------------------

// Summary is one row of GET /api/v1/users.
type Summary struct {
	ID                 string           `json:"id"`
	Username           string           `json:"username"`
	FullName           string           `json:"fullName"`
	Email              *string          `json:"email"`
	Status             UserStatus       `json:"status"`
	Locked             bool             `json:"locked"`
	LockedUntil        *time.Time       `json:"lockedUntil"`
	MustChangePassword bool             `json:"mustChangePassword"`
	Roles              []principal.Role `json:"roles"`
	LastLoginAt        *time.Time       `json:"lastLoginAt"`
	CreatedAt          time.Time        `json:"createdAt"`
}

func (Summary) SchemaName() string { return "UserSummary" }

// Detail is GET /api/v1/users/{id}.
type Detail struct {
	Summary
	PasswordChangedAt *time.Time `json:"passwordChangedAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	Version           int64      `json:"version"`
}

func (Detail) SchemaName() string { return "UserDetail" }

type ListQuery struct {
	pagination.Query
	Status string `query:"status" enum:"ACTIVE,DISABLED,LOCKED"`
	RoleID string `query:"roleId" format:"uuid"`
}

// ---- Storage records -------------------------------------------------------------------------

// Row is an app_user row (without the password hash).
type Row struct {
	ID                 string
	Username           string
	FullName           string
	Email              *string
	Status             string
	MustChangePassword bool
	LockedUntil        *time.Time
	LastLoginAt        *time.Time
	PasswordChangedAt  *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	Version            int64
}

// ListFilter narrows GET /api/v1/users. Status may be ACTIVE, DISABLED, or LOCKED.
type ListFilter struct {
	Page   pagination.Params
	Status string
	RoleID string
	Now    time.Time
}

// NewRecord is an app_user row to insert.
type NewRecord struct {
	ID                 string
	Username           string
	FullName           string
	Email              *string
	PasswordHash       string
	MustChangePassword bool
	CreatedBy          *string
}

// RoleGrant is a role with the permissions an actor must hold to assign it (self-service
// permissions excluded).
type RoleGrant struct {
	ID          string
	Code        string
	Name        string
	Builtin     bool
	Permissions []string
}

// LinkedAccount describes an account created on behalf of another module (e.g. a student record).
type LinkedAccount struct {
	Username string
	FullName string
	Email    *string
	RoleCode string
}

// Status filter values accepted by GET /api/v1/users.
const (
	FilterActive   = "ACTIVE"
	FilterDisabled = "DISABLED"
	FilterLocked   = "LOCKED"
)
