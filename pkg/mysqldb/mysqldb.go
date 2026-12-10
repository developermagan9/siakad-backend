package mysqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"

	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
)

// Querier is the subset of *sqlx.DB / *sqlx.Tx used by storage packages, so the same storage code
// runs inside or outside a transaction.
type Querier interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Storage wraps a bounded *sqlx.DB connection pool and query timeout configuration,
// mirroring common-go-modules/pkg/mysqldb.Storage in his-backend.
type Storage struct {
	Db       *sqlx.DB
	Log      *logger.Logger
	Timeout  time.Duration
	Timezone string
	Location *time.Location
}

// NewStorage creates a shared Storage dependency.
func NewStorage(db *sqlx.DB, log *logger.Logger, timeout time.Duration, timezone string, location *time.Location) *Storage {
	return &Storage{
		Db:       db,
		Log:      log,
		Timeout:  timeout,
		Timezone: timezone,
		Location: location,
	}
}

// DSN builds a go-sql-driver DSN that forces UTC and utf8mb4.
func DSN(conf config.DbMySQL) string {
	params := url.Values{}
	params.Set("parseTime", "true")
	params.Set("loc", "UTC")
	params.Set("charset", "utf8mb4")
	params.Set("collation", "utf8mb4_0900_ai_ci")
	params.Set("time_zone", "'+00:00'")
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?%s",
		conf.User, conf.Pass, conf.Host, conf.Port, conf.DbName, params.Encode())
}

// DbConnect opens a bounded MySQL connection pool enforcing UTC session timezone.
func DbConnect(log *logger.Logger, conf config.DbMySQL) (*sqlx.DB, error) {
	conf.Sanitize()

	db, err := sqlx.Open("mysql", DSN(conf))
	if err != nil {
		if log != nil {
			log.Error("failed to open MySQL connection", zap.Error(err))
		}
		return nil, err
	}

	db.SetMaxOpenConns(conf.MaxOpenConns)
	db.SetMaxIdleConns(conf.MaxIdleConns)
	db.SetConnMaxLifetime(conf.ConnMaxLifetime)
	db.SetConnMaxIdleTime(conf.ConnMaxIdleTime)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		if log != nil {
			log.Error("failed to ping MySQL", zap.Error(err))
		}
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

// QueryContext applies the configured storage timeout if the caller context has no tighter deadline.
func (s *Storage) QueryContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if s != nil && s.Timeout > 0 {
		return context.WithTimeout(ctx, s.Timeout)
	}
	return context.WithCancel(ctx)
}

type txKey struct{}

// Conn returns the transaction stored in ctx by WithTx, or the connection pool otherwise.
func (s *Storage) Conn(ctx context.Context) Querier {
	if tx, ok := ctx.Value(txKey{}).(*sqlx.Tx); ok && tx != nil {
		return tx
	}
	return s.Db
}

// WithTx runs fn inside one transaction. The transaction travels in the context, so every storage
// method called with that context (from any module) joins it; nested calls reuse the outer
// transaction. It commits when fn returns nil and rolls back on error or panic.
func (s *Storage) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if tx, ok := ctx.Value(txKey{}).(*sqlx.Tx); ok && tx != nil {
		return fn(ctx)
	}
	tx, err := s.Db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true
	return nil
}

// DuplicateKey returns the violated unique key name when err is a MySQL duplicate-entry error (1062).
func DuplicateKey(err error) (string, bool) {
	var myErr *mysql.MySQLError
	if !errors.As(err, &myErr) || myErr.Number != 1062 {
		return "", false
	}
	// Message format: Duplicate entry 'x' for key 'table.uk_name'
	msg := myErr.Message
	idx := strings.LastIndex(msg, "for key '")
	if idx < 0 {
		return "", true
	}
	key := strings.TrimSuffix(msg[idx+len("for key '"):], "'")
	if dot := strings.LastIndex(key, "."); dot >= 0 {
		key = key[dot+1:]
	}
	return key, true
}

// In expands a query containing `IN (?)` for a slice argument.
func In(query string, args ...any) (string, []any, error) {
	return sqlx.In(query, args...)
}
