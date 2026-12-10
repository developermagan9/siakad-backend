// Package user implements user management for administrators (Super Admin by default): list, create,
// edit, assign roles, enable/disable, unlock, reset password, and end sessions.
package user

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	userstorage "github.com/example/siakad-backend/internal/storage/user"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/password"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

const (
	Module     = "User"
	entityUser = "app_user"
)

// Service implements user management.
type Service struct {
	storage     storage
	credentials credentialManager
	audit       auditRecorder
	now         func() time.Time
}

// NewService constructs the user Service backed by MySQL storage. now may be nil (time.Now).
func NewService(storageDB *mysqldb.Storage, credentials credentialManager, audit auditRecorder, now func() time.Time) *Service {
	return NewServiceWithStorage(userstorage.NewStorage(storageDB), credentials, audit, now)
}

// NewServiceWithStorage constructs the user Service with injected collaborators (tests).
func NewServiceWithStorage(store storage, credentials credentialManager, audit auditRecorder, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{storage: store, credentials: credentials, audit: audit, now: now}
}

// SortColumns are the sortable fields of GET /users.
func SortColumns() map[string]string { return userstorage.SortColumns }

// List returns one page of users.
func (svc *Service) List(ctx context.Context, params pagination.Params, status, roleID string) (pagination.Page[userdto.Summary], error) {
	switch status {
	case "", userdto.FilterActive, userdto.FilterDisabled, userdto.FilterLocked:
	default:
		return pagination.Page[userdto.Summary]{}, apperror.FieldInvalid("status", "Status harus ACTIVE, DISABLED, atau LOCKED.")
	}
	if roleID != "" && !ids.Valid(roleID) {
		return pagination.Page[userdto.Summary]{}, apperror.FieldInvalid("roleId", "ID peran tidak valid.")
	}
	now := svc.now()
	rows, total, err := svc.storage.List(ctx, userdto.ListFilter{Page: params, Status: status, RoleID: roleID, Now: now})
	if err != nil {
		return pagination.Page[userdto.Summary]{}, fmt.Errorf("list users: %w", err)
	}
	idsList := make([]string, 0, len(rows))
	for _, r := range rows {
		idsList = append(idsList, r.ID)
	}
	roles, err := svc.storage.RolesForUsers(ctx, idsList)
	if err != nil {
		return pagination.Page[userdto.Summary]{}, fmt.Errorf("list user roles: %w", err)
	}
	items := make([]userdto.Summary, 0, len(rows))
	for _, r := range rows {
		items = append(items, summary(r, roles[r.ID], now))
	}
	return pagination.NewPage(items, params, total), nil
}

// Get returns one user.
func (svc *Service) Get(ctx context.Context, id string) (*userdto.Detail, error) {
	if !ids.Valid(id) {
		return nil, userNotFound()
	}
	row, err := svc.storage.Get(ctx, id)
	if errors.Is(err, userstorage.ErrNotFound) {
		return nil, userNotFound()
	}
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	return svc.detail(ctx, row)
}

// Sessions returns the active sessions of a user.
func (svc *Service) Sessions(ctx context.Context, id string) ([]authdto.SessionInfo, error) {
	if _, err := svc.Get(ctx, id); err != nil {
		return nil, err
	}
	return svc.credentials.ListSessions(ctx, id, "")
}

