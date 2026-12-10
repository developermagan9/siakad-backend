package role

import "time"

// ---- Requests --------------------------------------------------------------------------------

// CreateRoleRequest models POST /api/v1/roles. The code is immutable after creation.
type CreateRoleRequest struct {
	Code        string   `json:"code" validate:"required,rolecode"`
	Name        string   `json:"name" validate:"required,max=100"`
	Description *string  `json:"description" validate:"omitempty,max=255"`
	Permissions []string `json:"permissions" validate:"required,max=200,dive,required,max=100"`
}

// UpdateRoleRequest models PATCH /api/v1/roles/{id} (optimistic locking via version).
type UpdateRoleRequest struct {
	Name        string   `json:"name" validate:"required,max=100"`
	Description *string  `json:"description" validate:"omitempty,max=255"`
	Permissions []string `json:"permissions" validate:"required,max=200,dive,required,max=100"`
	Version     *int64   `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

// Permission is an entry of GET /api/v1/permissions.
type Permission struct {
	Code        string `json:"code"`
	Module      string `json:"module"`
	Description string `json:"description"`
	// SelfService permissions only open the holder's own data (suffix _own). They are exempt from
	// the anti-escalation rule.
	SelfService bool `json:"selfService" db:"self_service"`
}

// Role is an entry of GET /api/v1/roles and the body of GET /api/v1/roles/{id}.
type Role struct {
	ID          string    `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	Builtin     bool      `json:"builtin"`
	Permissions []string  `json:"permissions"`
	UserCount   int       `json:"userCount"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Version     int64     `json:"version"`
}

func (Role) SchemaName() string { return "RoleDetail" }

// ---- Storage records -------------------------------------------------------------------------

// NewRecord is a role row to insert.
type NewRecord struct {
	ID          string
	Code        string
	Name        string
	Description *string
	CreatedBy   *string
}
