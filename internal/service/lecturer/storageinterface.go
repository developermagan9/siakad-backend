package lecturer

import (
	"context"

	lecturerstorage "github.com/example/siakad-backend/internal/storage/lecturer"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	lecturerdto "github.com/example/siakad-backend/pkg/dto/lecturer"
)

type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f lecturerstorage.ListFilter) ([]lecturerdto.Lecturer, int64, error)
	Get(ctx context.Context, id string, lock bool) (*lecturerdto.Lecturer, error)
	Insert(ctx context.Context, rec lecturerdto.Record) error
	Update(ctx context.Context, rec lecturerdto.Record) error
	StudyProgramExists(ctx context.Context, id string) (bool, error)
}

type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
