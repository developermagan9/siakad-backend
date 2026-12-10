// Package room holds the request/response shapes of the ruang kuliah module (/rooms).
//
// Tag `validate` dijalankan otomatis oleh httpx.Bind sebelum service dipanggil; pesan errornya
// (bahasa Indonesia) dibuat di pkg/validator. Validasi bentuk data ada di sini, aturan bisnis
// (mis. kode unik) ada di service.
package room

import (
	"time"

	"github.com/example/siakad-backend/pkg/pagination"
)

// Room types (room.type) and statuses (room.status); sama dengan CHECK di migrasi V9.
type RoomType string

const (
	TypeKelas   RoomType = "KELAS"
	TypeLab     RoomType = "LAB"
	TypeAula    RoomType = "AULA"
	TypeSeminar RoomType = "SEMINAR"
)

func (RoomType) Enum() []any { return []any{TypeKelas, TypeLab, TypeAula, TypeSeminar} }

type RoomStatus string

const (
	StatusActive   RoomStatus = "ACTIVE"
	StatusInactive RoomStatus = "INACTIVE"
)

func (RoomStatus) Enum() []any { return []any{StatusActive, StatusInactive} }

// ---- Requests --------------------------------------------------------------------------------

type CreateRoomRequest struct {
	Code     string   `json:"code" validate:"required,unitcode"`
	Name     string   `json:"name" validate:"required,max=100"`
	Building string   `json:"building" validate:"required,max=100"`
	Floor    *int     `json:"floor" validate:"omitempty,gte=-5,lte=100"`
	Capacity int      `json:"capacity" validate:"gte=1,lte=1000"`
	Type     RoomType `json:"type" validate:"required,oneof=KELAS LAB AULA SEMINAR"`
	Notes    *string  `json:"notes" validate:"omitempty,max=500"`
}

// UpdateRoomRequest replaces every editable field; Version must equal the version the client read
// (optimistic locking: 409 VERSION_CONFLICT when someone else saved in between).
type UpdateRoomRequest struct {
	Code     string     `json:"code" validate:"required,unitcode"`
	Name     string     `json:"name" validate:"required,max=100"`
	Building string     `json:"building" validate:"required,max=100"`
	Floor    *int       `json:"floor" validate:"omitempty,gte=-5,lte=100"`
	Capacity int        `json:"capacity" validate:"gte=1,lte=1000"`
	Type     RoomType   `json:"type" validate:"required,oneof=KELAS LAB AULA SEMINAR"`
	Status   RoomStatus `json:"status" validate:"required,oneof=ACTIVE INACTIVE"`
	Notes    *string    `json:"notes" validate:"omitempty,max=500"`
	Version  *int64     `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

// Room is an entry of GET /rooms and the body of GET /rooms/{id}.
type Room struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Building  string     `json:"building"`
	Floor     *int       `json:"floor"`
	Capacity  int        `json:"capacity"`
	Type      RoomType   `json:"type"`
	Status    RoomStatus `json:"status"`
	Notes     *string    `json:"notes"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	Version   int64      `json:"version"`
}

// Record is a room row to insert or update (dipakai service → storage).
type Record struct {
	ID       string
	Code     string
	Name     string
	Building string
	Floor    *int
	Capacity int
	Type     RoomType
	Status   RoomStatus
	Notes    *string
	ActorID  *string
	Version  int64
}

type ListQuery struct {
	pagination.Query
	Type        RoomType   `query:"type"`
	Status      RoomStatus `query:"status"`
	MinCapacity int        `query:"minCapacity" minimum:"0" maximum:"1000"`
}
