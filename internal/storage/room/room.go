package room

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	roomdto "github.com/example/siakad-backend/pkg/dto/room"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
)

// Error storage dibuat generik (tanpa HTTP/pesan UI); service yang menerjemahkannya ke apperror.
var (
	ErrNotFound        = errors.New("room not found")
	ErrCodeTaken       = errors.New("room code already used")
	ErrVersionConflict = errors.New("room version conflict")
)

// SortColumns maps API sort fields to SQL columns for GET /rooms. Hanya kolom di sini yang boleh
// dipakai ?sort= (whitelist), jadi input pengguna tidak pernah masuk ke SQL sebagai teks mentah.
var SortColumns = map[string]string{
	"code":     "r.code",
	"name":     "r.name",
	"building": "r.building",
	"capacity": "r.capacity",
}

// ListFilter narrows GET /rooms.
type ListFilter struct {
	Page        pagination.Params
	Type        string
	Status      string
	MinCapacity int
}

type roomRow struct {
	ID        string         `db:"id"`
	Code      string         `db:"code"`
	Name      string         `db:"name"`
	Building  string         `db:"building"`
	Floor     sql.NullInt32  `db:"floor"`
	Capacity  int            `db:"capacity"`
	Type      string         `db:"type"`
	Status    string         `db:"status"`
	Notes     sql.NullString `db:"notes"`
	CreatedAt time.Time      `db:"created_at"`
	UpdatedAt time.Time      `db:"updated_at"`
	Version   int64          `db:"version"`
}

func (r roomRow) toDTO() roomdto.Room {
	var floor *int
	if r.Floor.Valid {
		f := int(r.Floor.Int32)
		floor = &f
	}
	return roomdto.Room{
		ID: r.ID, Code: r.Code, Name: r.Name, Building: r.Building, Floor: floor,
		Capacity: r.Capacity, Type: roomdto.RoomType(r.Type), Status: roomdto.RoomStatus(r.Status), Notes: storage.NullStringPtr(r.Notes),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), Version: r.Version,
	}
}

const roomSelect = `
	SELECT BIN_TO_UUID(r.id) AS id, r.code, r.name, r.building, r.floor, r.capacity, r.type, r.status,
	       r.notes, r.created_at, r.updated_at, r.version
	  FROM room r`

// List returns one page of rooms and the total for the filter.
func (s *Storage) List(ctx context.Context, f ListFilter) ([]roomdto.Room, int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	// WHERE disusun dari potongan tetap + placeholder `?`; nilai filter selalu lewat args.
	var where []string
	var args []any
	if q := f.Page.Q; q != "" {
		like := "%" + pagination.EscapeLike(q) + "%"
		where = append(where, `(r.code LIKE ? OR r.name LIKE ? OR r.building LIKE ?)`)
		args = append(args, like, like, like)
	}
	if f.Type != "" {
		where = append(where, `r.type = ?`)
		args = append(args, f.Type)
	}
	if f.Status != "" {
		where = append(where, `r.status = ?`)
		args = append(args, f.Status)
	}
	if f.MinCapacity > 0 {
		where = append(where, `r.capacity >= ?`)
		args = append(args, f.MinCapacity)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.Conn(ctx).GetContext(queryCtx, &total, `SELECT COUNT(*) FROM room r`+whereSQL, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []roomdto.Room{}, 0, nil
	}
	var rows []roomRow
	// r.id sebagai pengurut terakhir agar urutan stabil antar halaman.
	query := roomSelect + whereSQL + ` ORDER BY ` + f.Page.OrderBy() + `, r.id LIMIT ? OFFSET ?`
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, append(args, f.Page.Size, f.Page.Offset())...); err != nil {
		return nil, 0, err
	}
	out := make([]roomdto.Room, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO())
	}
	return out, total, nil
}

// Get loads one room; lock adds FOR UPDATE (pakai di dalam WithTx sebelum mengubah/menghapus).
func (s *Storage) Get(ctx context.Context, id string, lock bool) (*roomdto.Room, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := roomSelect + ` WHERE r.id = UUID_TO_BIN(?)`
	if lock {
		query += ` FOR UPDATE`
	}
	var row roomRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

// Insert creates a room.
func (s *Storage) Insert(ctx context.Context, rec roomdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO room (id, code, name, building, floor, capacity, type, status, notes, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, ?, ?, ?, ?, ?, ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, rec.Code, rec.Name, rec.Building, intPtrOrNil(rec.Floor), rec.Capacity, rec.Type, rec.Status,
		storage.PtrOrNil(rec.Notes), rec.ActorID, rec.ActorID)
	return mapDuplicate(err)
}

// Update changes a room only if the version still matches (optimistic locking), then bumps it.
func (s *Storage) Update(ctx context.Context, rec roomdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE room
		   SET code = ?, name = ?, building = ?, floor = ?, capacity = ?, type = ?, status = ?, notes = ?,
		       updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		rec.Code, rec.Name, rec.Building, intPtrOrNil(rec.Floor), rec.Capacity, rec.Type, rec.Status,
		storage.PtrOrNil(rec.Notes), rec.ActorID, rec.ID, rec.Version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// Delete removes a room.
func (s *Storage) Delete(ctx context.Context, id string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM room WHERE id = UUID_TO_BIN(?)`, id)
	return err
}

// mapDuplicate turns MySQL error 1062 on uk_room_code (unique key dari migrasi V9) into ErrCodeTaken.
func mapDuplicate(err error) error {
	if key, ok := mysqldb.DuplicateKey(err); ok && key == "uk_room_code" {
		return ErrCodeTaken
	}
	return err
}

func intPtrOrNil(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
