// Package lecturers exposes /lecturers (permissions lecturer:*).
package lecturers

import (
	"context"
	"net/http"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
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
	CreateAccount(ctx context.Context, actor *principal.Principal, id string, req lecturerdto.CreateAccountRequest) (*lecturerdto.AccountResponse, error)
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

func Routes(svc Service, sortColumns map[string]string) func(*apidoc.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	read := apidoc.Perm(permission.LecturerRead)
	write := apidoc.Perm(permission.LecturerRead, permission.LecturerWrite)
	return func(r *apidoc.Router) {
		r.Get("/", h.list, apidoc.Op{ID: "listLecturers", Summary: "Daftar dosen", Access: apidoc.AnyPerm(permission.LecturerRead, permission.StudentRead),
			Query: lecturerdto.ListQuery{}, Resp: pagination.Page[lecturerdto.Lecturer]{}, Sort: apidoc.Sort("fullName,asc", sortColumns)})
		r.Post("/", h.create, apidoc.Op{ID: "createLecturer", Summary: "Tambah dosen", Access: write,
			Req: lecturerdto.CreateLecturerRequest{}, Resp: lecturerdto.Lecturer{}, Status: http.StatusCreated, Errors: []int{http.StatusConflict}})
		r.Get("/{id}", h.get, apidoc.Op{ID: "getLecturer", Summary: "Detail dosen", Access: read, Resp: lecturerdto.Lecturer{}})
		r.Patch("/{id}", h.update, apidoc.Op{ID: "updateLecturer", Summary: "Ubah dosen", Access: write,
			Req: lecturerdto.UpdateLecturerRequest{}, Resp: lecturerdto.Lecturer{}, Errors: []int{http.StatusConflict}})
		r.Post("/{id}/account", h.createAccount, apidoc.Op{ID: "createLecturerAccount", Summary: "Buat akun login dosen (peran Dosen)", Access: write,
			Req: lecturerdto.CreateAccountRequest{}, Resp: lecturerdto.AccountResponse{}, Status: http.StatusCreated, Errors: []int{http.StatusConflict}})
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

func (h *handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var req lecturerdto.CreateAccountRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.CreateAccount(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusCreated, out, err)
}
