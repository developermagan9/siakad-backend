package faculty

import (
	"context"
	"database/sql"
	"errors"
	"time"

	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	"github.com/example/siakad-backend/pkg/mysqldb"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrCodeTaken       = errors.New("code already used")
	ErrVersionConflict = errors.New("version conflict")
)

type facultyRow struct {
	ID        string    `db:"id"`
	Code      string    `db:"code"`
	Name      string    `db:"name"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
	Version   int64     `db:"version"`
}

func (r facultyRow) toDTO(programs []facultydto.StudyProgram) facultydto.Faculty {
	if programs == nil {
		programs = []facultydto.StudyProgram{}
	}
	return facultydto.Faculty{
		ID: r.ID, Code: r.Code, Name: r.Name, StudyPrograms: programs,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), Version: r.Version,
	}
}

const facultySelect = `SELECT BIN_TO_UUID(id) AS id, code, name, created_at, updated_at, version FROM faculty`

// ListFaculties returns every faculty with its study programs, ordered by code.
func (s *Storage) ListFaculties(ctx context.Context) ([]facultydto.Faculty, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	var rows []facultyRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, facultySelect+` ORDER BY code`); err != nil {
		return nil, err
	}
	programs, err := s.ListStudyPrograms(ctx, "")
	if err != nil {
		return nil, err
	}
	byFaculty := map[string][]facultydto.StudyProgram{}
	for _, p := range programs {
		byFaculty[p.FacultyID] = append(byFaculty[p.FacultyID], p)
	}
	out := make([]facultydto.Faculty, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO(byFaculty[r.ID]))
	}
	return out, nil
}

// GetFaculty loads one faculty (with study programs); lock adds FOR UPDATE.
func (s *Storage) GetFaculty(ctx context.Context, id string, lock bool) (*facultydto.Faculty, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := facultySelect + ` WHERE id = UUID_TO_BIN(?)`
	if lock {
		query += ` FOR UPDATE`
	}
	var row facultyRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	programs, err := s.ListStudyPrograms(ctx, id)
	if err != nil {
		return nil, err
	}
	dto := row.toDTO(programs)
	return &dto, nil
}

// InsertFaculty creates a faculty.
func (s *Storage) InsertFaculty(ctx context.Context, id, code, name string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO faculty (id, code, name, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), ?, ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`, id, code, name, actorID, actorID)
	return mapDuplicate(err)
}

// UpdateFaculty changes code and name if the version still matches.
func (s *Storage) UpdateFaculty(ctx context.Context, id, code, name string, version int64, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE faculty SET code = ?, name = ?, updated_by = UUID_TO_BIN(?), version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`, code, name, actorID, id, version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// DeleteFaculty removes a faculty without study programs.
func (s *Storage) DeleteFaculty(ctx context.Context, id string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM faculty WHERE id = UUID_TO_BIN(?)`, id)
	return err
}

type programRow struct {
	ID            string    `db:"id"`
	FacultyID     string    `db:"faculty_id"`
	FacultyCode   string    `db:"faculty_code"`
	FacultyName   string    `db:"faculty_name"`
	Code          string    `db:"code"`
	Name          string    `db:"name"`
	Level         string    `db:"level"`
	StudentCount  int       `db:"student_count"`
	LecturerCount int       `db:"lecturer_count"`
	CreatedAt     time.Time `db:"created_at"`
	UpdatedAt     time.Time `db:"updated_at"`
	Version       int64     `db:"version"`
}

const programSelect = `
	SELECT BIN_TO_UUID(sp.id) AS id, BIN_TO_UUID(sp.faculty_id) AS faculty_id,
	       f.code AS faculty_code, f.name AS faculty_name, sp.code, sp.name, sp.level,
	       (SELECT COUNT(*) FROM student st WHERE st.study_program_id = sp.id) AS student_count,
	       (SELECT COUNT(*) FROM lecturer l WHERE l.study_program_id = sp.id) AS lecturer_count,
	       sp.created_at, sp.updated_at, sp.version
	  FROM study_program sp
	  JOIN faculty f ON f.id = sp.faculty_id`

func (r programRow) toDTO() facultydto.StudyProgram {
	return facultydto.StudyProgram{
		ID: r.ID, FacultyID: r.FacultyID, FacultyCode: r.FacultyCode, FacultyName: r.FacultyName,
		Code: r.Code, Name: r.Name, Level: facultydto.StudyProgramLevel(r.Level), StudentCount: r.StudentCount,
		LecturerCount: r.LecturerCount, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		Version: r.Version,
	}
}

// ListStudyPrograms returns study programs (optionally of one faculty) ordered by faculty and code.
func (s *Storage) ListStudyPrograms(ctx context.Context, facultyID string) ([]facultydto.StudyProgram, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := programSelect
	var args []any
	if facultyID != "" {
		query += ` WHERE sp.faculty_id = UUID_TO_BIN(?)`
		args = append(args, facultyID)
	}
	query += ` ORDER BY f.code, sp.code`
	var rows []programRow
	if err := s.Conn(ctx).SelectContext(queryCtx, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]facultydto.StudyProgram, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDTO())
	}
	return out, nil
}

// GetStudyProgram loads one study program; lock adds FOR UPDATE on the study program row.
func (s *Storage) GetStudyProgram(ctx context.Context, id string, lock bool) (*facultydto.StudyProgram, error) {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	query := programSelect + ` WHERE sp.id = UUID_TO_BIN(?)`
	if lock {
		query += ` FOR UPDATE OF sp`
	}
	var row programRow
	if err := s.Conn(ctx).GetContext(queryCtx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dto := row.toDTO()
	return &dto, nil
}

// InsertStudyProgram creates a study program.
func (s *Storage) InsertStudyProgram(ctx context.Context, id, facultyID, code, name, level string, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `
		INSERT INTO study_program (id, faculty_id, code, name, level, created_by, updated_by)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?, ?, UUID_TO_BIN(?), UUID_TO_BIN(?))`,
		id, facultyID, code, name, level, actorID, actorID)
	return mapDuplicate(err)
}

// UpdateStudyProgram changes a study program if the version still matches.
func (s *Storage) UpdateStudyProgram(ctx context.Context, id, facultyID, code, name, level string, version int64, actorID *string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	res, err := s.Conn(ctx).ExecContext(queryCtx, `
		UPDATE study_program
		   SET faculty_id = UUID_TO_BIN(?), code = ?, name = ?, level = ?, updated_by = UUID_TO_BIN(?),
		       version = version + 1
		 WHERE id = UUID_TO_BIN(?) AND version = ?`, facultyID, code, name, level, actorID, id, version)
	if err != nil {
		return mapDuplicate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrVersionConflict
	}
	return nil
}

// DeleteStudyProgram removes an unused study program.
func (s *Storage) DeleteStudyProgram(ctx context.Context, id string) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	_, err := s.Conn(ctx).ExecContext(queryCtx, `DELETE FROM study_program WHERE id = UUID_TO_BIN(?)`, id)
	return err
}

func mapDuplicate(err error) error {
	if err == nil {
		return nil
	}
	if key, ok := mysqldb.DuplicateKey(err); ok && (key == "uk_faculty_code" || key == "uk_study_program_code") {
		return ErrCodeTaken
	}
	return err
}
