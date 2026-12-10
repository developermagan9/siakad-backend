// Package room manages ruang kuliah (master data). Ini modul contoh tutorial "menambah fitur":
// service berisi aturan bisnis, transaksi, dan audit; handler HTTP hanya meneruskan request.
package room

import (
	"context"
	"errors"
	"strings"

	roomstorage "github.com/example/siakad-backend/internal/storage/room"
	"github.com/example/siakad-backend/pkg/apperror"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	roomdto "github.com/example/siakad-backend/pkg/dto/room"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/principal"
)

const Module = "Room"

// Service manages rooms.
type Service struct {
	storage storage
	audit   auditRecorder
}

func NewService(storageDB *mysqldb.Storage, audit auditRecorder) *Service {
	return &Service{storage: roomstorage.NewStorage(storageDB), audit: audit}
}

// SortColumns are the sortable fields of GET /rooms.
func SortColumns() map[string]string { return roomstorage.SortColumns }

// List returns one page of rooms. Filter query string divalidasi di sini (bukan oleh tag validate,
// karena tidak lewat httpx.Bind) dan menghasilkan error per field yang sama formatnya.
func (svc *Service) List(ctx context.Context, params pagination.Params, roomType, status string, minCapacity int) (pagination.Page[roomdto.Room], error) {
	switch roomdto.RoomType(roomType) {
	case "", roomdto.TypeKelas, roomdto.TypeLab, roomdto.TypeAula, roomdto.TypeSeminar:
	default:
		return pagination.Page[roomdto.Room]{}, apperror.FieldInvalid("type", "Tipe harus KELAS, LAB, AULA, atau SEMINAR.")
	}
	switch roomdto.RoomStatus(status) {
	case "", roomdto.StatusActive, roomdto.StatusInactive:
	default:
		return pagination.Page[roomdto.Room]{}, apperror.FieldInvalid("status", "Status harus ACTIVE atau INACTIVE.")
	}
	if minCapacity < 0 || minCapacity > 1000 {
		return pagination.Page[roomdto.Room]{}, apperror.FieldInvalid("minCapacity", "Kapasitas minimal harus 0–1000.")
	}
	items, total, err := svc.storage.List(ctx, roomstorage.ListFilter{Page: params, Type: roomType, Status: status, MinCapacity: minCapacity})
	if err != nil {
		return pagination.Page[roomdto.Room]{}, err
	}
	return pagination.NewPage(items, params, total), nil
}

// Get returns one room.
func (svc *Service) Get(ctx context.Context, id string) (*roomdto.Room, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	r, err := svc.storage.Get(ctx, id, false)
	if errors.Is(err, roomstorage.ErrNotFound) {
		return nil, notFound()
	}
	return r, err
}

// Create adds a room. Bentuk data (kode huruf kapital, kapasitas 1–1000, dst.) sudah divalidasi
// tag `validate` di DTO; di sini tinggal aturan yang butuh database (kode unik). Insert dan catatan
// audit berada dalam SATU transaksi: keduanya tersimpan atau tidak sama sekali.
func (svc *Service) Create(ctx context.Context, actor *principal.Principal, req roomdto.CreateRoomRequest) (*roomdto.Room, error) {
	rec := roomdto.Record{
		ID: ids.New(), Code: req.Code, Name: strings.TrimSpace(req.Name),
		Building: strings.TrimSpace(req.Building), Floor: req.Floor, Capacity: req.Capacity, Type: req.Type,
		Status: roomdto.StatusActive, Notes: trimPtr(req.Notes), ActorID: &actor.UserID,
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		if err := svc.storage.Insert(ctx, rec); err != nil {
			return mapErr(err)
		}
		return svc.record(ctx, actor, "ROOM_CREATED", rec.ID, nil, snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, rec.ID)
}

// Update changes a room. Baris dikunci (FOR UPDATE) lalu versinya dicek, supaya dua admin yang
// menyimpan bersamaan tidak saling menimpa diam-diam (409 VERSION_CONFLICT).
func (svc *Service) Update(ctx context.Context, actor *principal.Principal, id string, req roomdto.UpdateRoomRequest) (*roomdto.Room, error) {
	rec := roomdto.Record{
		ID: id, Code: req.Code, Name: strings.TrimSpace(req.Name),
		Building: strings.TrimSpace(req.Building), Floor: req.Floor, Capacity: req.Capacity, Type: req.Type,
		Status: req.Status, Notes: trimPtr(req.Notes), ActorID: &actor.UserID, Version: *req.Version,
	}
	err := svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lock(ctx, id)
		if err != nil {
			return err
		}
		if before.Version != rec.Version {
			return apperror.VersionConflict()
		}
		if err := svc.storage.Update(ctx, rec); err != nil {
			return mapErr(err)
		}
		return svc.record(ctx, actor, "ROOM_UPDATED", id, roomSnapshot(before), snapshot(rec))
	})
	if err != nil {
		return nil, err
	}
	return svc.Get(ctx, id)
}

// Delete removes a room.
//
// Catatan untuk modul berikutnya: begitu tabel lain (mis. jadwal kuliah) mereferensikan room,
// tambahkan pengecekan di sini dan kembalikan apperror.Conflict("ROOM_IN_USE", ...) — pola yang
// sama dengan FACULTY_IN_USE di service/faculty — lalu sarankan menonaktifkan ruang (status
// INACTIVE) alih-alih menghapus.
func (svc *Service) Delete(ctx context.Context, actor *principal.Principal, id string) error {
	return svc.storage.WithTx(ctx, func(ctx context.Context) error {
		before, err := svc.lock(ctx, id)
		if err != nil {
			return err
		}
		if err := svc.storage.Delete(ctx, id); err != nil {
			return err
		}
		return svc.record(ctx, actor, "ROOM_DELETED", id, roomSnapshot(before), nil)
	})
}

func (svc *Service) lock(ctx context.Context, id string) (*roomdto.Room, error) {
	if !ids.Valid(id) {
		return nil, notFound()
	}
	r, err := svc.storage.Get(ctx, id, true)
	if errors.Is(err, roomstorage.ErrNotFound) {
		return nil, notFound()
	}
	return r, err
}

func (svc *Service) record(ctx context.Context, actor *principal.Principal, action, id string, before, after any) error {
	if svc.audit == nil {
		return nil
	}
	return svc.audit.Record(ctx, auditdto.Entry{ActorID: &actor.UserID, Action: action, Entity: "room", EntityID: id, Before: before, After: after})
}

func snapshot(r roomdto.Record) map[string]any {
	return map[string]any{"code": r.Code, "name": r.Name, "building": r.Building, "floor": r.Floor,
		"capacity": r.Capacity, "type": r.Type, "status": r.Status, "notes": r.Notes}
}

func roomSnapshot(r *roomdto.Room) map[string]any {
	return map[string]any{"code": r.Code, "name": r.Name, "building": r.Building, "floor": r.Floor,
		"capacity": r.Capacity, "type": r.Type, "status": r.Status, "notes": r.Notes}
}

// mapErr translates storage errors into API errors with stable codes (dipakai frontend).
func mapErr(err error) error {
	switch {
	case errors.Is(err, roomstorage.ErrCodeTaken):
		return apperror.Conflict("ROOM_CODE_TAKEN", "Kode ruang sudah dipakai.").WithField("code", "Kode ruang sudah dipakai.")
	case errors.Is(err, roomstorage.ErrVersionConflict):
		return apperror.VersionConflict()
	default:
		return err
	}
}

func notFound() *apperror.Error {
	return apperror.NotFound("ROOM_NOT_FOUND", "Ruang tidak ditemukan.")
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
