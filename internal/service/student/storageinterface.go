package student

import (
	"context"
	"time"

	studentstorage "github.com/example/siakad-backend/internal/storage/student"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	studentdto "github.com/example/siakad-backend/pkg/dto/student"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/principal"
)

type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f studentstorage.ListFilter) ([]studentdto.Summary, int64, error)
	Get(ctx context.Context, id string, now time.Time) (*studentdto.Detail, error)
	GetByUserID(ctx context.Context, userID string, now time.Time) (*studentdto.Detail, error)
	GetForUpdate(ctx context.Context, id string) (*studentdto.Row, error)
	Insert(ctx context.Context, rec studentdto.Record) error
	Update(ctx context.Context, rec studentdto.Record) error
	StudyProgramExists(ctx context.Context, id string) (bool, error)
	LecturerExists(ctx context.Context, id string) (bool, error)
	NIMExists(ctx context.Context, nim string) (bool, error)
}

// accountManager is provided by the user service: the student's login account.
type accountManager interface {
	CreateLinkedAccount(ctx context.Context, actor *principal.Principal, in userdto.LinkedAccount) (string, error)
	UpdateLinkedAccount(ctx context.Context, actor *principal.Principal, userID, fullName string, email *string) error
}

// activator is provided by the auth service: first sign-in of a new account.
type activator interface {
	ActivationEmailAvailable() bool
	PrepareActivation(ctx context.Context, userID string, actorID *string) (func(), error)
	IssueTemporaryPassword(ctx context.Context, userID string, actorID *string) (string, error)
}

type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
