package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/principal"
)

var (
	ErrUserNotFound          = errors.New("app_user not found")
	ErrSessionNotFound       = errors.New("user_session not found")
	ErrRefreshTokenNotFound  = errors.New("refresh_token not found")
	ErrRefreshTokenRotated   = errors.New("refresh_token already rotated")
	ErrResetTokenNotFound    = errors.New("password_reset_token not found")
	ErrResetTokenAlreadyUsed = errors.New("password_reset_token already used")
)

// ---- Credentials -----------------------------------------------------------------------------

type credentialRow struct {
	ID                 string         `db:"id"`
	Username           string         `db:"username"`
	Email              sql.NullString `db:"email"`
	FullName           string         `db:"full_name"`
	PasswordHash       string         `db:"password_hash"`
	Status             string         `db:"status"`
	MustChangePassword bool           `db:"must_change_password"`
	FailedLoginCount   int            `db:"failed_login_count"`
	LockedUntil        sql.NullTime   `db:"locked_until"`
}

func (r credentialRow) toDTO() *authdto.UserCredential {
	return &authdto.UserCredential{
		ID:                 r.ID,
		Username:           r.Username,
		Email:              storage.NullStringPtr(r.Email),
		FullName:           r.FullName,
		PasswordHash:       r.PasswordHash,
		Status:             r.Status,
		MustChangePassword: r.MustChangePassword,
		FailedLoginCount:   r.FailedLoginCount,
		LockedUntil:        storage.NullTimePtr(r.LockedUntil),
	}
}

const credentialColumns = `
	BIN_TO_UUID(id) AS id, username, email, full_name, password_hash, status,
	must_change_password, failed_login_count, locked_until`

// FindCredentialByIdentity looks a user up by username (NIM/NIP) or email. The column collation is
// case-insensitive, so "SuperAdmin" and "superadmin" match the same account.
func (s *Storage) FindCredentialByIdentity(ctx context.Context, identity string) (*authdto.UserCredential, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `SELECT ` + credentialColumns + ` FROM app_user WHERE username = ? OR email = ? LIMIT 1`
	var row credentialRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, identity, identity); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return row.toDTO(), nil
}

// FindCredentialByID loads a user's credential row.
func (s *Storage) FindCredentialByID(ctx context.Context, userID string) (*authdto.UserCredential, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `SELECT ` + credentialColumns + ` FROM app_user WHERE id = UUID_TO_BIN(?)`
	var row credentialRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return row.toDTO(), nil
}

// RegisterFailedLogin increments the failure counter under a row lock. When it reaches
// maxFailures the account is locked until lockUntil and the counter restarts from zero. It returns
// the lock expiry when this failure triggered a lock.
func (s *Storage) RegisterFailedLogin(ctx context.Context, userID string, maxFailures int, lockUntil time.Time) (*time.Time, error) {
	var locked *time.Time
	err := s.WithTx(ctx, func(ctx context.Context) error {
		queryCtx, cancel := s.QueryContext(ctx)
		defer cancel()

		var count int
		if err := s.Conn(ctx).GetContext(queryCtx, &count,
			`SELECT failed_login_count FROM app_user WHERE id = UUID_TO_BIN(?) FOR UPDATE`, userID); err != nil {
			return err
		}
		count++
		if count >= maxFailures {
			until := lockUntil.UTC()
			locked = &until
			_, err := s.Conn(ctx).ExecContext(queryCtx,
				`UPDATE app_user SET failed_login_count = 0, locked_until = ? WHERE id = UUID_TO_BIN(?)`,
				until, userID)
			return err
		}
		_, err := s.Conn(ctx).ExecContext(queryCtx,
			`UPDATE app_user SET failed_login_count = ? WHERE id = UUID_TO_BIN(?)`, count, userID)
		return err
	})
	return locked, err
}

