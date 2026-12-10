package faculty

import "github.com/example/siakad-backend/pkg/mysqldb"

const Module = "Faculty"

// Storage handles MySQL persistence for the faculty module.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates a faculty Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
