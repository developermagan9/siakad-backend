package faculty

import (
	"context"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
)

type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	ListFaculties(ctx context.Context) ([]facultydto.Faculty, error)
	GetFaculty(ctx context.Context, id string, lock bool) (*facultydto.Faculty, error)
	InsertFaculty(ctx context.Context, id, code, name string, actorID *string) error
	UpdateFaculty(ctx context.Context, id, code, name string, version int64, actorID *string) error
	DeleteFaculty(ctx context.Context, id string) error
	ListStudyPrograms(ctx context.Context, facultyID string) ([]facultydto.StudyProgram, error)
	GetStudyProgram(ctx context.Context, id string, lock bool) (*facultydto.StudyProgram, error)
	InsertStudyProgram(ctx context.Context, id, facultyID, code, name, level string, actorID *string) error
	UpdateStudyProgram(ctx context.Context, id, facultyID, code, name, level string, version int64, actorID *string) error
	DeleteStudyProgram(ctx context.Context, id string) error
}

type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