// Create adds a user with a temporary password that must be changed at first login.
func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req userdto.CreateUserRequest) (*userdto.Detail, error) {
	username := strings.TrimSpace(req.Username)
	fullName := strings.TrimSpace(req.FullName)
	email := normalizeEmail(req.Email)
	if fullName == "" {
		return nil, apperror.FieldInvalid("fullName", "Wajib diisi.")
	}
	if msg := password.CheckPolicy(req.Password, username); msg != "" {
		return nil, apperror.FieldInvalid("password", msg)
	}
	roleIDs := dedupe(req.RoleIDs)
	hash, err := password.Hash(req.Password)
	if err != nil {
		return nil, err
	}

	id := ids.New()
	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		grants, err := svc.resolveAssignableRoles(ctx, actor, roleIDs)
		if err != nil {
			return err
		}
		if err := svc.storage.Insert(ctx, userdto.NewRecord{
			ID: id, Username: username, FullName: fullName, Email: email, PasswordHash: hash,
			MustChangePassword: true, CreatedBy: &actor.UserID,
		}); err != nil {
			return mapStorageErr(err)
		}
		if len(roleIDs) > 0 {
			if err := svc.storage.ReplaceRoles(ctx, id, roleIDs, &actor.UserID); err != nil {
				return err
			}
		}
		return svc.record(ctx, actor, "USER_CREATED", id, nil, map[string]any{
			"username": username, "fullName": fullName, "email": email, "roles": grantCodes(grants),
		})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Update edits username, full name and email (optimistic locking via version).
func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req userdto.UpdateUserRequest) (*userdto.Detail, error) {
	username := strings.TrimSpace(req.Username)
	fullName := strings.TrimSpace(req.FullName)
	email := normalizeEmail(req.Email)
	if fullName == "" {
		return nil, apperror.FieldInvalid("fullName", "Wajib diisi.")
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, _, err := svc.lockTarget(ctx, actor, id)
		if err != nil {
			return err
		}
		if before.Version != *req.Version {
			return apperror.VersionConflict()
		}
		if err := svc.storage.UpdateProfile(ctx, id, username, email, fullName, *req.Version, &actor.UserID); err != nil {
			return mapStorageErr(err)
		}
		return svc.record(ctx, actor, "USER_UPDATED", id,
			map[string]any{"username": before.Username, "fullName": before.FullName, "email": before.Email},
			map[string]any{"username": username, "fullName": fullName, "email": email})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// SetRoles replaces the roles of a user. An actor can only grant roles whose permissions they hold
// themselves, only a super admin can grant or remove SUPER_ADMIN, and nobody can change their own
// roles.
func (svc *Service) SetRoles(ctx context.Context, actor *principal.Principal, id string, req userdto.SetRolesRequest) (*userdto.Detail, error) {
	if actor.UserID == id {
		return nil, apperror.Forbidden("USER_SELF_FORBIDDEN", "Anda tidak dapat mengubah peran akun sendiri.")
	}
	roleIDs := dedupe(req.RoleIDs)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		_, current, err := svc.lockTarget(ctx, actor, id)
		if err != nil {
			return err
		}
		grants, err := svc.resolveAssignableRoles(ctx, actor, roleIDs)
		if err != nil {
			return err
		}
		// Removing a role the actor could not grant is as sensitive as granting it.
		removed := roleDiff(current, grants)
		if len(removed) > 0 {
			removedGrants, err := svc.storage.FindRoleGrants(ctx, removed)
			if err != nil {
				return err
			}
			if err := checkAssignable(actor, removedGrants); err != nil {
				return err
			}
		}
		wasSuper := hasRole(current, permission.SuperAdminRole)
		if wasSuper && !slices.ContainsFunc(grants, func(g userdto.RoleGrant) bool { return g.Code == permission.SuperAdminRole }) {
			if err := svc.ensureAnotherSuperAdmin(ctx, id); err != nil {
				return err
			}
		}
		if err := svc.storage.ReplaceRoles(ctx, id, roleIDs, &actor.UserID); err != nil {
			return err
		}
		return svc.record(ctx, actor, "USER_ROLES_CHANGED", id,
			map[string]any{"roles": roleCodes(current)}, map[string]any{"roles": grantCodes(grants)})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// SetStatus enables or disables a user. Disabling ends every session immediately.
func (svc *Service) SetStatus(ctx context.Context, actor *principal.Principal, id string, req userdto.SetStatusRequest) (*userdto.Detail, error) {
	if actor.UserID == id {
		return nil, apperror.Forbidden("USER_SELF_FORBIDDEN", "Anda tidak dapat mengubah status akun sendiri.")
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, roles, err := svc.lockTarget(ctx, actor, id)
		if err != nil {
			return err
		}
		if before.Status == string(req.Status) {
			return nil
		}
		var revoked int64
		if string(req.Status) == authdto.StatusDisabled {
			if hasRole(roles, permission.SuperAdminRole) {
				if err := svc.ensureAnotherSuperAdmin(ctx, id); err != nil {
					return err
				}
			}
			if revoked, err = svc.credentials.RevokeAllSessions(ctx, id, authdto.RevokeUserDisabled); err != nil {
				return err
			}
		}
		if err := svc.storage.SetStatus(ctx, id, string(req.Status), &actor.UserID); err != nil {
			return err
		}
		return svc.record(ctx, actor, "USER_STATUS_CHANGED", id,
			map[string]any{"status": before.Status}, map[string]any{"status": req.Status, "sessionsRevoked": revoked})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Unlock clears a temporary lockout caused by repeated failed logins.
func (svc *Service) Unlock(ctx context.Context, actor *principal.Principal, id string) (*userdto.Detail, error) {
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, _, err := svc.lockTarget(ctx, actor, id)
		if err != nil {
			return err
		}
		if _, err := svc.credentials.Unlock(ctx, id, &actor.UserID); err != nil {
			return err
		}
		return svc.record(ctx, actor, "USER_UNLOCKED", id, map[string]any{"lockedUntil": before.LockedUntil}, nil)
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// ResetPassword sets a temporary password; the user must change it at next login and every session
// is ended.
func (svc *Service) ResetPassword(ctx context.Context, actor *principal.Principal, id string, req userdto.AdminResetPasswordRequest) error {
	if actor.UserID == id {
		return apperror.Forbidden("USER_SELF_FORBIDDEN", "Gunakan menu Ganti Kata Sandi untuk akun Anda sendiri.")
	}
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		target, _, err := svc.lockTarget(ctx, actor, id)
		if err != nil {
			return err
		}
		if err := svc.credentials.AdminSetPassword(ctx, id, target.Username, req.NewPassword, &actor.UserID); err != nil {
			return err
		}
		return svc.record(ctx, actor, "USER_PASSWORD_RESET_BY_ADMIN", id, nil, map[string]any{"sessionsRevoked": true})
	})
}

// RevokeSessions ends every session of a user (forced logout on all devices).
func (svc *Service) RevokeSessions(ctx context.Context, actor *principal.Principal, id string) (int64, error) {
	if actor.UserID == id {
		return 0, apperror.Forbidden("USER_SELF_FORBIDDEN", "Gunakan menu Sesi Aktif untuk mengakhiri sesi akun Anda sendiri.")
	}
	var revoked int64
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if _, _, err := svc.lockTarget(ctx, actor, id); err != nil {
			return err
		}
		var err error
		if revoked, err = svc.credentials.RevokeAllSessions(ctx, id, authdto.RevokeByAdmin); err != nil {
			return err
		}
		return svc.record(ctx, actor, "USER_SESSIONS_REVOKED", id, nil, map[string]any{"revoked": revoked})
	})
	return revoked, err
}

// CreateLinkedAccount creates a login account inside the caller's transaction and assigns one role.
// The account starts with an unknown random password; the caller then sends an activation link or
// issues a temporary password. Role assignment follows the same anti-escalation rule as SetRoles.
func (svc *Service) CreateLinkedAccount(ctx context.Context, actor *principal.Principal, in userdto.LinkedAccount) (string, error) {
	roleID, err := svc.storage.FindRoleIDByCode(ctx, in.RoleCode)
	if err != nil {
		return "", fmt.Errorf("find role %s: %w", in.RoleCode, err)
	}
	grants, err := svc.resolveAssignableRoles(ctx, actor, []string{roleID})
	if err != nil {
		return "", err
	}
	hash, err := password.Hash(password.Generate(16))
	if err != nil {
		return "", err
	}
	id := ids.New()
	email := normalizeEmail(in.Email)
	if err := svc.storage.Insert(ctx, userdto.NewRecord{
		ID: id, Username: strings.TrimSpace(in.Username), FullName: strings.TrimSpace(in.FullName),
		Email: email, PasswordHash: hash, MustChangePassword: true, CreatedBy: &actor.UserID,
	}); err != nil {
		return "", mapStorageErr(err)
	}
	if err := svc.storage.ReplaceRoles(ctx, id, []string{roleID}, &actor.UserID); err != nil {
		return "", err
	}
	if err := svc.record(ctx, actor, "USER_CREATED", id, nil, map[string]any{
		"username": in.Username, "fullName": in.FullName, "email": email, "roles": grantCodes(grants),
		"linked": true,
	}); err != nil {
		return "", err
	}
	return id, nil
}

// UpdateLinkedAccount keeps an account's name and email in sync with the record that owns it.
func (svc *Service) UpdateLinkedAccount(ctx context.Context, actor *principal.Principal, userID, fullName string, email *string) error {
	return mapStorageErr(svc.storage.UpdateNameEmail(ctx, userID, strings.TrimSpace(fullName), normalizeEmail(email), &actor.UserID))
}

// CreateSuperAdmin bootstraps the first Super Admin from the command line (cmd/admin). The password
// must be changed at first login.
func (svc *Service) CreateSuperAdmin(ctx context.Context, username, fullName string, email *string, plain string, ifNotExists bool) (bool, error) {
	username = strings.TrimSpace(username)
	fullName = strings.TrimSpace(fullName)
	if username == "" || fullName == "" {
		return false, errors.New("username and full name are required")
	}
	if msg := password.CheckPolicy(plain, username); msg != "" {
		return false, errors.New(msg)
	}
	exists, err := svc.storage.UsernameExists(ctx, username)
	if err != nil {
		return false, err
	}
	if exists {
		if ifNotExists {
			return false, nil
		}
		return false, fmt.Errorf("username %q already exists", username)
	}
	hash, err := password.Hash(plain)
	if err != nil {
		return false, err
	}
	id := ids.New()
	err = svc.storage.WithTx(ctx, func(ctx context.Context) error {
		roleID, err := svc.storage.FindRoleIDByCode(ctx, permission.SuperAdminRole)
		if err != nil {
			return fmt.Errorf("find SUPER_ADMIN role (run siakad-migrations first): %w", err)
		}
		if err := svc.storage.Insert(ctx, userdto.NewRecord{
			ID: id, Username: username, FullName: fullName, Email: normalizeEmail(email),
			PasswordHash: hash, MustChangePassword: true,
		}); err != nil {
			return err
		}
		if err := svc.storage.ReplaceRoles(ctx, id, []string{roleID}, nil); err != nil {
			return err
		}
		if svc.audit == nil {
			return nil
		}
		return svc.audit.Record(ctx, auditdto.Entry{
			Action: "USER_BOOTSTRAP", Entity: entityUser, EntityID: id,
			After: map[string]any{"username": username, "roles": []string{permission.SuperAdminRole}},
		})
	})
	return err == nil, err
}

// ---- Rules -----------------------------------------------------------------------------------

// lockTarget loads and locks the target user and refuses changes to a super admin by a non super
// admin.
func (svc *Service) lockTarget(ctx context.Context, actor *principal.Principal, id string) (*userdto.Row, []principal.Role, error) {
	if !ids.Valid(id) {
		return nil, nil, userNotFound()
	}
	row, err := svc.storage.GetForUpdate(ctx, id)
	if errors.Is(err, userstorage.ErrNotFound) {
		return nil, nil, userNotFound()
	}
	if err != nil {
		return nil, nil, err
	}
	rolesByUser, err := svc.storage.RolesForUsers(ctx, []string{id})
	if err != nil {
		return nil, nil, err
	}
	roles := rolesByUser[id]
	if hasRole(roles, permission.SuperAdminRole) && !actor.SuperAdmin {
		return nil, nil, apperror.Forbidden("USER_SUPER_ADMIN_PROTECTED", "Hanya Super Admin yang dapat mengubah akun Super Admin.")
	}
	return row, roles, nil
}

// resolveAssignableRoles checks that every role exists and that the actor may grant it.
func (svc *Service) resolveAssignableRoles(ctx context.Context, actor *principal.Principal, roleIDs []string) ([]userdto.RoleGrant, error) {
	grants, err := svc.storage.FindRoleGrants(ctx, roleIDs)
	if err != nil {
		return nil, err
	}
	if len(grants) != len(roleIDs) {
		return nil, apperror.FieldInvalid("roleIds", "Satu atau lebih peran tidak ditemukan.")
	}
	if err := checkAssignable(actor, grants); err != nil {
		return nil, err
	}
	return grants, nil
}

func checkAssignable(actor *principal.Principal, grants []userdto.RoleGrant) error {
	for _, g := range grants {
		if g.Code == permission.SuperAdminRole && !actor.SuperAdmin {
			return apperror.Forbidden("ROLE_ASSIGN_FORBIDDEN", "Hanya Super Admin yang dapat memberikan atau mencabut peran Super Admin.")
		}
		if !actor.HasAll(g.Permissions) {
			return apperror.Forbidden("ROLE_ASSIGN_FORBIDDEN", fmt.Sprintf(
				"Anda tidak dapat memberikan atau mencabut peran %s karena memuat izin yang tidak Anda miliki.", g.Name))
		}
	}
	return nil
}

func (svc *Service) ensureAnotherSuperAdmin(ctx context.Context, userID string) error {
	n, err := svc.storage.CountOtherActiveSuperAdmins(ctx, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return apperror.Conflict("LAST_SUPER_ADMIN", "Harus ada minimal satu Super Admin aktif.")
	}
	return nil
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{
		ActorID: &actor.UserID, Action: action, Entity: entityUser, EntityID: id, Before: before, After: after,
	})
}

func (svc *Service) detail(ctx context.Context, row *userdto.Row) (*userdto.Detail, error) {
	roles, err := svc.storage.RolesForUsers(ctx, []string{row.ID})
	if err != nil {
		return nil, fmt.Errorf("get user roles: %w", err)
	}
	return &userdto.Detail{
		Summary:           summary(*row, roles[row.ID], svc.now()),
		PasswordChangedAt: row.PasswordChangedAt,
		UpdatedAt:         row.UpdatedAt,
		Version:           row.Version,
	}, nil
}

func summary(r userdto.Row, roles []principal.Role, now time.Time) userdto.Summary {
	if roles == nil {
		roles = []principal.Role{}
	}
	locked := r.LockedUntil != nil && now.Before(*r.LockedUntil)
	var lockedUntil *time.Time
	if locked {
		lockedUntil = r.LockedUntil
	}
	return userdto.Summary{
		ID:                 r.ID,
		Username:           r.Username,
		FullName:           r.FullName,
		Email:              r.Email,
		Status:             userdto.UserStatus(r.Status),
		Locked:             locked,
		LockedUntil:        lockedUntil,
		MustChangePassword: r.MustChangePassword,
		Roles:              roles,
		LastLoginAt:        r.LastLoginAt,
		CreatedAt:          r.CreatedAt,
	}
}

func mapStorageErr(err error) error {
	switch {
	case errors.Is(err, userstorage.ErrUsernameTaken):
		return apperror.Conflict("USER_USERNAME_TAKEN", "Username sudah dipakai pengguna lain.").
			WithField("username", "Username sudah dipakai.")
	case errors.Is(err, userstorage.ErrEmailTaken):
		return apperror.Conflict("USER_EMAIL_TAKEN", "Email sudah dipakai pengguna lain.").
			WithField("email", "Email sudah dipakai.")
	case errors.Is(err, userstorage.ErrVersionConflict):
		return apperror.VersionConflict()
	default:
		return err
	}
}

func userNotFound() *apperror.Error {
	return apperror.NotFound("USER_NOT_FOUND", "Pengguna tidak ditemukan.")
}

func normalizeEmail(email *string) *string {
	if email == nil {
		return nil
	}
	e := strings.TrimSpace(*email)
	if e == "" {
		return nil
	}
	return &e
}

func dedupe(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, v := range in {
		v = strings.ToLower(strings.TrimSpace(v))
		if _, ok := seen[v]; ok || v == "" {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func hasRole(roles []principal.Role, code string) bool {
	return slices.ContainsFunc(roles, func(r principal.Role) bool { return r.Code == code })
}

func roleCodes(roles []principal.Role) []string {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		out = append(out, r.Code)
	}
	return out
}

func grantCodes(grants []userdto.RoleGrant) []string {
	out := make([]string, 0, len(grants))
	for _, g := range grants {
		out = append(out, g.Code)
	}
	return out
}

// roleDiff returns the IDs of current roles that are not in next.
func roleDiff(current []principal.Role, next []userdto.RoleGrant) []string {
	var out []string
	for _, c := range current {
		if !slices.ContainsFunc(next, func(g userdto.RoleGrant) bool { return g.ID == c.ID }) {
			out = append(out, c.ID)
		}
	}
	return out
}