// MarkLoginSuccess clears the failure counter and lock and records the login time.
func (s *Storage) MarkLoginSuccess(ctx context.Context, userID string, at time.Time) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user
		   SET failed_login_count = 0, locked_until = NULL, last_login_at = ?
		 WHERE id = UUID_TO_BIN(?)`, at.UTC(), userID)
	return err
}

// Unlock clears a temporary lockout.
func (s *Storage) Unlock(ctx context.Context, userID string, actorID *string) (bool, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user
		   SET failed_login_count = 0, locked_until = NULL, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, actorID, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// UpdatePassword stores a new hash, sets whether it must be changed at next login, and clears any
// lockout.
func (s *Storage) UpdatePassword(ctx context.Context, userID, hash string, mustChange bool, at time.Time, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE app_user
		   SET password_hash = ?, must_change_password = ?, password_changed_at = ?,
		       failed_login_count = 0, locked_until = NULL,
		       updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, hash, mustChange, at.UTC(), actorID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// ---- Principal -------------------------------------------------------------------------------

type principalRow struct {
	UserID             string         `db:"user_id"`
	Username           string         `db:"username"`
	Email              sql.NullString `db:"email"`
	FullName           string         `db:"full_name"`
	Status             string         `db:"status"`
	MustChangePassword bool           `db:"must_change_password"`
	SessionExpiresAt   time.Time      `db:"session_expires_at"`
	SessionRevokedAt   sql.NullTime   `db:"session_revoked_at"`
	StudentID          sql.NullString `db:"student_id"`
}

// FindPrincipal loads the user together with the given session (which must belong to the user) and
// the linked student record, if any, in one round trip.
func (s *Storage) FindPrincipal(ctx context.Context, userID, sessionID string) (*authdto.PrincipalRow, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT BIN_TO_UUID(u.id) AS user_id, u.username, u.email, u.full_name, u.status, u.must_change_password,
		       s.expires_at AS session_expires_at, s.revoked_at AS session_revoked_at,
		       BIN_TO_UUID(st.id) AS student_id
		  FROM app_user u
		  JOIN user_session s ON s.user_id = u.id
		  LEFT JOIN student st ON st.user_id = u.id
		 WHERE u.id = UUID_TO_BIN(?) AND s.id = UUID_TO_BIN(?)`
	var row principalRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, userID, sessionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSessionNotFound
		}
		return nil, err
	}
	return &authdto.PrincipalRow{
		UserID:             row.UserID,
		Username:           row.Username,
		Email:              storage.NullStringPtr(row.Email),
		FullName:           row.FullName,
		Status:             row.Status,
		MustChangePassword: row.MustChangePassword,
		SessionExpiresAt:   row.SessionExpiresAt.UTC(),
		SessionRevokedAt:   storage.NullTimePtr(row.SessionRevokedAt),
		StudentID:          storage.NullStringPtr(row.StudentID),
	}, nil
}

// ListUserRoles returns the roles assigned to a user ordered by name.
func (s *Storage) ListUserRoles(ctx context.Context, userID string) ([]principal.Role, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT BIN_TO_UUID(r.id) AS id, r.code, r.name
		  FROM user_role ur
		  JOIN role r ON r.id = ur.role_id
		 WHERE ur.user_id = UUID_TO_BIN(?)
		 ORDER BY r.name`
	roles := []principal.Role{}
	if err := s.Conn(ctx).SelectContext(queryCtx, &roles, query, userID); err != nil {
		return nil, err
	}
	return roles, nil
}

// ListUserPermissions returns the distinct permissions granted through the user's roles.
func (s *Storage) ListUserPermissions(ctx context.Context, userID string) ([]string, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT DISTINCT rp.permission_code
		  FROM user_role ur
		  JOIN role_permission rp ON rp.role_id = ur.role_id
		 WHERE ur.user_id = UUID_TO_BIN(?)
		 ORDER BY rp.permission_code`
	perms := []string{}
	if err := s.Conn(ctx).SelectContext(queryCtx, &perms, query, userID); err != nil {
		return nil, err
	}
	return perms, nil
}

// ListAllPermissionCodes returns every registered permission (a super admin holds all of them).
func (s *Storage) ListAllPermissionCodes(ctx context.Context) ([]string, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	perms := []string{}
	if err := s.Conn(ctx).SelectContext(queryCtx, &perms, `SELECT code FROM permission ORDER BY code`); err != nil {
		return nil, err
	}
	return perms, nil
}

// ---- Sessions & refresh tokens ---------------------------------------------------------------

// CreateSession inserts a new login session.
func (s *Storage) CreateSession(ctx context.Context, rec authdto.SessionRecord) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO user_session (id, user_id, ip_address, user_agent, created_at, last_seen_at, expires_at)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?, ?, ?, ?)`,
		rec.ID, rec.UserID, storage.PtrOrNil(rec.IPAddress), storage.PtrOrNil(rec.UserAgent),
		rec.CreatedAt.UTC(), rec.LastSeenAt.UTC(), rec.ExpiresAt.UTC())
	return err
}

// CreateRefreshToken inserts a hashed refresh token for a session.
func (s *Storage) CreateRefreshToken(ctx context.Context, rec authdto.RefreshTokenRecord) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO refresh_token (id, session_id, token_hash, expires_at)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?)`,
		rec.ID, rec.SessionID, rec.TokenHash, rec.ExpiresAt.UTC())
	return err
}

