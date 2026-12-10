package user

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
	"github.com/example/siakad-backend/pkg/permission"
	"github.com/example/siakad-backend/pkg/principal"
)

var (
	ErrNotFound        = errors.New("app_user not found")
	ErrUsernameTaken   = errors.New("username already used")
	ErrEmailTaken      = errors.New("email already used")
	ErrVersionConflict = errors.New("app_user version conflict")
)

// SortColumns maps API sort fields to SQL columns for GET /users.
var SortColumns = map[string]string{
	"username":    "u.username",
	"fullName":    "u.full_name",
	"status":      "u.status",
	"createdAt":   "u.created_at",
	"lastLoginAt": "u.last_login_at",
}

type userRow struct {
	ID                 string         `db:"id"`
	Username           string         `db:"username"`
	FullName           string         `db:"full_name"`
	Email              sql.NullString `db:"email"`
	Status             string         `db:"status"`
	MustChangePassword bool           `db:"must_change_password"`
	LockedUntil        sql.NullTime   `db:"locked_until"`
	LastLoginAt        sql.NullTime   `db:"last_login_at"`
	PasswordChangedAt  sql.NullTime   `db:"password_changed_at"`
	CreatedAt          time.Time      `db:"created_at"`
	UpdatedAt          time.Time      `db:"updated_at"`
	Version            int64          `db:"version"`
}

func (r userRow) toDTO() userdto.Row {
	return userdto.Row{
		ID:                 r.ID,
		Username:           r.Username,
		FullName:           r.FullName,
		Email:              storage.NullStringPtr(r.Email),
		Status:             r.Status,
		MustChangePassword: r.MustChangePassword,
		LockedUntil:        storage.NullTimePtr(r.LockedUntil),
		LastLoginAt:        storage.NullTimePtr(r.LastLoginAt),
		PasswordChangedAt:  storage.NullTimePtr(r.PasswordChangedAt),
		CreatedAt:          r.CreatedAt.UTC(),
		UpdatedAt:          r.UpdatedAt.UTC(),
		Version:            r.Version,
	}
}

const userColumns = `
	BIN_TO_UUID(u.id) AS id, u.username, u.full_name, u.email, u.status, u.must_change_password,
	u.locked_until, u.last_login_at, u.password_changed_at, u.created_at, u.updated_at, u.version`

// List returns one page of users plus the total count for the filter.
func (s *Storage) List(ctx context.Context, f userdto.ListFilter) ([]userdto.Row, int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var where []string
	var args []any
	if q := f.Page.Q; q != "" {
		like := "%" + pagination.EscapeLike(q) + "%"
		where = append(where, `(u.username LIKE ? OR u.full_name LIKE ? OR u.email LIKE ?)`)
		args = append(args, like, like, like)
	}
	switch f.Status {
	case userdto.FilterActive, userdto.FilterDisabled:
		where = append(where, `u.status = ?`)
		args = append(args, f.Status)
	case userdto.FilterLocked:
		where = append(where, `u.locked_until > ?`)
		args = append(args, f.Now.UTC())
	}
	if f.RoleID != "" {
		where = append(where, `EXISTS (SELECT 1 FROM user_role ur WHERE ur.user_id = u.id AND ur.role_id = UUID_TO_BIN(?))`)
		args = append(args, f.RoleID)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.Conn(ctx).GetContext(queryCtx, &total, `SELECT COUNT(*) FROM app_user u`+whereSQL, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []userdto.Row{}, 0, nil
	}

	// OrderBy comes from the SortColumns whitelist; the id tiebreaker keeps paging stable.
	query := `SELECT ` + userColumns + ` FROM app_user u` + whereSQL +
		` ORDER BY ` + f.Page.OrderBy() + `, u.id LIMIT ? OFFSET ?`
	var rows []userRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, append(args, f.Page.Size, f.Page.Offset())...); err != nil {
		return nil, 0, err
	}
	out := make([]userdto.Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO())
	}
	return out, total, nil
}

