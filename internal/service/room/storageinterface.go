package room

import (
	"context"

	roomstorage "github.com/example/siakad-backend/internal/storage/room"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	roomdto "github.com/example/siakad-backend/pkg/dto/room"
)

// storage is what the service needs from internal/storage/room. Interface dideklarasikan di sisi
// PEMAKAI (service), bukan di storage, sehingga service mudah diuji dan batas modul tetap jelas.
type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f roomstorage.ListFilter) ([]roomdto.Room, int64, error)
	Get(ctx context.Context, id string, lock bool) (*roomdto.Room, error)
	Insert(ctx context.Context, rec roomdto.Record) error
	Update(ctx context.Context, rec roomdto.Record) error
	Delete(ctx context.Context, id string) error
}

// auditRecorder is implemented by service/audit. Modul lain dipakai lewat interface kecil seperti
// ini, bukan dengan mengimpor storage modul lain (ditegakkan internal/architecture_test.go).
type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