type refreshStateRow struct {
	TokenID          string       `db:"token_id"`
	SessionID        string       `db:"session_id"`
	UserID           string       `db:"user_id"`
	TokenExpiresAt   time.Time    `db:"token_expires_at"`
	RotatedAt        sql.NullTime `db:"rotated_at"`
	SessionExpiresAt time.Time    `db:"session_expires_at"`
	SessionRevokedAt sql.NullTime `db:"session_revoked_at"`
}

// FindRefreshToken loads a refresh token by hash together with its session.
func (s *Storage) FindRefreshToken(ctx context.Context, tokenHash string) (*authdto.RefreshTokenState, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT BIN_TO_UUID(t.id) AS token_id, BIN_TO_UUID(t.session_id) AS session_id,
		       BIN_TO_UUID(s.user_id) AS user_id, t.expires_at AS token_expires_at, t.rotated_at,
		       s.expires_at AS session_expires_at, s.revoked_at AS session_revoked_at
		  FROM refresh_token t
		  JOIN user_session s ON s.id = t.session_id
		 WHERE t.token_hash = ?`
	var row refreshStateRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, tokenHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrRefreshTokenNotFound
		}
		return nil, err
	}
	return &authdto.RefreshTokenState{
		TokenID:          row.TokenID,
		SessionID:        row.SessionID,
		UserID:           row.UserID,
		TokenExpiresAt:   row.TokenExpiresAt.UTC(),
		RotatedAt:        storage.NullTimePtr(row.RotatedAt),
		SessionExpiresAt: row.SessionExpiresAt.UTC(),
		SessionRevokedAt: storage.NullTimePtr(row.SessionRevokedAt),
	}, nil
}

// RotateRefreshToken marks oldTokenID as rotated (only if it was not rotated yet) and inserts next.
// It returns ErrRefreshTokenRotated when another request rotated the token first.
func (s *Storage) RotateRefreshToken(ctx context.Context, oldTokenID string, next authdto.RefreshTokenRecord, at time.Time) error {
	return s.WithTx(ctx, func(ctx context.Context) error {
		queryCtx, cancel := s.QueryContext(ctx)
		defer cancel()

		res, err := s.Conn(ctx).ExecContext(queryCtx, `
			UPDATE refresh_token
			   SET rotated_at = ?, replaced_by = UUID_TO_BIN(?)
			 WHERE id = UUID_TO_BIN(?) AND rotated_at IS NULL`, at.UTC(), next.ID, oldTokenID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrRefreshTokenRotated
		}
		return s.CreateRefreshToken(ctx, next)
	})
}

// TouchSession records activity on a session (called on refresh, not on every request).
func (s *Storage) TouchSession(ctx context.Context, sessionID string, ip, userAgent *string, at time.Time) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE user_session
		   SET last_seen_at = ?, ip_address = COALESCE(?, ip_address), user_agent = COALESCE(?, user_agent)
		 WHERE id = UUID_TO_BIN(?)`, at.UTC(), storage.PtrOrNil(ip), storage.PtrOrNil(userAgent), sessionID)
	return err
}

