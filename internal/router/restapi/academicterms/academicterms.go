// Package academicterms exposes /academic-terms (permissions academic_term:*).
//
// Handler sengaja tipis: baca input → panggil service → tulis JSON. Izin dicek middleware per rute;
// GET /academic-terms/active terbuka untuk semua pengguna yang masuk.
package academicterms

import (
	"context"
	"net/http"
	"strconv"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/apperror"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handlers need from the academic term service.
type Service interface {
	List(ctx context.Context, params pagination.Params, startYear int, semester string) (pagination.Page[termdto.AcademicTerm], error)
	Get(ctx context.Context, id string) (*termdto.AcademicTerm, error)
	Active(ctx context.Context) (*termdto.AcademicTerm, error)
	Create(ctx context.Context, actor *principal.Principal, req termdto.CreateAcademicTermRequest) (*termdto.AcademicTerm, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req termdto.UpdateAcademicTermRequest) (*termdto.AcademicTerm, error)
	Activate(ctx context.Context, actor *principal.Principal, id string) (*termdto.AcademicTerm, error)
	Delete(ctx context.Context, actor *principal.Principal, id string) error
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

// defaultSort shows the newest term first (kode 20262 setelah 20261).
const defaultSort = "code,desc"

func Routes(svc Service, sortColumns map[string]string) func(*apidoc.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	read := apidoc.Perm(permission.AcademicTermRead)
	write := apidoc.Perm(permission.AcademicTermRead, permission.AcademicTermWrite)
	return func(r *apidoc.Router) {
		r.Get("/", h.list, apidoc.Op{ID: "listAcademicTerms", Summary: "Daftar periode akademik", Access: read,
			Query: termdto.ListQuery{}, Resp: pagination.Page[termdto.AcademicTerm]{}, Sort: apidoc.Sort(defaultSort, sortColumns)})
		r.Get("/active", h.active, apidoc.Op{ID: "getActiveAcademicTerm", Summary: "Periode akademik yang sedang aktif",
			Access: apidoc.LoginOnly(), Resp: termdto.AcademicTerm{}})
		r.Post("/", h.create, apidoc.Op{ID: "createAcademicTerm", Summary: "Tambah periode akademik", Access: write,
			Req: termdto.CreateAcademicTermRequest{}, Resp: termdto.AcademicTerm{}, Status: http.StatusCreated, Errors: conflict})
		r.Get("/{id}", h.get, apidoc.Op{ID: "getAcademicTerm", Summary: "Detail periode akademik", Access: read, Resp: termdto.AcademicTerm{}})
		r.Patch("/{id}", h.update, apidoc.Op{ID: "updateAcademicTerm", Summary: "Ubah periode akademik", Access: write,
			Req: termdto.UpdateAcademicTermRequest{}, Resp: termdto.AcademicTerm{}, Errors: conflict})
		r.Delete("/{id}", h.delete, apidoc.Op{ID: "deleteAcademicTerm", Summary: "Hapus periode akademik (bukan yang aktif)",
			Access: write, Errors: conflict})
		r.Post("/{id}/activate", h.activate, apidoc.Op{ID: "activateAcademicTerm",
			Summary: "Jadikan periode aktif (periode aktif sebelumnya otomatis dinonaktifkan)", Access: write,
			Resp: termdto.AcademicTerm{}, Errors: conflict})
	}
}

var conflict = []int{http.StatusConflict}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params, err := pagination.Parse(q, h.sortColumns, defaultSort)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	startYear := 0
	if v := q.Get("startYear"); v != "" {
		if startYear, err = strconv.Atoi(v); err != nil {
			httpx.Error(w, r, apperror.FieldInvalid("startYear", "Tahun harus berupa angka."))
			return
		}
	}
	page, err := h.svc.List(r.Context(), params, startYear, q.Get("semester"))
	respond(w, r, http.StatusOK, page, err)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) active(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Active(r.Context())
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req termdto.CreateAcademicTermRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req termdto.UpdateAcademicTermRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) activate(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Activate(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), principal.From(r.Context()), httpx.Param(r, "id")); err != nil {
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
