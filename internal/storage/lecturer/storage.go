package lecturer

import "github.com/example/siakad-backend/pkg/mysqldb"

const Module = "Lecturer"

// Storage handles MySQL persistence for the lecturer module.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates a lecturer Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
