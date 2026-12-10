package student

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/storage"
	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	studentdto "github.com/example/siakad-backend/pkg/dto/student"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/pagination"
)

var (
	ErrNotFound        = errors.New("student not found")
	ErrNIMTaken        = errors.New("nim already used")
	ErrVersionConflict = errors.New("student version conflict")
)

// SortColumns maps API sort fields to SQL columns for GET /students.
var SortColumns = map[string]string{
	"nim":       "st.nim",
	"fullName":  "st.full_name",
	"entryYear": "st.entry_year",
	"status":    "st.status",
}

// ListFilter narrows GET /students.
type ListFilter struct {
	Page           pagination.Params
	StudyProgramID string
	EntryYear      int
	Status         string
	AdvisorID      string
}

type summaryRow struct {
	ID          string         `db:"id"`
	NIM         string         `db:"nim"`
	FullName    string         `db:"full_name"`
	SPID        string         `db:"sp_id"`
	SPCode      string         `db:"sp_code"`
	SPName      string         `db:"sp_name"`
	SPLevel     string         `db:"sp_level"`
	EntryYear   int            `db:"entry_year"`
	Status      string         `db:"status"`
	AdvisorName sql.NullString `db:"advisor_name"`
}

// List returns one page of students and the total for the filter.
func (s *Storage) List(ctx context.Context, f ListFilter) ([]studentdto.Summary, int64, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var where []string
	var args []any
	if q := f.Page.Q; q != "" {
		like := "%" + pagination.EscapeLike(q) + "%"
		where = append(where, `(st.nim LIKE ? OR st.full_name LIKE ?)`)
		args = append(args, like, like)
	}
	if f.StudyProgramID != "" {
		where = append(where, `st.study_program_id = UUID_TO_BIN(?)`)
		args = append(args, f.StudyProgramID)
	}
	if f.EntryYear > 0 {
		where = append(where, `st.entry_year = ?`)
		args = append(args, f.EntryYear)
	}
	if f.Status != "" {
		where = append(where, `st.status = ?`)
		args = append(args, f.Status)
	}
	if f.AdvisorID != "" {
		where = append(where, `st.advisor_id = UUID_TO_BIN(?)`)
		args = append(args, f.AdvisorID)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	if err := s.Conn(ctx).GetContext(queryCtx, &total, `SELECT COUNT(*) FROM student st`+whereSQL, args...); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []studentdto.Summary{}, 0, nil
	}
	query := `
		SELECT BIN_TO_UUID(st.id) AS id, st.nim, st.full_name,
		       BIN_TO_UUID(sp.id) AS sp_id, sp.code AS sp_code, sp.name AS sp_name, sp.level AS sp_level,
		       st.entry_year, st.status, l.full_name AS advisor_name
		  FROM student st
		  JOIN study_program sp ON sp.id = st.study_program_id
		  LEFT JOIN lecturer l ON l.id = st.advisor_id` + whereSQL +
		` ORDER BY ` + f.Page.OrderBy() + `, st.id LIMIT ? OFFSET ?`
	var rows []summaryRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, append(args, f.Page.Size, f.Page.Offset())...); err != nil {
		return nil, 0, err
	}
	out := make([]studentdto.Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, studentdto.Summary{
			ID: r.ID, NIM: r.NIM, FullName: r.FullName,
			StudyProgram: studentdto.StudyProgramRef{ID: r.SPID, Code: r.SPCode, Name: r.SPName, Level: facultydto.StudyProgramLevel(r.SPLevel)},
			EntryYear:    r.EntryYear, Status: studentdto.StudentStatus(r.Status), AdvisorName: storage.NullStringPtr(r.AdvisorName),
		})
	}
	return out, total, nil
}

