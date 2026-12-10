package auth

import "github.com/example/siakad-backend/pkg/mysqldb"

const (
	Module             = "Auth"
	TableAppUser       = "app_user"
	TableUserSession   = "user_session"
	TableRefreshToken  = "refresh_token"
	TablePasswordReset = "password_reset_token"
)

// Storage handles credentials (password hash, lockout), sessions, refresh tokens, password reset
// tokens, and the role/permission lookups needed to build a request principal.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates an auth Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
