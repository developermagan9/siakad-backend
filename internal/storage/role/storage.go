package role

import "github.com/example/siakad-backend/pkg/mysqldb"

const (
	Module              = "Role"
	TableRole           = "role"
	TableRolePermission = "role_permission"
	TablePermission     = "permission"
)

// Storage handles roles, their permissions, and the permission catalogue.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates a role Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