type detailRow struct {
	ID            string         `db:"id"`
	UserID        string         `db:"user_id"`
	NIM           string         `db:"nim"`
	FullName      string         `db:"full_name"`
	Email         sql.NullString `db:"email"`
	SPID          string         `db:"sp_id"`
	SPCode        string         `db:"sp_code"`
	SPName        string         `db:"sp_name"`
	SPLevel       string         `db:"sp_level"`
	FacultyID     string         `db:"faculty_id"`
	FacultyCode   string         `db:"faculty_code"`
	FacultyName   string         `db:"faculty_name"`
	EntryYear     int            `db:"entry_year"`
	Status        string         `db:"status"`
	Gender        sql.NullString `db:"gender"`
	BirthPlace    sql.NullString `db:"birth_place"`
	BirthDate     sql.NullTime   `db:"birth_date"`
	Phone         sql.NullString `db:"phone"`
	Address       sql.NullString `db:"address"`
	AdvisorID     sql.NullString `db:"advisor_id"`
	AdvisorName   sql.NullString `db:"advisor_name"`
	AdvisorNIDN   sql.NullString `db:"advisor_nidn"`
	AdvisorEmail  sql.NullString `db:"advisor_email"`
	AccountStatus string         `db:"account_status"`
	MustChange    bool           `db:"must_change_password"`
	LockedUntil   sql.NullTime   `db:"locked_until"`
	LastLoginAt   sql.NullTime   `db:"last_login_at"`
	CreatedAt     time.Time      `db:"created_at"`
	UpdatedAt     time.Time      `db:"updated_at"`
	Version       int64          `db:"version"`
}

const detailSelect = `
	SELECT BIN_TO_UUID(st.id) AS id, BIN_TO_UUID(st.user_id) AS user_id, st.nim, st.full_name, u.email,
	       BIN_TO_UUID(sp.id) AS sp_id, sp.code AS sp_code, sp.name AS sp_name, sp.level AS sp_level,
	       BIN_TO_UUID(f.id) AS faculty_id, f.code AS faculty_code, f.name AS faculty_name,
	       st.entry_year, st.status, st.gender, st.birth_place, st.birth_date, st.phone, st.address,
	       BIN_TO_UUID(l.id) AS advisor_id, l.full_name AS advisor_name, l.nidn AS advisor_nidn,
	       l.email AS advisor_email,
	       u.status AS account_status, u.must_change_password, u.locked_until, u.last_login_at,
	       st.created_at, st.updated_at, st.version
	  FROM student st
	  JOIN app_user u ON u.id = st.user_id
	  JOIN study_program sp ON sp.id = st.study_program_id
	  JOIN faculty f ON f.id = sp.faculty_id
	  LEFT JOIN lecturer l ON l.id = st.advisor_id`

// Get loads one student by ID with study program, faculty, advisor and account state.
func (s *Storage) Get(ctx context.Context, id string, now time.Time) (*studentdto.Detail, error) {
	return s.getDetail(ctx, ` WHERE st.id = UUID_TO_BIN(?)`, id, now)
}

// GetByUserID loads the student linked to an account.
func (s *Storage) GetByUserID(ctx context.Context, userID string, now time.Time) (*studentdto.Detail, error) {
	return s.getDetail(ctx, ` WHERE st.user_id = UUID_TO_BIN(?)`, userID, now)
}

func (s *Storage) getDetail(ctx context.Context, where string, arg string, now time.Time) (*studentdto.Detail, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var r detailRow
	if err := s.Conn(ctx).GetContext(queryCtx, &r, detailSelect+where, arg); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var birthDate *string
	if r.BirthDate.Valid {
		d := r.BirthDate.Time.Format("2006-01-02")
		birthDate = &d
	}
	var advisor *studentdto.AdvisorRef
	if r.AdvisorID.Valid {
		advisor = &studentdto.AdvisorRef{
			ID: r.AdvisorID.String, FullName: r.AdvisorName.String,
			NIDN: storage.NullStringPtr(r.AdvisorNIDN), Email: storage.NullStringPtr(r.AdvisorEmail),
		}
	}
	return &studentdto.Detail{
		ID: r.ID, UserID: r.UserID, NIM: r.NIM, FullName: r.FullName, Email: storage.NullStringPtr(r.Email),
		StudyProgram: studentdto.StudyProgramRef{ID: r.SPID, Code: r.SPCode, Name: r.SPName, Level: facultydto.StudyProgramLevel(r.SPLevel)},
		Faculty:      studentdto.FacultyRef{ID: r.FacultyID, Code: r.FacultyCode, Name: r.FacultyName},
		EntryYear:    r.EntryYear, Status: studentdto.StudentStatus(r.Status), Gender: genderPtr(r.Gender),
		BirthPlace: storage.NullStringPtr(r.BirthPlace), BirthDate: birthDate,
		Phone: storage.NullStringPtr(r.Phone), Address: storage.NullStringPtr(r.Address),
		Advisor: advisor,
		Account: &studentdto.Account{
			Status:             userdto.UserStatus(r.AccountStatus),
			Locked:             r.LockedUntil.Valid && now.Before(r.LockedUntil.Time),
			MustChangePassword: r.MustChange,
			LastLoginAt:        storage.NullTimePtr(r.LastLoginAt),
		},
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), Version: r.Version,
	}, nil
}

