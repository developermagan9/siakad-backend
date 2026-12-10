// Package rooms exposes /rooms (permissions room:*).
//
// Handler sengaja tipis: baca input (query/path/body) → panggil service → tulis JSON. Tidak ada
// aturan bisnis maupun SQL di sini; izin dicek middleware per rute.
package rooms

import (
	"context"
	"net/http"
	"strconv"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/apperror"
	roomdto "github.com/example/siakad-backend/pkg/dto/room"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handlers need from the room service (dideklarasikan di sisi pemakai).
type Service interface {
	List(ctx context.Context, params pagination.Params, roomType, status string, minCapacity int) (pagination.Page[roomdto.Room], error)
	Get(ctx context.Context, id string) (*roomdto.Room, error)
	Create(ctx context.Context, actor *principal.Principal, req roomdto.CreateRoomRequest) (*roomdto.Room, error)
	Update(ctx context.Context, actor *principal.Principal, id string, req roomdto.UpdateRoomRequest) (*roomdto.Room, error)
	Delete(ctx context.Context, actor *principal.Principal, id string) error
}

type handler struct {
	svc         Service
	sortColumns map[string]string
}

func Routes(svc Service, sortColumns map[string]string) func(*apidoc.Router) {
	h := &handler{svc: svc, sortColumns: sortColumns}
	read := apidoc.Perm(permission.RoomRead)
	write := apidoc.Perm(permission.RoomRead, permission.RoomWrite)
	return func(r *apidoc.Router) {
		r.Get("/", h.list, apidoc.Op{ID: "listRooms", Summary: "Daftar ruang kuliah", Access: read,
			Query: roomdto.ListQuery{}, Resp: pagination.Page[roomdto.Room]{}, Sort: apidoc.Sort("code,asc", sortColumns)})
		r.Post("/", h.create, apidoc.Op{ID: "createRoom", Summary: "Tambah ruang kuliah", Access: write,
			Req: roomdto.CreateRoomRequest{}, Resp: roomdto.Room{}, Status: http.StatusCreated, Errors: conflict})
		r.Get("/{id}", h.get, apidoc.Op{ID: "getRoom", Summary: "Detail ruang kuliah", Access: read, Resp: roomdto.Room{}})
		r.Patch("/{id}", h.update, apidoc.Op{ID: "updateRoom", Summary: "Ubah ruang kuliah", Access: write,
			Req: roomdto.UpdateRoomRequest{}, Resp: roomdto.Room{}, Errors: conflict})
		r.Delete("/{id}", h.delete, apidoc.Op{ID: "deleteRoom", Summary: "Hapus ruang kuliah", Access: write})
	}
}

var conflict = []int{http.StatusConflict}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	params, err := pagination.Parse(q, h.sortColumns, "code,asc")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	minCapacity := 0
	if v := q.Get("minCapacity"); v != "" {
		if minCapacity, err = strconv.Atoi(v); err != nil {
			httpx.Error(w, r, apperror.FieldInvalid("minCapacity", "Kapasitas minimal harus berupa angka."))
			return
		}
	}
	page, err := h.svc.List(r.Context(), params, q.Get("type"), q.Get("status"), minCapacity)
	respond(w, r, http.StatusOK, page, err)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Get(r.Context(), httpx.Param(r, "id"))
	respond(w, r, http.StatusOK, out, err)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req roomdto.CreateRoomRequest
	// Bind: decode JSON + jalankan tag `validate`; gagal → 400 dengan errors[{field, message}].
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Create(r.Context(), principal.From(r.Context()), req)
	respond(w, r, http.StatusCreated, out, err)
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	var req roomdto.UpdateRoomRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := h.svc.Update(r.Context(), principal.From(r.Context()), httpx.Param(r, "id"), req)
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
