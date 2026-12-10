// Package faculties exposes /faculties and /study-programs (permissions faculty:*).
package faculties

import (
	"context"
	"net/http"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handlers need from the faculty service.
type Service interface {
	Faculties(ctx context.Context) ([]facultydto.Faculty, error)
	StudyPrograms(ctx context.Context, facultyID string) ([]facultydto.StudyProgram, error)
	CreateFaculty(ctx context.Context, actor *principal.Principal, req facultydto.CreateFacultyRequest) (*facultydto.Faculty, error)
	UpdateFaculty(ctx context.Context, actor *principal.Principal, id string, req facultydto.UpdateFacultyRequest) (*facultydto.Faculty, error)
	DeleteFaculty(ctx context.Context, actor *principal.Principal, id string) error
	CreateStudyProgram(ctx context.Context, actor *principal.Principal, req facultydto.CreateStudyProgramRequest) (*facultydto.StudyProgram, error)
	UpdateStudyProgram(ctx context.Context, actor *principal.Principal, id string, req facultydto.UpdateStudyProgramRequest) (*facultydto.StudyProgram, error)
	DeleteStudyProgram(ctx context.Context, actor *principal.Principal, id string) error
}

type handler struct{ svc Service }

var (
	read     = apidoc.Perm(permission.FacultyRead)
	write    = apidoc.Perm(permission.FacultyRead, permission.FacultyWrite)
	conflict = []int{http.StatusConflict}
)

func FacultyRoutes(svc Service) func(*apidoc.Router) {
	h := &handler{svc: svc}
	return func(r *apidoc.Router) {
		r.Get("/", h.listFaculties, apidoc.Op{ID: "listFaculties", Summary: "Daftar fakultas beserta program studinya", Access: read, Resp: []facultydto.Faculty{}})
		r.Post("/", h.createFaculty, apidoc.Op{ID: "createFaculty", Summary: "Tambah fakultas", Access: write,
			Req: facultydto.CreateFacultyRequest{}, Resp: facultydto.Faculty{}, Status: http.StatusCreated, Errors: conflict})
		r.Patch("/{id}", h.updateFaculty, apidoc.Op{ID: "updateFaculty", Summary: "Ubah fakultas", Access: write,
			Req: facultydto.UpdateFacultyRequest{}, Resp: facultydto.Faculty{}, Errors: conflict})
		r.Delete("/{id}", h.deleteFaculty, apidoc.Op{ID: "deleteFaculty", Summary: "Hapus fakultas tanpa program studi", Access: write, Errors: conflict})
	}
}

func StudyProgramRoutes(svc Service) func(*apidoc.Router) {
	h := &handler{svc: svc}
	return func(r *apidoc.Router) {
		r.Get("/", h.listStudyPrograms, apidoc.Op{ID: "listStudyPrograms", Summary: "Daftar program studi",
			Access: apidoc.AnyPerm(permission.FacultyRead, permission.StudentRead, permission.LecturerRead),
			Query:  facultydto.ListStudyProgramsQuery{}, Resp: []facultydto.StudyProgram{}})
		r.Post("/", h.createStudyProgram, apidoc.Op{ID: "createStudyProgram", Summary: "Tambah program studi", Access: write,
			Req: facultydto.CreateStudyProgramRequest{}, Resp: facultydto.StudyProgram{}, Status: http.StatusCreated, Errors: conflict})
		r.Patch("/{id}", h.updateStudyProgram, apidoc.Op{ID: "updateStudyProgram", Summary: "Ubah program studi", Access: write,
			Req: facultydto.UpdateStudyProgramRequest{}, Resp: facultydto.StudyProgram{}, Errors: conflict})
		r.Delete("/{id}", h.deleteStudyProgram, apidoc.Op{ID: "deleteStudyProgram", Summary: "Hapus program studi yang tidak dipakai", Access: write, Errors: conflict})
	}
}

func (h *handler) listFaculties(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Faculties(r.Context())
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) createFaculty(w http.ResponseWriter, r *http.Request) {
	var req facultydto.CreateFacultyRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.CreateFaculty(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) updateFaculty(w http.ResponseWriter, r *http.Request) {
	var req facultydto.UpdateFacultyRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.UpdateFaculty(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) deleteFaculty(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteFaculty(r.Context(), principal.From(r.Context()), httpx.Param(r, "id")); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) listStudyPrograms(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.StudyPrograms(r.Context(), r.URL.Query().Get("facultyId"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) createStudyProgram(w http.ResponseWriter, r *http.Request) {
	var req facultydto.CreateStudyProgramRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.CreateStudyProgram(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) updateStudyProgram(w http.ResponseWriter, r *http.Request) {
	var req facultydto.UpdateStudyProgramRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.UpdateStudyProgram(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) deleteStudyProgram(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteStudyProgram(r.Context(), principal.From(r.Context()), httpx.Param(r, "id")); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, body)
}
