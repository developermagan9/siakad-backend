package storage

import (
	"database/sql"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/mysqldb"
)

// DbConnect opens a bounded MySQL connection pool matching his-backend's storage.DbConnect.
func DbConnect(log *logger.Logger, dbCfg config.DbMySQL) (*sqlx.DB, error) {
	return mysqldb.DbConnect(log, dbCfg)
}

// NullStringPtr converts a sql.NullString to a nullable *string pointer.
func NullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	val := ns.String
	return &val
}

// NullTimePtr converts a sql.NullTime to a nullable *time.Time in UTC.
func NullTimePtr(nt sql.NullTime) *time.Time {
	if !nt.Valid {
		return nil
	}
	t := nt.Time.UTC()
	return &t
}

// StringOrNil returns nil for empty strings (to store NULL).
func StringOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// PtrOrNil returns nil for nil/empty string pointers (to store NULL).
func PtrOrNil(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}
