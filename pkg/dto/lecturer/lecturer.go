package lecturer

import (
	"time"

	studentdto "github.com/example/siakad-backend/pkg/dto/student"

	facultydto "github.com/example/siakad-backend/pkg/dto/faculty"
	"github.com/example/siakad-backend/pkg/pagination"
)

// Lecturer statuses (lecturer.status).
type LecturerStatus string

const (
	StatusActive   LecturerStatus = "ACTIVE"
	StatusInactive LecturerStatus = "INACTIVE"
)

func (LecturerStatus) Enum() []any { return []any{StatusActive, StatusInactive} }

// ---- Requests --------------------------------------------------------------------------------

type CreateLecturerRequest struct {
	NIDN           *string `json:"nidn" validate:"omitempty,digits,max=20"`
	FullName       string  `json:"fullName" validate:"required,max=150"`
	Email          *string `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID *string `json:"studyProgramId" validate:"omitempty,uuid"`
}

type UpdateLecturerRequest struct {
	NIDN           *string        `json:"nidn" validate:"omitempty,digits,max=20"`
	FullName       string         `json:"fullName" validate:"required,max=150"`
	Email          *string        `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID *string        `json:"studyProgramId" validate:"omitempty,uuid"`
	Status         LecturerStatus `json:"status" validate:"required,oneof=ACTIVE INACTIVE"`
	Version        *int64         `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

type StudyProgramRef = facultydto.StudyProgramRef

// Lecturer is an entry of GET /lecturers and the body of GET /lecturers/{id}.
type Lecturer struct {
	ID           string           `json:"id"`
	NIDN         *string          `json:"nidn"`
	FullName     string           `json:"fullName"`
	Email        *string          `json:"email"`
	UserID       *string          `json:"userId"`
	StudyProgram *StudyProgramRef `json:"studyProgram"`
	Status       LecturerStatus   `json:"status"`
	AdviseeCount int              `json:"adviseeCount"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	Version      int64            `json:"version"`
}

// Record is a lecturer row to insert or update.
type Record struct {
	ID             string
	NIDN           *string
	FullName       string
	Email          *string
	StudyProgramID *string
	Status         LecturerStatus
	ActorID        *string
	Version        int64
}

type ListQuery struct {
	pagination.Query
	StudyProgramID string         `query:"studyProgramId" format:"uuid"`
	Status         LecturerStatus `query:"status"`
}

type CreateAccountRequest struct {
	Username string `json:"username" validate:"required,username"`
}

type AccountResponse struct {
	Lecturer   Lecturer              `json:"lecturer"`
	Activation studentdto.Activation `json:"activation"`
}

func (AccountResponse) SchemaName() string { return "LecturerAccountResponse" }
