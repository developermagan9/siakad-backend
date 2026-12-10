package role

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	roledto "github.com/example/siakad-backend/pkg/dto/role"
	"github.com/example/siakad-backend/pkg/mysqldb"
)

var (
	ErrNotFound        = errors.New("role not found")
	ErrCodeTaken       = errors.New("role code already used")
	ErrVersionConflict = errors.New("role version conflict")
)

// ListPermissions returns the permission catalogue ordered for display.
func (s *Storage) ListPermissions(ctx context.Context) ([]roledto.Permission, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	out := []roledto.Permission{}
	err := s.Conn(ctx).SelectContext(queryCtx, &out,
		`SELECT code, module, description, self_service FROM permission ORDER BY sort_order, code`)
	return out, err
}

type permissionFlagRow struct {
	Code        string `db:"code"`
	SelfService bool   `db:"self_service"`
}

// PermissionFlags returns, for each existing code in codes, whether it is self-service. Unknown
// codes are absent from the map.
func (s *Storage) PermissionFlags(ctx context.Context, codes []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(codes) == 0 {
		return out, nil
	}
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query, args, err := mysqldb.In(`SELECT code, self_service FROM permission WHERE code IN (?)`, codes)
	if err != nil {
		return nil, err
	}
	var rows []permissionFlagRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, args...); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Code] = r.SelfService
	}
	return out, nil
}

type roleRow struct {
	ID          string         `db:"id"`
	Code        string         `db:"code"`
	Name        string         `db:"name"`
	Description sql.NullString `db:"description"`
	Builtin     bool           `db:"is_builtin"`
	UserCount   int            `db:"user_count"`
	CreatedAt   time.Time      `db:"created_at"`
	UpdatedAt   time.Time      `db:"updated_at"`
	Version     int64          `db:"version"`
}

const roleSelect = `
	SELECT BIN_TO_UUID(r.id) AS id, r.code, r.name, r.description, r.is_builtin,
	       (SELECT COUNT(*) FROM user_role ur WHERE ur.role_id = r.id) AS user_count,
	       r.created_at, r.updated_at, r.version
	  FROM role r`

// List returns every role (built-in first, then by name) with permissions and user counts.
func (s *Storage) List(ctx context.Context) ([]roledto.Role, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var rows []roleRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, roleSelect+` ORDER BY r.is_builtin DESC, r.name`); err != nil {
		return nil, err
	}
	perms, err := s.permissionsByRole(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]roledto.Role, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDTO(r, perms[r.ID]))
	}
	return out, nil
}

// Get loads one role.
func (s *Storage) Get(ctx context.Context, id string) (*roledto.Role, error) {
	return s.get(ctx, id, false)
}

// GetForUpdate loads one role and locks its row until the transaction ends.
func (s *Storage) GetForUpdate(ctx context.Context, id string) (*roledto.Role, error) {
	return s.get(ctx, id, true)
}

func (s *Storage) get(ctx context.Context, id string, lock bool) (*roledto.Role, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := roleSelect + ` WHERE r.id = UUID_TO_BIN(?)`
	if lock {
		query += ` FOR UPDATE`
	}
	var row roleRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	perms, err := s.permissionsByRole(ctx, id)
	if err != nil {
		return nil, err
	}
	dto := toDTO(row, perms[row.ID])
	return &dto, nil
}

type rolePermRow struct {
	RoleID string `db:"role_id"`
	Code   string `db:"permission_code"`
}

func (s *Storage) permissionsByRole(ctx context.Context, roleID string) (map[string][]string, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `SELECT BIN_TO_UUID(rp.role_id) AS role_id, rp.permission_code
	            FROM role_permission rp
	            JOIN permission p ON p.code = rp.permission_code`
	var args []any
	if roleID != "" {
		query += ` WHERE rp.role_id = UUID_TO_BIN(?)`
		args = append(args, roleID)
	}
	query += ` ORDER BY p.sort_order, p.code`
	var rows []rolePermRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, args...); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range rows {
		out[r.RoleID] = append(out[r.RoleID], r.Code)
	}
	return out, nil
}

// Insert creates a role.
func (s *Storage) Insert(ctx context.Context, rec roledto.NewRecord) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO role (id, code, name, description, is_builtin, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, ?, 0, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, rec.Code, rec.Name, storage.PtrOrNil(rec.Description), rec.CreatedBy, rec.CreatedBy)
	if key, ok := mysqldb.DuplicateKey(err); ok && key == "uk_role_code" {
		return ErrCodeTaken
	}
	return err
}

// Update changes name and description if the version still matches.
func (s *Storage) Update(ctx context.Context, id, name string, description *string, version int64, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE role SET name = ?, description = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		name, storage.PtrOrNil(description), actorID, id, version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// ReplacePermissions sets exactly the given permissions for a role.
func (s *Storage) ReplacePermissions(ctx context.Context, roleID string, codes []string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	if _, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM role_permission WHERE role_id = UUID_TO_BIN(?)`, roleID); err != nil {
		return err
	}
	if len(codes) == 0 {
		return nil
	}
	values := strings.TrimSuffix(strings.Repeat("(UUID_TO_BIN(?), ?), ", len(codes)), ", ")
	args := make([]any, 0, len(codes)*2)
	for _, c := range codes {
		args = append(args, roleID, c)
	}
	_, err := s.Conn(ctx).ExecContext(queryCtx, `INSERT INTO role_permission (role_id, permission_code) VALUES `+values, args...)
	return err
}

// Delete removes a role (its role_permission rows cascade).
func (s *Storage) Delete(ctx context.Context, id string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM role WHERE id = UUID_TO_BIN(?) AND is_builtin = 0`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func toDTO(r roleRow, perms []string) roledto.Role {
	if perms == nil {
		perms = []string{}
	}
	return roledto.Role{
		ID:          r.ID,
		Code:        r.Code,
		Name:        r.Name,
		Description: storage.NullStringPtr(r.Description),
		Builtin:     r.Builtin,
		Permissions: perms,
		UserCount:   r.UserCount,
		CreatedAt:   r.CreatedAt.UTC(),
		UpdatedAt:   r.UpdatedAt.UTC(),
		Version:     r.Version,
	}
}
