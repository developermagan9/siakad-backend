package faculty

import "time"

type StudyProgramLevel string

func (StudyProgramLevel) Enum() []any { return []any{"D3", "D4", "S1", "S2", "S3", "PROFESI"} }

// ---- Requests --------------------------------------------------------------------------------

type CreateFacultyRequest struct {
	Code string `json:"code" validate:"required,unitcode"`
	Name string `json:"name" validate:"required,max=150"`
}

type UpdateFacultyRequest struct {
	Code    string `json:"code" validate:"required,unitcode"`
	Name    string `json:"name" validate:"required,max=150"`
	Version *int64 `json:"version" validate:"required"`
}

type CreateStudyProgramRequest struct {
	FacultyID string            `json:"facultyId" validate:"required,uuid"`
	Code      string            `json:"code" validate:"required,unitcode"`
	Name      string            `json:"name" validate:"required,max=150"`
	Level     StudyProgramLevel `json:"level" validate:"required,oneof=D3 D4 S1 S2 S3 PROFESI"`
}

type UpdateStudyProgramRequest struct {
	FacultyID string            `json:"facultyId" validate:"required,uuid"`
	Code      string            `json:"code" validate:"required,unitcode"`
	Name      string            `json:"name" validate:"required,max=150"`
	Level     StudyProgramLevel `json:"level" validate:"required,oneof=D3 D4 S1 S2 S3 PROFESI"`
	Version   *int64            `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

// Faculty is an entry of GET /faculties (with its study programs).
type Faculty struct {
	ID            string         `json:"id"`
	Code          string         `json:"code"`
	Name          string         `json:"name"`
	StudyPrograms []StudyProgram `json:"studyPrograms"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	Version       int64          `json:"version"`
}

// StudyProgram is an entry of GET /study-programs.
type StudyProgram struct {
	ID            string            `json:"id"`
	FacultyID     string            `json:"facultyId"`
	FacultyCode   string            `json:"facultyCode"`
	FacultyName   string            `json:"facultyName"`
	Code          string            `json:"code"`
	Name          string            `json:"name"`
	Level         StudyProgramLevel `json:"level"`
	StudentCount  int               `json:"studentCount"`
	LecturerCount int               `json:"lecturerCount"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Version       int64             `json:"version"`
}

type StudyProgramRef struct {
	ID    string            `json:"id"`
	Code  string            `json:"code"`
	Name  string            `json:"name"`
	Level StudyProgramLevel `json:"level"`
}

type ListStudyProgramsQuery struct {
	FacultyID string `query:"facultyId" format:"uuid"`
}
