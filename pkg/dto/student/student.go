package student

import "time"

// Student statuses (student.status).
const (
	StatusActive     = "ACTIVE"
	StatusLeave      = "LEAVE"
	StatusGraduated  = "GRADUATED"
	StatusDroppedOut = "DROPPED_OUT"
	StatusInactive   = "INACTIVE"
)

// Activation methods for a new student account.
const (
	ActivationEmail             = "EMAIL"
	ActivationTemporaryPassword = "TEMPORARY_PASSWORD"
)

// ---- Requests --------------------------------------------------------------------------------

// CreateStudentRequest models POST /students. The NIM becomes the login username.
type CreateStudentRequest struct {
	NIM            string  `json:"nim" validate:"required,nim"`
	FullName       string  `json:"fullName" validate:"required,max=150"`
	Email          *string `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID string  `json:"studyProgramId" validate:"required,uuid"`
	EntryYear      int     `json:"entryYear" validate:"required,gte=1950,lte=2100"`
	Gender         *string `json:"gender" validate:"omitempty,oneof=L P"`
	BirthPlace     *string `json:"birthPlace" validate:"omitempty,max=100"`
	BirthDate      *string `json:"birthDate" validate:"omitempty,datetime=2006-01-02"`
	Phone          *string `json:"phone" validate:"omitempty,max=30"`
	Address        *string `json:"address" validate:"omitempty,max=500"`
	AdvisorID      *string `json:"advisorId" validate:"omitempty,uuid"`
}

// UpdateStudentRequest models PATCH /students/{id}. The NIM cannot change (it is the username).
type UpdateStudentRequest struct {
	FullName       string  `json:"fullName" validate:"required,max=150"`
	Email          *string `json:"email" validate:"omitempty,email,max=254"`
	StudyProgramID string  `json:"studyProgramId" validate:"required,uuid"`
	EntryYear      int     `json:"entryYear" validate:"required,gte=1950,lte=2100"`
	Status         string  `json:"status" validate:"required,oneof=ACTIVE LEAVE GRADUATED DROPPED_OUT INACTIVE"`
	Gender         *string `json:"gender" validate:"omitempty,oneof=L P"`
	BirthPlace     *string `json:"birthPlace" validate:"omitempty,max=100"`
	BirthDate      *string `json:"birthDate" validate:"omitempty,datetime=2006-01-02"`
	Phone          *string `json:"phone" validate:"omitempty,max=30"`
	Address        *string `json:"address" validate:"omitempty,max=500"`
	AdvisorID      *string `json:"advisorId" validate:"omitempty,uuid"`
	Version        *int64  `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

type StudyProgramRef struct {
	ID    string `json:"id"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	Level string `json:"level"`
}

type FacultyRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type AdvisorRef struct {
	ID       string  `json:"id"`
	FullName string  `json:"fullName"`
	NIDN     *string `json:"nidn"`
	Email    *string `json:"email"`
}

// Account is the login state of the student's account (shown to administrators).
type Account struct {
	Status             string     `json:"status"`
	Locked             bool       `json:"locked"`
	MustChangePassword bool       `json:"mustChangePassword"`
	LastLoginAt        *time.Time `json:"lastLoginAt"`
}

// Summary is one row of GET /students.
type Summary struct {
	ID           string          `json:"id"`
	NIM          string          `json:"nim"`
	FullName     string          `json:"fullName"`
	StudyProgram StudyProgramRef `json:"studyProgram"`
	EntryYear    int             `json:"entryYear"`
	Status       string          `json:"status"`
	AdvisorName  *string         `json:"advisorName"`
}

// Detail is GET /students/{id} and GET /me/student (Account omitted for the student themself).
type Detail struct {
	ID           string          `json:"id"`
	UserID       string          `json:"userId"`
	NIM          string          `json:"nim"`
	FullName     string          `json:"fullName"`
	Email        *string         `json:"email"`
	StudyProgram StudyProgramRef `json:"studyProgram"`
	Faculty      FacultyRef      `json:"faculty"`
	EntryYear    int             `json:"entryYear"`
	Status       string          `json:"status"`
	Gender       *string         `json:"gender"`
	BirthPlace   *string         `json:"birthPlace"`
	BirthDate    *string         `json:"birthDate"`
	Phone        *string         `json:"phone"`
	Address      *string         `json:"address"`
	Advisor      *AdvisorRef     `json:"advisor"`
	Account      *Account        `json:"account,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
	Version      int64           `json:"version"`
}

// Activation tells the administrator how the student will sign in for the first time: a link sent
// by email, or a temporary password to hand over (shown only once).
type Activation struct {
	Method            string  `json:"method"`
	Email             *string `json:"email"`
	TemporaryPassword *string `json:"temporaryPassword"`
}

// CreateResponse is POST /students.
type CreateResponse struct {
	Student    Detail     `json:"student"`
	Activation Activation `json:"activation"`
}

// ---- Storage records -------------------------------------------------------------------------

// Record is a student row to insert or update.
type Record struct {
	ID             string
	UserID         string
	NIM            string
	FullName       string
	StudyProgramID string
	EntryYear      int
	Status         string
	Gender         *string
	BirthPlace     *string
	BirthDate      *string
	Phone          *string
	Address        *string
	AdvisorID      *string
	ActorID        *string
	Version        int64
}

// Row is the locked core of a student row used for updates.
type Row struct {
	ID      string
	UserID  string
	NIM     string
	Version int64
}