// Get loads one user.
func (s *Storage) Get(ctx context.Context, id string) (*userdto.Row, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var row userRow
	err := s.Conn(ctx).GetContext(queryCtx, &row, `SELECT `+userColumns+` FROM app_user u WHERE u.id = UUID_TO_BIN(?)`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

// GetForUpdate loads one user and locks the row until the transaction ends.
func (s *Storage) GetForUpdate(ctx context.Context, id string) (*userdto.Row, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var row userRow
	err := s.Conn(ctx).GetContext(queryCtx, &row,
		`SELECT `+userColumns+` FROM app_user u WHERE u.id = UUID_TO_BIN(?) FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

type userRoleRow struct {
	UserID string `db:"user_id"`
	ID     string `db:"id"`
	Code   string `db:"code"`
	Name   string `db:"name"`
}

// RolesForUsers returns the roles of each user ID.
func (s *Storage) RolesForUsers(ctx context.Context, userIDs []string) (map[string][]principal.Role, error) {
	out := make(map[string][]principal.Role, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `
		SELECT BIN_TO_UUID(ur.user_id) AS user_id, BIN_TO_UUID(r.id) AS id, r.code, r.name
		  FROM user_role ur
		  JOIN role r ON r.id = ur.role_id
		 WHERE ur.user_id IN (` + uuidPlaceholders(len(userIDs)) + `)
		 ORDER BY r.name`
	var rows []userRoleRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, toArgs(userIDs)...); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], principal.Role{ID: r.ID, Code: r.Code, Name: r.Name})
	}
	return out, nil
}

// Insert creates a user.
func (s *Storage) Insert(ctx context.Context, rec userdto.NewRecord) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO app_user (id, username, email, full_name, password_hash, status, must_change_password,
		                      created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, ?, ?, 'ACTIVE', ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, rec.Username, storage.PtrOrNil(rec.Email), rec.FullName, rec.PasswordHash,
		rec.MustChangePassword, rec.CreatedBy, rec.CreatedBy)
	return mapDuplicate(err)
}

// UpdateProfile changes username, email and full name if the version still matches.
func (s *Storage) UpdateProfile(ctx context.Context, id, username string, email *string, fullName string, version int64, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user
		   SET username = ?, email = ?, full_name = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		username, storage.PtrOrNil(email), fullName, actorID, id, version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// UpdateNameEmail changes the full name and email of an account managed by another module (e.g. a
// student record), without optimistic locking.
func (s *Storage) UpdateNameEmail(ctx context.Context, id, fullName string, email *string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user SET full_name = ?, email = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, fullName, storage.PtrOrNil(email), actorID, id)
	return mapDuplicate(err)
}

// SetStatus changes ACTIVE/DISABLED.
func (s *Storage) SetStatus(ctx context.Context, id, status string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user SET status = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, status, actorID, id)
	return err
}

// ReplaceRoles sets exactly the given roles for a user.
func (s *Storage) ReplaceRoles(ctx context.Context, userID string, roleIDs []string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	if _, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM user_role WHERE user_id = UUID_TO_BIN(?)`, userID); err != nil {
		return err
	}
	for _, roleID := range roleIDs {
		if _, err := s.Conn(ctx).ExecContext(queryCtx, `
			INSERT INTO user_role (user_id, role_id, created_by)
			VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), UUID_TO_BIN(?))`, userID, roleID, actorID); err != nil {
			return err
		}
	}
	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user SET updated_by = UUID_TO_BIN(?), version = version + 1 WHERE id = UUID_TO_BIN(?)`,
		actorID, userID)
	return err
}

type roleGrantRow struct {
	ID         string         `db:"id"`
	Code       string         `db:"code"`
	Name       string         `db:"name"`
	Builtin    bool           `db:"is_builtin"`
	Permission sql.NullString `db:"permission_code"`
}

// FindRoleGrants loads roles by ID with the permissions an actor must hold to grant them, i.e.
// excluding self-service permissions. Unknown IDs are simply absent.
func (s *Storage) FindRoleGrants(ctx context.Context, roleIDs []string) ([]userdto.RoleGrant, error) {
	if len(roleIDs) == 0 {
		return []userdto.RoleGrant{}, nil
	}
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var rows []roleGrantRow
	err := s.Conn(ctx).SelectContext(queryCtx, &rows, `
		SELECT BIN_TO_UUID(r.id) AS id, r.code, r.name, r.is_builtin, rp.permission_code
		  FROM role r
		  LEFT JOIN (role_permission rp
		             JOIN permission p ON p.code = rp.permission_code AND p.self_service = 0)
		         ON rp.role_id = r.id
		 WHERE r.id IN (`+uuidPlaceholders(len(roleIDs))+`)
		 ORDER BY r.name, rp.permission_code`, toArgs(roleIDs)...)
	if err != nil {
		return nil, err
	}
	byID := map[string]*userdto.RoleGrant{}
	var order []string
	for _, r := range rows {
		g, ok := byID[r.ID]
		if !ok {
			g = &userdto.RoleGrant{ID: r.ID, Code: r.Code, Name: r.Name, Builtin: r.Builtin, Permissions: []string{}}
			byID[r.ID] = g
			order = append(order, r.ID)
		}
		if r.Permission.Valid {
			g.Permissions = append(g.Permissions, r.Permission.String)
		}
	}
	out := make([]userdto.RoleGrant, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

// CountOtherActiveSuperAdmins counts active super admins other than userID, locking their rows so
// two concurrent changes cannot both remove the last one.
func (s *Storage) CountOtherActiveSuperAdmins(ctx context.Context, userID string) (int, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var ids []string
	err := s.Conn(ctx).SelectContext(queryCtx, &ids, `
		SELECT BIN_TO_UUID(u.id)
		  FROM app_user u
		  JOIN user_role ur ON ur.user_id = u.id
		  JOIN role r ON r.id = ur.role_id
		 WHERE r.code = ? AND u.status = 'ACTIVE' AND u.id <> UUID_TO_BIN(?)
		 FOR UPDATE`, permission.SuperAdminRole, userID)
	return len(ids), err
}

// UsernameExists reports whether a username is already taken.
func (s *Storage) UsernameExists(ctx context.Context, username string) (bool, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var n int
	err := s.Conn(ctx).GetContext(queryCtx, &n, `SELECT COUNT(*) FROM app_user WHERE username = ?`, username)
	return n > 0, err
}

// FindRoleIDByCode returns the ID of a role code.
func (s *Storage) FindRoleIDByCode(ctx context.Context, code string) (string, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var id string
	err := s.Conn(ctx).GetContext(queryCtx, &id, `SELECT BIN_TO_UUID(id) FROM role WHERE code = ?`, code)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

func mapDuplicate(err error) error {
	if err == nil {
		return nil
	}
	if key, ok := mysqldb.DuplicateKey(err); ok {
		switch key {
		case "uk_app_user_username":
			return ErrUsernameTaken
		case "uk_app_user_email":
			return ErrEmailTaken
		}
	}
	return err
}

// uuidPlaceholders returns "UUID_TO_BIN(?), UUID_TO_BIN(?), ..." for n values.
func uuidPlaceholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("UUID_TO_BIN(?), ", n), ", ")
}

func toArgs(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
