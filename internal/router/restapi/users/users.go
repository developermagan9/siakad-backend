// Package users exposes user management under /api/v1/users (permissions user:read / user:write).
package users

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handler needs from the user service.
type Service interface {
	List(ctx context.Context, params pagination.Params, status, roleID string) (pagination.Page[userdto.Summary], error)
	Get(ctx context.Context, id string) (*userdto.Detail, error)
	Sessions(ctx context.Context, id string) ([]authdto.SessionInfo, error)
	Create(ctx context.Context, actor *principal.Principal, req userdto.CreateUserRequest) (*userdto.Detail, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req userdto.UpdateUserRequest) (*userdto.Detail, error)
	SetRoles(ctx context.Context, actor *principal.Principal, id string, req userdto.SetRolesRequest) (*userdto.Detail, error)
	SetStatus(ctx context.Context, actor *principal.Principal, id string, req userdto.SetStatusRequest) (*userdto.Detail, error)
	Unlock(ctx context.Context, actor *principal.Principal, id string) (*userdto.Detail, error)
	ResetPassword(ctx context.Context, actor *principal.Principal, id string, req userdto.AdminResetPasswordRequest) error
	RevokeSessions(ctx context.Context, actor *principal.Principal, id string) (int64, error)
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

// Routes mounts user management. Every route checks its permission explicitly.
func Routes(svc Service, sortColumns map[string]string) func(chi.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	read := middleware.RequirePermission(permission.UserRead)
	write := middleware.RequirePermission(permission.UserRead, permission.UserWrite)
	return func(r chi.Router) {
		r.With(read).Get("/", h.list)
		r.With(write).Post("/", h.create)
		r.With(read).Get("/{id}", h.get)
		r.With(write).Patch("/{id}", h.update)
		r.With(write).Put("/{id}/roles", h.setRoles)
		r.With(write).Put("/{id}/status", h.setStatus)
		r.With(write).Post("/{id}/unlock", h.unlock)
		r.With(write).Post("/{id}/reset-password", h.resetPassword)
		r.With(read).Get("/{id}/sessions", h.sessions)
		r.With(write).Post("/{id}/revoke-sessions", h.revokeSessions)
	}
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params, err := pagination.Parse(q, h.sortColumns, "fullName,asc")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.svc.List(r.Context(), params, q.Get("status"), q.Get("roleId"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	u, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (h *handler) sessions(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.Sessions(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req userdto.CreateUserRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Location", r.URL.Path+"/"+u.ID)
	httpx.WriteJSON(w, http.StatusCreated, u)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req userdto.UpdateUserRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, u, err)
}

func (h *handler) setRoles(w http.ResponseWriter, r *http.Request) {
	var req userdto.SetRolesRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.svc.SetRoles(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, u, err)
}

func (h *handler) setStatus(w http.ResponseWriter, r *http.Request) {
	var req userdto.SetStatusRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	u, err := h.svc.SetStatus(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, u, err)
}

func (h *handler) unlock(w http.ResponseWriter, r *http.Request) {
	u, err := h.svc.Unlock(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"))
	respond(w, r, u, err)
}

func (h *handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req userdto.AdminResetPasswordRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.svc.ResetPassword(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) revokeSessions(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.RevokeSessions(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, authdto.RevokeResult{Revoked: n})
}

func respond(w http.ResponseWriter, r *http.Request, u *userdto.Detail, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}
