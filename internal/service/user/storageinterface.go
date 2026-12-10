package user

import (
	"context"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/principal"
)

// storage is the persistence contract of the user service (implemented by internal/storage/user).
type storage interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	List(ctx context.Context, f userdto.ListFilter) ([]userdto.Row, int64, error)
	Get(ctx context.Context, id string) (*userdto.Row, error)
	GetForUpdate(ctx context.Context, id string) (*userdto.Row, error)
	RolesForUsers(ctx context.Context, userIDs []string) (map[string][]principal.Role, error)
	Insert(ctx context.Context, rec userdto.NewRecord) error
	UpdateProfile(ctx context.Context, id, username string, email *string, fullName string, version int64, actorID *string) error
	SetStatus(ctx context.Context, id, status string, actorID *string) error
	UpdateNameEmail(ctx context.Context, id, fullName string, email *string, actorID *string) error
	ReplaceRoles(ctx context.Context, userID string, roleIDs []string, actorID *string) error
	FindRoleGrants(ctx context.Context, roleIDs []string) ([]userdto.RoleGrant, error)
	CountOtherActiveSuperAdmins(ctx context.Context, userID string) (int, error)
	UsernameExists(ctx context.Context, username string) (bool, error)
	FindRoleIDByCode(ctx context.Context, code string) (string, error)
}

// credentialManager is provided by the auth service: passwords, lockout, and sessions.
type credentialManager interface {
	AdminSetPassword(ctx context.Context, userID, username, newPassword string, actorID *string) error
	RevokeAllSessions(ctx context.Context, userID, reason string) (int64, error)
	Unlock(ctx context.Context, userID string, actorID *string) (bool, error)
	ListSessions(ctx context.Context, userID, currentSessionID string) ([]authdto.SessionInfo, error)
}

// auditRecorder writes audit_log entries (implemented by internal/service/audit).
type auditRecorder interface {
	Record(ctx context.Context, e auditdto.Entry) error
}
