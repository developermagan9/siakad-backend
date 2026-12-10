// Package role implements role management: roles are named sets of permissions. SUPER_ADMIN cannot
// be edited or deleted; other built-in roles (e.g. MAHASISWA) can have their name, description and
// permissions adjusted but cannot be deleted.
package role

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	rolestorage "github.com/example/siakad-backend/internal/storage/role"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	roledto "github.com/example/siakad-backend/pkg/dto/role"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

const (
	Module     = "Role"
	entityRole = "role"
)

// Service implements role management.
type Service struct {
	storage storage
	audit   auditRecorder
}

// NewService constructs the role Service backed by MySQL storage.
func NewService(storageDB *mysqldb.Storage, audit auditRecorder) *Service {
	return NewServiceWithStorage(rolestorage.NewStorage(storageDB), audit)
}

// NewServiceWithStorage constructs the role Service with an injected storage (tests).
func NewServiceWithStorage(store storage, audit auditRecorder) *Service {
	return &Service{storage: store, audit: audit}
}

// Permissions returns the permission catalogue.
func (svc *Service) Permissions(ctx context.Context) ([]roledto.Permission, error) {
	return svc.storage.ListPermissions(ctx)
}

// List returns every role.
func (svc *Service) List(ctx context.Context) ([]roledto.Role, error) {
	return svc.storage.List(ctx)
}

// Get returns one role.
func (svc *Service) Get(ctx context.Context, id string) (*roledto.Role, error) {
	if !ids.Valid(id) {
		return nil, roleNotFound()
	}
	r, err := svc.storage.Get(ctx, id)
	if errors.Is(err, rolestorage.ErrNotFound) {
		return nil, roleNotFound()
	}
	if err != nil {
		return nil, fmt.Errorf("get role: %w", err)
	}
	return r, nil
}

// Create adds a custom role. An actor can only include permissions they hold themselves.
func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req roledto.CreateRoleRequest) (*roledto.Role, error) {
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, apperror.FieldInvalid("name", "Wajib diisi.")
	}
	perms := dedupe(req.Permissions)
	id := ids.New()
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.checkPermissions(ctx, actor, perms); err != nil {
			return err
		}
		err := svc.storage.Insert(ctx, roledto.NewRecord{
			ID: id, Code: code, Name: name, Description: trimPtr(req.Description), CreatedBy: &actor.UserID,
		})
		if errors.Is(err, rolestorage.ErrCodeTaken) {
			return apperror.Conflict("ROLE_CODE_TAKEN", "Kode peran sudah dipakai.").WithField("code", "Kode peran sudah dipakai.")
		}
		if err != nil {
			return err
		}
		if err := svc.storage.ReplacePermissions(ctx, id, perms); err != nil {
			return err
		}
		return svc.record(ctx, actor, "ROLE_CREATED", id, nil,
			map[string]any{"code": code, "name": name, "permissions": perms})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Update edits a custom role's name, description and permissions (optimistic locking via version).
// The change applies immediately to every user holding the role.
func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req roledto.UpdateRoleRequest) (*roledto.Role, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, apperror.FieldInvalid("name", "Wajib diisi.")
	}
	perms := dedupe(req.Permissions)
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockEditable(ctx, id, false)
		if err != nil {
			return err
		}
		if before.Version != *req.Version {
			return apperror.VersionConflict()
		}
		// Adding or removing a permission the actor does not hold is not allowed.
		changed := symmetricDiff(before.Permissions, perms)
		if err := svc.checkPermissions(ctx, actor, changed); err != nil {
			return err
		}
		if err := svc.storage.Update(ctx, id, name, trimPtr(req.Description), *req.Version, &actor.UserID); err != nil {
			if errors.Is(err, rolestorage.ErrVersionConflict) {
				return apperror.VersionConflict()
			}
			return err
		}
		if err := svc.storage.ReplacePermissions(ctx, id, perms); err != nil {
			return err
		}
		return svc.record(ctx, actor, "ROLE_UPDATED", id,
			map[string]any{"name": before.Name, "description": before.Description, "permissions": before.Permissions},
			map[string]any{"name": name, "description": trimPtr(req.Description), "permissions": perms})
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Delete removes a custom role that is not assigned to anyone.
func (svc *Service) Delete(ctx context.Context, actor *principal.Principal, id string) error {
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lockEditable(ctx, id, true)
		if err != nil {
			return err
		}
		if before.UserCount > 0 {
			return apperror.Conflict("ROLE_IN_USE", fmt.Sprintf(
				"Peran masih dipakai oleh %d pengguna. Lepaskan peran dari pengguna tersebut terlebih dahulu.", before.UserCount))
		}
		if err := svc.checkPermissions(ctx, actor, before.Permissions); err != nil {
			return err
		}
		if err := svc.storage.Delete(ctx, id); err != nil {
			return err
		}
		return svc.record(ctx, actor, "ROLE_DELETED", id,
			map[string]any{"code": before.Code, "name": before.Name, "permissions": before.Permissions}, nil)
	})
}

func (svc *Service) lockEditable(ctx context.Context, id string, forDelete bool) (*roledto.Role, error) {
	if !ids.Valid(id) {
		return nil, roleNotFound()
	}
	r, err := svc.storage.GetForUpdate(ctx, id)
	if errors.Is(err, rolestorage.ErrNotFound) {
		return nil, roleNotFound()
	}
	if err != nil {
		return nil, err
	}
	if r.Code == permission.SuperAdminRole {
		return nil, apperror.Forbidden("ROLE_BUILTIN", "Peran Super Admin tidak dapat diubah atau dihapus.")
	}
	if r.Builtin && forDelete {
		return nil, apperror.Forbidden("ROLE_BUILTIN", "Peran bawaan tidak dapat dihapus.")
	}
	return r, nil
}

// checkPermissions verifies codes exist and that the actor holds every non self-service one.
// Self-service permissions only open the holder's own data, so granting them cannot escalate.
func (svc *Service) checkPermissions(ctx context.Context, actor *principal.Principal, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	selfService, err := svc.storage.PermissionFlags(ctx, codes)
	if err != nil {
		return err
	}
	for _, c := range codes {
		isSelfService, known := selfService[c]
		if !known {
			return apperror.FieldInvalid("permissions", fmt.Sprintf("Izin %q tidak dikenal.", c))
		}
		if !isSelfService && !actor.Has(c) {
			return apperror.Forbidden("PERMISSION_GRANT_FORBIDDEN", fmt.Sprintf(
				"Anda tidak dapat memberikan atau mencabut izin %s karena Anda sendiri tidak memilikinya.", c))
		}
	}
	return nil
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{
		ActorID: &actor.UserID, Action: action, Entity: entityRole, EntityID: id, Before: before, After: after,
	})
}

func roleNotFound() *apperror.Error {
	return apperror.NotFound("ROLE_NOT_FOUND", "Peran tidak ditemukan.")
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func dedupe(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

func symmetricDiff(a, b []string) []string {
	var out []string
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	for _, v := range b {
		if !slices.Contains(a, v) {
			out = append(out, v)
		}
	}
	return out
}
