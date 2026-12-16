package lecturer

import (
	"context"

	userdto "github.com/example/siakad-backend/pkg/dto/user"

	lecturerstorage "github.com/example/siakad-backend/internal/storage/lecturer"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	lecturerdto "github.com/example/siakad-backend/pkg/dto/lecturer"
	"github.com/example/siakad-backend/pkg/principal"
)

type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f lecturerstorage.ListFilter) ([]lecturerdto.Lecturer, int64, error)
	Get(ctx context.Context, id string, lock bool) (*lecturerdto.Lecturer, error)
	Insert(ctx context.Context, rec lecturerdto.Record) error
	Update(ctx context.Context, rec lecturerdto.Record) error
	StudyProgramExists(ctx context.Context, id string) (bool, error)
	SetUserID(ctx context.Context, id, userID string, actorID *string) error
}

type accountManager interface {
	CreateLinkedAccount(ctx context.Context, actor *principal.Principal, in userdto.LinkedAccount) (string, error)
	UpdateLinkedAccount(ctx context.Context, actor *principal.Principal, userID, fullName string, email *string) error
}

type activator interface {
	ActivationEmailAvailable() bool
	PrepareActivation(ctx context.Context, userID string, actorID *string) (func(), error)
	IssueTemporaryPassword(ctx context.Context, userID string, actorID *string) (string, error)
}

type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
