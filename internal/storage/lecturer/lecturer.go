package lecturer

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	lecturerdto "github.com/example/siakad-backend/pkg/dto/lecturer"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
)

var (
	ErrNotFound        = errors.New("lecturer not found")
	ErrNIDNTaken       = errors.New("nidn already used")
	ErrVersionConflict = errors.New("lecturer version conflict")
)

// SortColumns maps API sort fields to SQL columns for GET /lecturers.
var SortColumns = map[string]string{
	"fullName": "l.full_name",
	"nidn":     "l.nidn",
	"status":   "l.status",
}

// ListFilter narrows GET /lecturers.
type ListFilter struct {
	Page           pagination.Params
	StudyProgramID string
	Status         string
}

type lecturerRow struct {
	ID           string         `db:"id"`
	NIDN         sql.NullString `db:"nidn"`
	FullName     string         `db:"full_name"`
	Email        sql.NullString `db:"email"`
	UserID       sql.NullString `db:"user_id"`
	SPID         sql.NullString `db:"sp_id"`
	SPCode       sql.NullString `db:"sp_code"`
	SPName       sql.NullString `db:"sp_name"`
	SPLevel      sql.NullString `db:"sp_level"`
	Status       string         `db:"status"`
	AdviseeCount int            `db:"advisee_count"`
	CreatedAt    time.Time      `db:"created_at"`
	UpdatedAt    time.Time      `db:"updated_at"`
	Version      int64          `db:"version"`
}

func (r lecturerRow) toDTO() lecturerdto.Lecturer {
	var sp *lecturerdto.StudyProgramRef
	if r.SPID.Valid {
		sp = &lecturerdto.StudyProgramRef{ID: r.SPID.String, Code: r.SPCode.String, Name: r.SPName.String, Level: facultydto.StudyProgramLevel(r.SPLevel.String)}
	}
	return lecturerdto.Lecturer{
		ID: r.ID, NIDN: storage.NullStringPtr(r.NIDN), FullName: r.FullName,
		Email: storage.NullStringPtr(r.Email), UserID: storage.NullStringPtr(r.UserID), StudyProgram: sp, Status: lecturerdto.LecturerStatus(r.Status),
		AdviseeCount: r.AdviseeCount, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		Version: r.Version,
	}
}

const lecturerSelect = `
	SELECT BIN_TO_UUID(l.id) AS id, l.nidn, l.full_name, l.email, BIN_TO_UUID(l.user_id) AS user_id,
	       BIN_TO_UUID(sp.id) AS sp_id, sp.code AS sp_code, sp.name AS sp_name, sp.level AS sp_level,
	       l.status, (SELECT COUNT(*) FROM student st WHERE st.advisor_id = l.id) AS advisee_count,
	       l.created_at, l.updated_at, l.version
	  FROM lecturer l
	  LEFT JOIN study_program sp ON sp.id = l.study_program_id`

// List returns one page of lecturers and the total for the filter.
func (s *Storage) List(ctx context.Context, f ListFilter) ([]lecturerdto.Lecturer, int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var where []string
	var args []any
	if q := f.Page.Q; q != "" {
		like := "%" + pagination.EscapeLike(q) + "%"
		where = append(where, `(l.full_name LIKE ? OR l.nidn LIKE ? OR l.email LIKE ?)`)
		args = append(args, like, like, like)
	}
	if f.StudyProgramID != "" {
		where = append(where, `l.study_program_id = UUID_TO_BIN(?)`)
		args = append(args, f.StudyProgramID)
	}
	if f.Status != "" {
		where = append(where, `l.status = ?`)
		args = append(args, f.Status)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	if err := s.Conn(ctx).GetContext(queryCtx, &total, `SELECT COUNT(*) FROM lecturer l`+whereSQL, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []lecturerdto.Lecturer{}, 0, nil
	}
	var rows []lecturerRow
	query := lecturerSelect + whereSQL + ` ORDER BY ` + f.Page.OrderBy() + `, l.id LIMIT ? OFFSET ?`
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, append(args, f.Page.Size, f.Page.Offset())...); err != nil {
		return nil, 0, err
	}
	out := make([]lecturerdto.Lecturer, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO())
	}
	return out, total, nil
}

// Get loads one lecturer; lock adds FOR UPDATE on the lecturer row.
func (s *Storage) Get(ctx context.Context, id string, lock bool) (*lecturerdto.Lecturer, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := lecturerSelect + ` WHERE l.id = UUID_TO_BIN(?)`
	if lock {
		query += ` FOR UPDATE OF l`
	}
	var row lecturerRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

// Insert creates a lecturer.
func (s *Storage) Insert(ctx context.Context, rec lecturerdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO lecturer (id, nidn, full_name, email, study_program_id, status, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, ?, UUID_TO_BIN(?), ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, storage.PtrOrNil(rec.NIDN), rec.FullName, storage.PtrOrNil(rec.Email),
		storage.PtrOrNil(rec.StudyProgramID), rec.Status, rec.ActorID, rec.ActorID)
	return mapDuplicate(err)
}

// Update changes a lecturer if the version still matches.
func (s *Storage) Update(ctx context.Context, rec lecturerdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE lecturer
		   SET nidn = ?, full_name = ?, email = ?, study_program_id = UUID_TO_BIN(?), status = ?,
		       updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		storage.PtrOrNil(rec.NIDN), rec.FullName, storage.PtrOrNil(rec.Email),
		storage.PtrOrNil(rec.StudyProgramID), rec.Status, rec.ActorID, rec.ID, rec.Version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// StudyProgramExists reports whether a study program ID exists.
func (s *Storage) StudyProgramExists(ctx context.Context, id string) (bool, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var n int
	err := s.Conn(ctx).GetContext(queryCtx, &n, `SELECT COUNT(*) FROM study_program WHERE id = UUID_TO_BIN(?)`, id)
	return n > 0, err
}

func mapDuplicate(err error) error {
	if key, ok := mysqldb.DuplicateKey(err); ok && key == "uk_lecturer_nidn" {
		return ErrNIDNTaken
	}
	return err
}

func (s *Storage) SetUserID(ctx context.Context, id, userID string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE lecturer SET user_id = UUID_TO_BIN(?), updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, userID, actorID, id)
	return err
}
