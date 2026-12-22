package academicterm

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
)

// Error storage dibuat generik (tanpa HTTP/pesan UI); service yang menerjemahkannya ke apperror.
var (
	ErrNotFound        = errors.New("academic term not found")
	ErrPeriodTaken     = errors.New("academic term period already exists")
	ErrActiveTaken     = errors.New("another academic term is already active")
	ErrVersionConflict = errors.New("academic term version conflict")
)

// SortColumns maps API sort fields to SQL columns for GET /academic-terms (whitelist).
var SortColumns = map[string]string{
	"code":      "t.code",
	"startDate": "t.start_date",
}

// ListFilter narrows GET /academic-terms.
type ListFilter struct {
	Page      pagination.Params
	StartYear int
	Semester  string
}

type termRow struct {
	ID           string       `db:"id"`
	Code         string       `db:"code"`
	StartYear    int          `db:"start_year"`
	Semester     string       `db:"semester"`
	StartDate    time.Time    `db:"start_date"`
	EndDate      time.Time    `db:"end_date"`
	KrsStartDate sql.NullTime `db:"krs_start_date"`
	KrsEndDate   sql.NullTime `db:"krs_end_date"`
	IsActive     bool         `db:"is_active"`
	CreatedAt    time.Time    `db:"created_at"`
	UpdatedAt    time.Time    `db:"updated_at"`
	Version      int64        `db:"version"`
}

// toDTO converts a row. KrsStatus dibiarkan kosong: bergantung pada tanggal hari ini, jadi diisi
// service.
func (r termRow) toDTO() termdto.AcademicTerm {
	sem := termdto.Semester(r.Semester)
	return termdto.AcademicTerm{
		ID: r.ID, Code: r.Code, StartYear: r.StartYear, AcademicYear: termdto.AcademicYearLabel(r.StartYear),
		Semester: sem, Name: termdto.TermName(sem, r.StartYear),
		StartDate: r.StartDate.Format(termdto.DateLayout), EndDate: r.EndDate.Format(termdto.DateLayout),
		KrsStartDate: nullDate(r.KrsStartDate), KrsEndDate: nullDate(r.KrsEndDate),
		IsActive: r.IsActive, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), Version: r.Version,
	}
}

const termSelect = `
	SELECT BIN_TO_UUID(t.id) AS id, t.code, t.start_year, t.semester, t.start_date, t.end_date,
	       t.krs_start_date, t.krs_end_date, t.is_active, t.created_at, t.updated_at, t.version
	  FROM academic_term t`

// List returns one page of academic terms and the total for the filter.
func (s *Storage) List(ctx context.Context, f ListFilter) ([]termdto.AcademicTerm, int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var where []string
	var args []any
	if q := f.Page.Q; q != "" {
		// Cari lewat kode (20261) atau tahun akademik ("2026/2027", "2026").
		like := "%" + pagination.EscapeLike(q) + "%"
		where = append(where, `(t.code LIKE ? OR CONCAT(t.start_year, '/', t.start_year + 1) LIKE ?)`)
		args = append(args, like, like)
	}
	if f.StartYear > 0 {
		where = append(where, `t.start_year = ?`)
		args = append(args, f.StartYear)
	}
	if f.Semester != "" {
		where = append(where, `t.semester = ?`)
		args = append(args, f.Semester)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := s.Conn(ctx).GetContext(queryCtx, &total, `SELECT COUNT(*) FROM academic_term t`+whereSQL, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []termdto.AcademicTerm{}, 0, nil
	}
	var rows []termRow
	query := termSelect + whereSQL + ` ORDER BY ` + f.Page.OrderBy() + `, t.id LIMIT ? OFFSET ?`
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, append(args, f.Page.Size, f.Page.Offset())...); err != nil {
		return nil, 0, err
	}
	out := make([]termdto.AcademicTerm, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO())
	}
	return out, total, nil
}

// Get loads one term; lock adds FOR UPDATE (pakai di dalam WithTx sebelum mengubah/menghapus).
func (s *Storage) Get(ctx context.Context, id string, lock bool) (*termdto.AcademicTerm, error) {
	return s.getOne(ctx, termSelect+` WHERE t.id = UUID_TO_BIN(?)`, lock, id)
}

// GetActive loads the active term (ErrNotFound when none). Dengan lock, baris periode aktif dikunci
// sehingga dua permintaan "aktifkan" yang bersamaan dijalankan berurutan.
func (s *Storage) GetActive(ctx context.Context, lock bool) (*termdto.AcademicTerm, error) {
	return s.getOne(ctx, termSelect+` WHERE t.is_active = 1`, lock)
}

func (s *Storage) getOne(ctx context.Context, query string, lock bool, args ...any) (*termdto.AcademicTerm, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	if lock {
		query += ` FOR UPDATE`
	}
	var row termRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

// Insert creates an (inactive) academic term. Kolom code dihitung MySQL dari start_year + semester.
func (s *Storage) Insert(ctx context.Context, rec termdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO academic_term (id, start_year, semester, start_date, end_date, krs_start_date, krs_end_date,
		                           created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, ?, ?, ?, ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, rec.StartYear, rec.Semester, rec.StartDate, rec.EndDate,
		storage.PtrOrNil(rec.KrsStartDate), storage.PtrOrNil(rec.KrsEndDate), rec.ActorID, rec.ActorID)
	return mapDuplicate(err)
}

// Update changes a term only if the version still matches (optimistic locking), then bumps it.
func (s *Storage) Update(ctx context.Context, rec termdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE academic_term
		   SET start_year = ?, semester = ?, start_date = ?, end_date = ?, krs_start_date = ?, krs_end_date = ?,
		       updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		rec.StartYear, rec.Semester, rec.StartDate, rec.EndDate,
		storage.PtrOrNil(rec.KrsStartDate), storage.PtrOrNil(rec.KrsEndDate), rec.ActorID, rec.ID, rec.Version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// SetActive marks a term active or inactive and bumps its version. Untuk mengganti periode aktif,
// nonaktifkan yang lama DULU, baru aktifkan yang baru (uk_academic_term_active hanya mengizinkan
// satu baris aktif).
func (s *Storage) SetActive(ctx context.Context, id string, active bool, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE academic_term
		   SET is_active = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?)`, active, actorID, id)
	return mapDuplicate(err)
}

// Delete removes a term.
func (s *Storage) Delete(ctx context.Context, id string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM academic_term WHERE id = UUID_TO_BIN(?)`, id)
	return err
}

// mapDuplicate turns MySQL error 1062 on the unique keys of migrasi V12 into storage errors.
func mapDuplicate(err error) error {
	key, ok := mysqldb.DuplicateKey(err)
	if !ok {
		return err
	}
	switch key {
	case "uk_academic_term_period", "uk_academic_term_code":
		return ErrPeriodTaken
	case "uk_academic_term_active":
		return ErrActiveTaken
	default:
		return err
	}
}

func nullDate(t sql.NullTime) *string {
	if !t.Valid {
		return nil
	}
	d := t.Time.Format(termdto.DateLayout)
	return &d
}
