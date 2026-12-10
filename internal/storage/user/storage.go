package user

import "github.com/example/siakad-backend/pkg/mysqldb"

const (
	Module       = "User"
	TableAppUser = "app_user"
	TableRole    = "role"
	TableUserRol = "user_role"
)

// Storage handles user accounts (profile, status, role assignments) for the user management module.
// Credentials and sessions are owned by the auth storage.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates a user Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
