package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"

	authstorage "github.com/example/siakad-backend/internal/storage/auth"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// LoadPrincipal builds the request principal for a verified access token. It runs on every
// authenticated request, so a revoked session, a disabled account, or a role change takes effect
// immediately instead of when the 15-minute access token expires.
func (svc *Service) LoadPrincipal(ctx context.Context, userID, sessionID string) (*principal.Principal, error) {
	row, err := svc.storage.FindPrincipal(ctx, userID, sessionID)
	if errors.Is(err, authstorage.ErrSessionNotFound) {
		return nil, sessionRevoked()
	}
	if err != nil {
		return nil, fmt.Errorf("find principal: %w", err)
	}
	if row.SessionRevokedAt != nil {
		return nil, sessionRevoked()
	}
	if !svc.now().Before(row.SessionExpiresAt) {
		return nil, sessionExpired()
	}
	if row.Status != authdto.StatusActive {
		return nil, accountDisabledSession()
	}

	roles, err := svc.storage.ListUserRoles(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	superAdmin := slices.ContainsFunc(roles, func(r principal.Role) bool { return r.Code == permission.SuperAdminRole })

	var perms []string
	if superAdmin {
		perms, err = svc.storage.ListAllPermissionCodes(ctx)
	} else {
		perms, err = svc.storage.ListUserPermissions(ctx, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}

	return &principal.Principal{
		UserID:             row.UserID,
		SessionID:          sessionID,
		Username:           row.Username,
		FullName:           row.FullName,
		Email:              row.Email,
		Roles:              roles,
		Permissions:        perms,
		SuperAdmin:         superAdmin,
		MustChangePassword: row.MustChangePassword,
		StudentID:          row.StudentID,
	}, nil
}

// UserInfo converts a principal to the public /me representation.
func UserInfo(p *principal.Principal) authdto.UserInfo {
	roles := p.Roles
	if roles == nil {
		roles = []principal.Role{}
	}
	perms := p.Permissions
	if perms == nil {
		perms = []string{}
	}
	return authdto.UserInfo{
		ID:                 p.UserID,
		Username:           p.Username,
		Email:              p.Email,
		FullName:           p.FullName,
		Roles:              roles,
		Permissions:        perms,
		MustChangePassword: p.MustChangePassword,
		StudentID:          p.StudentID,
	}
}