type coreRow struct {
	ID      string `db:"id"`
	UserID  string `db:"user_id"`
	NIM     string `db:"nim"`
	Version int64  `db:"version"`
}

// GetForUpdate loads and locks the core of a student row.
func (s *Storage) GetForUpdate(ctx context.Context, id string) (*studentdto.Row, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var r coreRow
	err := s.Conn(ctx).GetContext(queryCtx, &r, `
		SELECT BIN_TO_UUID(id) AS id, BIN_TO_UUID(user_id) AS user_id, nim, version
		  FROM student WHERE id = UUID_TO_BIN(?) FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &studentdto.Row{ID: r.ID, UserID: r.UserID, NIM: r.NIM, Version: r.Version}, nil
}

// Insert creates a student row.
func (s *Storage) Insert(ctx context.Context, rec studentdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO student (id, user_id, nim, full_name, study_program_id, entry_year, status, gender,
		                     birth_place, birth_date, phone, address, advisor_id, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?, UUID_TO_BIN(?), ?, ?, ?, ?, ?, ?, ?, UUID_TO_BIN(?),
		        UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		rec.ID, rec.UserID, rec.NIM, rec.FullName, rec.StudyProgramID, rec.EntryYear, rec.Status,
		storage.PtrOrNil(rec.Gender), storage.PtrOrNil(rec.BirthPlace), storage.PtrOrNil(rec.BirthDate),
		storage.PtrOrNil(rec.Phone), storage.PtrOrNil(rec.Address), storage.PtrOrNil(rec.AdvisorID),
		rec.ActorID, rec.ActorID)
	if key, ok := mysqldb.DuplicateKey(err); ok && key == "uk_student_nim" {
		return ErrNIMTaken
	}
	return err
}

// Update changes a student row if the version still matches.
func (s *Storage) Update(ctx context.Context, rec studentdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE student
		   SET full_name = ?, study_program_id = UUID_TO_BIN(?), entry_year = ?, status = ?, gender = ?,
		       birth_place = ?, birth_date = ?, phone = ?, address = ?, advisor_id = UUID_TO_BIN(?),
		       updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`,
		rec.FullName, rec.StudyProgramID, rec.EntryYear, rec.Status, storage.PtrOrNil(rec.Gender),
		storage.PtrOrNil(rec.BirthPlace), storage.PtrOrNil(rec.BirthDate), storage.PtrOrNil(rec.Phone),
		storage.PtrOrNil(rec.Address), storage.PtrOrNil(rec.AdvisorID), rec.ActorID, rec.ID, rec.Version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// StudyProgramExists reports whether a study program ID exists.
func (s *Storage) StudyProgramExists(ctx context.Context, id string) (bool, error) {
	return s.exists(ctx, `SELECT COUNT(*) FROM study_program WHERE id = UUID_TO_BIN(?)`, id)
}

// LecturerExists reports whether a lecturer ID exists.
func (s *Storage) LecturerExists(ctx context.Context, id string) (bool, error) {
	return s.exists(ctx, `SELECT COUNT(*) FROM lecturer WHERE id = UUID_TO_BIN(?)`, id)
}

// NIMExists reports whether a NIM is already used.
func (s *Storage) NIMExists(ctx context.Context, nim string) (bool, error) {
	return s.exists(ctx, `SELECT COUNT(*) FROM student WHERE nim = ?`, nim)
}

func (s *Storage) exists(ctx context.Context, query string, arg string) (bool, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var n int
	err := s.Conn(ctx).GetContext(queryCtx, &n, query, arg)
	return n > 0, err
}

func genderPtr(v sql.NullString) *studentdto.Gender {
	if !v.Valid {
		return nil
	}
	g := studentdto.Gender(v.String)
	return &g
}
