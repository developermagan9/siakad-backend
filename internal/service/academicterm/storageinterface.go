package academicterm

import (
	"context"

	termstorage "github.com/example/siakad-backend/internal/storage/academicterm"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
)

// storage is what the service needs from internal/storage/academicterm (dideklarasikan di sisi
// pemakai).
type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f termstorage.ListFilter) ([]termdto.AcademicTerm, int64, error)
	Get(ctx context.Context, id string, lock bool) (*termdto.AcademicTerm, error)
	GetActive(ctx context.Context, lock bool) (*termdto.AcademicTerm, error)
	Insert(ctx context.Context, rec termdto.Record) error
	Update(ctx context.Context, rec termdto.Record) error
	SetActive(ctx context.Context, id string, active bool, actorID *string) error
	Delete(ctx context.Context, id string) error
}

// auditRecorder is implemented by service/audit.
type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
