package role

import (
	"context"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	roledto "github.com/example/siakad-backend/pkg/dto/role"
)

// storage is the persistence contract of the role service (implemented by internal/storage/role).
type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	ListPermissions(ctx context.Context) ([]roledto.Permission, error)
	ExistingPermissionCodes(ctx context.Context, codes []string) ([]string, error)
	List(ctx context.Context) ([]roledto.Role, error)
	Get(ctx context.Context, id string) (*roledto.Role, error)
	GetForUpdate(ctx context.Context, id string) (*roledto.Role, error)
	Insert(ctx context.Context, rec roledto.NewRecord) error
	Update(ctx context.Context, id, name string, description *string, version int64, actorID *string) error
	ReplacePermissions(ctx context.Context, roleID string, codes []string) error
	Delete(ctx context.Context, id string) error
}

// auditRecorder writes audit_log entries (implemented by internal/service/audit).
type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
