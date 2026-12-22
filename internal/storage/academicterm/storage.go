package academicterm

import "github.com/example/siakad-backend/pkg/mysqldb"

const Module = "AcademicTerm"

// Storage handles MySQL persistence for the academic term module.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates an academic term Storage bound to the shared mysqldb.Storage pool.
// Method-methodnya memakai s.Conn(ctx), sehingga otomatis ikut transaksi bila dipanggil di dalam
// WithTx.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
