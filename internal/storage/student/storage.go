package student

import "github.com/example/siakad-backend/pkg/mysqldb"

const Module = "Student"

// Storage handles MySQL persistence for the student module.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates a student Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
