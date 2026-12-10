package audit

import "github.com/example/siakad-backend/pkg/mysqldb"

const (
	Module        = "Audit"
	TableAuditLog = "audit_log"
)

// Storage appends rows to the append-only audit_log table.
type Storage struct {
	*mysqldb.Storage
}

// NewStorage creates an audit Storage bound to the shared mysqldb.Storage pool.
func NewStorage(storageDB *mysqldb.Storage) *Storage {
	return &Storage{Storage: storageDB}
}
