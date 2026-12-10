// Package roles exposes role management under /api/v1/roles and the permission catalogue under
// /api/v1/permissions (permissions role:read / role:write).
package roles

import (
	"context"
	"net/http"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	roledto "github.com/example/siakad-backend/pkg/dto/role"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handler needs from the role service.
type Service interface {
	Permissions(ctx context.Context) ([]roledto.Permission, error)
	List(ctx context.Context) ([]roledto.Role, error)
	Get(ctx context.Context, id string) (*roledto.Role, error)
	Create(ctx context.Context, actor *principal.Principal, req roledto.CreateRoleRequest) (*roledto.Role, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req roledto.UpdateRoleRequest) (*roledto.Role, error)
	Delete(ctx context.Context, actor *principal.Principal, id string) error
}

type handler struct {
	svc Service
}

func Routes(svc Service) func(*apidoc.Router) {
	h := &handler{svc: svc}
	return func(r *apidoc.Router) {
		r.Get("/", h.list, apidoc.Op{ID: "listRoles", Summary: "Daftar peran", Access: read, Resp: []roledto.Role{}})
		r.Post("/", h.create, apidoc.Op{ID: "createRole", Summary: "Tambah peran kustom", Access: write,
			Req: roledto.CreateRoleRequest{}, Resp: roledto.Role{}, Status: http.StatusCreated, Errors: []int{http.StatusConflict}})
		r.Get("/{id}", h.get, apidoc.Op{ID: "getRole", Summary: "Detail peran", Access: read, Resp: roledto.Role{}})
		r.Patch("/{id}", h.update, apidoc.Op{ID: "updateRole", Summary: "Ubah peran kustom (berlaku langsung untuk semua pemegang peran)", Access: write,
			Req: roledto.UpdateRoleRequest{}, Resp: roledto.Role{}, Errors: []int{http.StatusConflict}})
		r.Delete("/{id}", h.delete, apidoc.Op{ID: "deleteRole", Summary: "Hapus peran kustom yang tidak dipakai", Access: write, Errors: []int{http.StatusConflict}})
	}
}

func PermissionsRoute(svc Service) func(*apidoc.Router) {
	return func(r *apidoc.Router) {
		r.Get("/permissions", func(w http.ResponseWriter, r *http.Request) {
			perms, err := svc.Permissions(r.Context())
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, perms)
		}, apidoc.Op{ID: "listPermissions", Summary: "Katalog izin", Access: read, Tag: "Roles", Resp: []roledto.Permission{}})
	}
}

var (
	read  = apidoc.Perm(permission.RoleRead)
	write = apidoc.Perm(permission.RoleRead, permission.RoleWrite)
)

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.List(r.Context())
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, roles)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	role, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, role)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req roledto.CreateRoleRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	role, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Location", r.URL.Path+"/"+role.ID)
	httpx.WriteJSON(w, http.StatusCreated, role)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req roledto.UpdateRoleRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	role, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, role)
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), principal.From(r.Context()), httpx.Param(r, "id")); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}
