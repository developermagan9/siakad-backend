package lecturer

import "time"

// Lecturer statuses (lecturer.status).
const (
	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE"
)

// ---- Requests --------------------------------------------------------------------------------

type CreateLecturerRequest struct {
	NIDN           *string `json:"nidn" validate:"omitempty,digits,max=20"`
	FullName       string  `json:"fullName" validate:"required,max=150"`
	Email          *string `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID *string `json:"studyProgramId" validate:"omitempty,uuid"`
}

type UpdateLecturerRequest struct {
	NIDN           *string `json:"nidn" validate:"omitempty,digits,max=20"`
	FullName       string  `json:"fullName" validate:"required,max=150"`
	Email          *string `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID *string `json:"studyProgramId" validate:"omitempty,uuid"`
	Status         string  `json:"status" validate:"required,oneof=ACTIVE INACTIVE"`
	Version        *int64  `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

// StudyProgramRef is a short reference to a study program.
type StudyProgramRef struct {
	ID    string `json:"id"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

// Lecturer is an entry of GET /lecturers and the body of GET /lecturers/{id}.
type Lecturer struct {
	ID           string           `json:"id"`
	NIDN         *string          `json:"nidn"`
	FullName     string           `json:"fullName"`
	Email        *string          `json:"email"`
	StudyProgram *StudyProgramRef `json:"studyProgram"`
	Status       string           `json:"status"`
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
	Status         string
	ActorID        *string
	Version        int64
}
