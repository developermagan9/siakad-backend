// Package faculties exposes /faculties and /study-programs (permissions faculty:*).
package faculties

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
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
	read  = middleware.RequirePermission(permission.FacultyRead)
	write = middleware.RequirePermission(permission.FacultyRead, permission.FacultyWrite)
	// The study program list feeds dropdowns on the student and lecturer pages too.
	listPrograms = middleware.RequireAnyPermission(permission.FacultyRead, permission.StudentRead, permission.LecturerRead)
)

// FacultyRoutes mounts /faculties.
func FacultyRoutes(svc Service) func(chi.Router) {
	h := &handler{svc: svc}
	return func(r chi.Router) {
		r.With(read).Get("/", h.listFaculties)
		r.With(write).Post("/", h.createFaculty)
		r.With(write).Patch("/{id}", h.updateFaculty)
		r.With(write).Delete("/{id}", h.deleteFaculty)
	}
}

// StudyProgramRoutes mounts /study-programs.
func StudyProgramRoutes(svc Service) func(chi.Router) {
	h := &handler{svc: svc}
	return func(r chi.Router) {
		r.With(listPrograms).Get("/", h.listStudyPrograms)
		r.With(write).Post("/", h.createStudyProgram)
		r.With(write).Patch("/{id}", h.updateStudyProgram)
		r.With(write).Delete("/{id}", h.deleteStudyProgram)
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