// RevokeSession revokes one active session. userID, when not empty, must own the session.
func (s *Storage) RevokeSession(ctx context.Context, sessionID, userID, reason string, at time.Time) (bool, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `
		UPDATE user_session SET revoked_at = ?, revoke_reason = ?
		 WHERE id = UUID_TO_BIN(?) AND revoked_at IS NULL`
	args := []any{at.UTC(), reason, sessionID}
	if userID != "" {
		query += ` AND user_id = UUID_TO_BIN(?)`
		args = append(args, userID)
	}
	res, err := s.Conn(ctx).ExecContext(queryCtx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RevokeUserSessions revokes every active session of a user except exceptSessionID (if not empty).
func (s *Storage) RevokeUserSessions(ctx context.Context, userID, reason, exceptSessionID string, at time.Time) (int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := `
		UPDATE user_session SET revoked_at = ?, revoke_reason = ?
		 WHERE user_id = UUID_TO_BIN(?) AND revoked_at IS NULL`
	args := []any{at.UTC(), reason, userID}
	if exceptSessionID != "" {
		query += ` AND id <> UUID_TO_BIN(?)`
		args = append(args, exceptSessionID)
	}
	res, err := s.Conn(ctx).ExecContext(queryCtx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type sessionRow struct {
	ID         string         `db:"id"`
	UserID     string         `db:"user_id"`
	IPAddress  sql.NullString `db:"ip_address"`
	UserAgent  sql.NullString `db:"user_agent"`
	CreatedAt  time.Time      `db:"created_at"`
	LastSeenAt time.Time      `db:"last_seen_at"`
	ExpiresAt  time.Time      `db:"expires_at"`
}

// ListActiveSessions returns non-revoked, non-expired sessions, most recently used first.
func (s *Storage) ListActiveSessions(ctx context.Context, userID string, now time.Time) ([]authdto.SessionRecord, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT BIN_TO_UUID(id) AS id, BIN_TO_UUID(user_id) AS user_id, ip_address, user_agent,
		       created_at, last_seen_at, expires_at
		  FROM user_session
		 WHERE user_id = UUID_TO_BIN(?) AND revoked_at IS NULL AND expires_at > ?
		 ORDER BY last_seen_at DESC
		 LIMIT 100`
	var rows []sessionRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, userID, now.UTC()); err != nil {
		return nil, err
	}
	out := make([]authdto.SessionRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, authdto.SessionRecord{
			ID:         r.ID,
			UserID:     r.UserID,
			IPAddress:  storage.NullStringPtr(r.IPAddress),
			UserAgent:  storage.NullStringPtr(r.UserAgent),
			CreatedAt:  r.CreatedAt.UTC(),
			LastSeenAt: r.LastSeenAt.UTC(),
			ExpiresAt:  r.ExpiresAt.UTC(),
		})
	}
	return out, nil
}

// ---- Password reset tokens -------------------------------------------------------------------

// CreatePasswordResetToken stores a hashed reset token.
func (s *Storage) CreatePasswordResetToken(ctx context.Context, rec authdto.PasswordResetRecord) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO password_reset_token (id, user_id, token_hash, expires_at, requested_ip)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?, ?)`,
		rec.ID, rec.UserID, rec.TokenHash, rec.ExpiresAt.UTC(), storage.PtrOrNil(rec.RequestedIP))
	return err
}

type resetRow struct {
	ID          string         `db:"id"`
	UserID      string         `db:"user_id"`
	TokenHash   string         `db:"token_hash"`
	ExpiresAt   time.Time      `db:"expires_at"`
	UsedAt      sql.NullTime   `db:"used_at"`
	RequestedIP sql.NullString `db:"requested_ip"`
}

// FindPasswordResetToken loads a reset token by hash.
func (s *Storage) FindPasswordResetToken(ctx context.Context, tokenHash string) (*authdto.PasswordResetRecord, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		SELECT BIN_TO_UUID(id) AS id, BIN_TO_UUID(user_id) AS user_id, token_hash, expires_at, used_at, requested_ip
		  FROM password_reset_token
		 WHERE token_hash = ?`
	var row resetRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, tokenHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrResetTokenNotFound
		}
		return nil, err
	}
	return &authdto.PasswordResetRecord{
		ID:          row.ID,
		UserID:      row.UserID,
		TokenHash:   row.TokenHash,
		ExpiresAt:   row.ExpiresAt.UTC(),
		UsedAt:      storage.NullTimePtr(row.UsedAt),
		RequestedIP: storage.NullStringPtr(row.RequestedIP),
	}, nil
}

// MarkPasswordResetTokenUsed consumes a token exactly once.
func (s *Storage) MarkPasswordResetTokenUsed(ctx context.Context, tokenID string, at time.Time) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE password_reset_token SET used_at = ?
		 WHERE id = UUID_TO_BIN(?) AND used_at IS NULL`, at.UTC(), tokenID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrResetTokenAlreadyUsed
	}
	return nil
}

// InvalidatePasswordResetTokens consumes every outstanding reset token of a user.
func (s *Storage) InvalidatePasswordResetTokens(ctx context.Context, userID string, at time.Time) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE password_reset_token SET used_at = ?
		 WHERE user_id = UUID_TO_BIN(?) AND used_at IS NULL`, at.UTC(), userID)
	return err
}
