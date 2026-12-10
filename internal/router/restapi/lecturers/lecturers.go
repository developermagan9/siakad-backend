// Package lecturers exposes /lecturers (permissions lecturer:*).
package lecturers

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
	lecturerdto "github.com/example/siakad-backend/pkg/dto/lecturer"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handlers need from the lecturer service.
type Service interface {
	List(ctx context.Context, params pagination.Params, studyProgramID, status string) (pagination.Page[lecturerdto.Lecturer], error)
	Get(ctx context.Context, id string) (*lecturerdto.Lecturer, error)
	Create(ctx context.Context, actor *principal.Principal, req lecturerdto.CreateLecturerRequest) (*lecturerdto.Lecturer, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req lecturerdto.UpdateLecturerRequest) (*lecturerdto.Lecturer, error)
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

// Routes mounts /lecturers. The list also feeds the "dosen wali" dropdown on student pages.
func Routes(svc Service, sortColumns map[string]string) func(chi.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	list := middleware.RequireAnyPermission(permission.LecturerRead, permission.StudentRead)
	read := middleware.RequirePermission(permission.LecturerRead)
	write := middleware.RequirePermission(permission.LecturerRead, permission.LecturerWrite)
	return func(r chi.Router) {
		r.With(list).Get("/", h.list)
		r.With(write).Post("/", h.create)
		r.With(read).Get("/{id}", h.get)
		r.With(write).Patch("/{id}", h.update)
	}
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params, err := pagination.Parse(q, h.sortColumns, "fullName,asc")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := h.svc.List(r.Context(), params, q.Get("studyProgramId"), q.Get("status"))
	respond(w, r, http.StatusOK, page, err)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req lecturerdto.CreateLecturerRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req lecturerdto.UpdateLecturerRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusOK, out, err)
}

func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, body)
}
