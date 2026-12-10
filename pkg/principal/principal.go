// Package principal describes the authenticated caller of a request. The authentication middleware
// loads it from the database on every request (so disabling a user, revoking a session, or changing
// a role takes effect immediately) and stores it in the request context.
package principal

import (
	"context"
	"slices"
)

// Role is a role assigned to a user.
type Role struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// Principal is the authenticated user plus the session the request belongs to.
type Principal struct {
	UserID             string
	SessionID          string
	Username           string
	FullName           string
	Email              *string
	Roles              []Role
	Permissions        []string // effective permissions; a super admin gets every known code
	SuperAdmin         bool
	MustChangePassword bool
}

// Has reports whether the principal holds the permission.
func (p *Principal) Has(perm string) bool {
	if p == nil {
		return false
	}
	return p.SuperAdmin || slices.Contains(p.Permissions, perm)
}

// HasAll reports whether the principal holds every permission in perms.
func (p *Principal) HasAll(perms []string) bool {
	for _, perm := range perms {
		if !p.Has(perm) {
			return false
		}
	}
	return true
}

type ctxKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// From returns the principal stored in ctx, or nil.
func From(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}
