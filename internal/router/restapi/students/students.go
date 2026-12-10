// Package students exposes /students (permissions student:*) and GET /me/student
// (self-service, student:read_own).
package students

import (
	"context"
	"net/http"
	"strconv"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/apperror"
	studentdto "github.com/example/siakad-backend/pkg/dto/student"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handlers need from the student service.
type Service interface {
	List(ctx context.Context, params pagination.Params, studyProgramID string, entryYear int, status, advisorID string) (pagination.Page[studentdto.Summary], error)
	Get(ctx context.Context, id string) (*studentdto.Detail, error)
	Mine(ctx context.Context, p *principal.Principal) (*studentdto.Detail, error)
	Create(ctx context.Context, actor *principal.Principal, req studentdto.CreateStudentRequest) (*studentdto.CreateResponse, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req studentdto.UpdateStudentRequest) (*studentdto.Detail, error)
	ResendActivation(ctx context.Context, actor *principal.Principal, id string) (*studentdto.Activation, error)
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

func Routes(svc Service, sortColumns map[string]string) func(*apidoc.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	read := apidoc.Perm(permission.StudentRead)
	write := apidoc.Perm(permission.StudentRead, permission.StudentWrite)
	return func(r *apidoc.Router) {
		r.Get("/", h.list, apidoc.Op{ID: "listStudents", Summary: "Daftar mahasiswa", Access: read,
			Query: studentdto.ListQuery{}, Resp: pagination.Page[studentdto.Summary]{}, Sort: apidoc.Sort("nim,asc", sortColumns)})
		r.Post("/", h.create, apidoc.Op{ID: "createStudent", Summary: "Tambah mahasiswa beserta akun login (username = NIM, peran Mahasiswa)", Access: write,
			Req: studentdto.CreateStudentRequest{}, Resp: studentdto.CreateResponse{}, Status: http.StatusCreated, Errors: []int{http.StatusConflict}})
		r.Get("/{id}", h.get, apidoc.Op{ID: "getStudent", Summary: "Detail mahasiswa", Access: read, Resp: studentdto.Detail{}})
		r.Patch("/{id}", h.update, apidoc.Op{ID: "updateStudent", Summary: "Ubah data mahasiswa (NIM tidak dapat diubah)", Access: write,
			Req: studentdto.UpdateStudentRequest{}, Resp: studentdto.Detail{}, Errors: []int{http.StatusConflict}})
		r.Post("/{id}/activation", h.resendActivation, apidoc.Op{ID: "resendStudentActivation", Summary: "Kirim ulang aktivasi akun (tautan email atau kata sandi sementara baru)", Access: write, Resp: studentdto.Activation{}})
	}
}

func MineRoute(svc Service) func(*apidoc.Router) {
	return func(r *apidoc.Router) {
		r.Get("/student", func(w http.ResponseWriter, r *http.Request) {
			out, err := svc.Mine(r.Context(), principal.From(r.Context()))
			respond(w, r, http.StatusOK, out, err)
		}, apidoc.Op{ID: "getMyStudent", Summary: "Biodata mahasiswa milik sendiri (swalayan)", Access: apidoc.Perm(permission.StudentReadOwn),
			Resp: studentdto.Detail{}, Errors: []int{http.StatusNotFound}})
	}
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params, err := pagination.Parse(q, h.sortColumns, "nim,asc")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	entryYear := 0
	if raw := q.Get("entryYear"); raw != "" {
		if entryYear, err = strconv.Atoi(raw); err != nil || entryYear < 1950 || entryYear > 2100 {
			httpx.Error(w, r, apperror.FieldInvalid("entryYear", "Angkatan tidak valid."))
			return
		}
	}
	page, err := h.svc.List(r.Context(), params, q.Get("studyProgramId"), entryYear, q.Get("status"), q.Get("advisorId"))
	respond(w, r, http.StatusOK, page, err)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req studentdto.CreateStudentRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req studentdto.UpdateStudentRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) resendActivation(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ResendActivation(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, body)
}
