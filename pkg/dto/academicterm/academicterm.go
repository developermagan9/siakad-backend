// Package academicterm holds the request/response shapes of the periode akademik module
// (/academic-terms).
//
// Tag `validate` memeriksa bentuk tiap field (dijalankan httpx.Bind); aturan antar-field (tanggal
// selesai setelah tanggal mulai, periode KRS di dalam periode) dan aturan yang butuh database
// (periode unik, hanya satu yang aktif) ada di service.
package academicterm

import (
	"fmt"
	"time"

	"github.com/example/siakad-backend/pkg/pagination"
)

// DateLayout is the wire and form format of every date in this module (kolom DATE di MySQL).
const DateLayout = "2006-01-02"

// Semester of an academic year; sama dengan CHECK ck_academic_term_semester di migrasi V12.
type Semester string

const (
	SemesterGanjil Semester = "GANJIL"
	SemesterGenap  Semester = "GENAP"
	SemesterPendek Semester = "PENDEK"
)

func (Semester) Enum() []any { return []any{SemesterGanjil, SemesterGenap, SemesterPendek} }

// KrsStatus is derived from the KRS window and today's date in the campus timezone.
type KrsStatus string

const (
	KrsNotScheduled KrsStatus = "NOT_SCHEDULED" // periode KRS belum diatur
	KrsUpcoming     KrsStatus = "UPCOMING"      // belum dibuka
	KrsOpen         KrsStatus = "OPEN"          // sedang dibuka (tanggal mulai s.d. selesai, inklusif)
	KrsClosed       KrsStatus = "CLOSED"        // sudah ditutup
)

func (KrsStatus) Enum() []any { return []any{KrsNotScheduled, KrsUpcoming, KrsOpen, KrsClosed} }

// ---- Requests --------------------------------------------------------------------------------

// CreateAcademicTermRequest adds a term. Tanggal KRS opsional, tetapi harus diisi berpasangan.
type CreateAcademicTermRequest struct {
	StartYear    int      `json:"startYear" validate:"gte=2000,lte=2100"`
	Semester     Semester `json:"semester" validate:"required,oneof=GANJIL GENAP PENDEK"`
	StartDate    string   `json:"startDate" validate:"required,datetime=2006-01-02"`
	EndDate      string   `json:"endDate" validate:"required,datetime=2006-01-02"`
	KrsStartDate *string  `json:"krsStartDate" validate:"omitempty,datetime=2006-01-02"`
	KrsEndDate   *string  `json:"krsEndDate" validate:"omitempty,datetime=2006-01-02"`
}

// UpdateAcademicTermRequest replaces every editable field; Version must equal the version the
// client read (optimistic locking: 409 VERSION_CONFLICT). Status aktif diubah lewat
// POST /academic-terms/{id}/activate, bukan di sini.
type UpdateAcademicTermRequest struct {
	StartYear    int      `json:"startYear" validate:"gte=2000,lte=2100"`
	Semester     Semester `json:"semester" validate:"required,oneof=GANJIL GENAP PENDEK"`
	StartDate    string   `json:"startDate" validate:"required,datetime=2006-01-02"`
	EndDate      string   `json:"endDate" validate:"required,datetime=2006-01-02"`
	KrsStartDate *string  `json:"krsStartDate" validate:"omitempty,datetime=2006-01-02"`
	KrsEndDate   *string  `json:"krsEndDate" validate:"omitempty,datetime=2006-01-02"`
	Version      *int64   `json:"version" validate:"required"`
}

// ---- Responses -------------------------------------------------------------------------------

// AcademicTerm is an entry of GET /academic-terms and the body of the single-term endpoints.
type AcademicTerm struct {
	ID string `json:"id"`
	// Code follows the PDDikti format <tahun awal><1|2|3>, e.g. 20261 = Ganjil 2026/2027.
	Code         string    `json:"code"`
	StartYear    int       `json:"startYear"`
	AcademicYear string    `json:"academicYear"` // "2026/2027"
	Semester     Semester  `json:"semester"`
	Name         string    `json:"name"` // "Ganjil 2026/2027"
	StartDate    string    `json:"startDate"`
	EndDate      string    `json:"endDate"`
	KrsStartDate *string   `json:"krsStartDate"`
	KrsEndDate   *string   `json:"krsEndDate"`
	IsActive     bool      `json:"isActive"`
	KrsStatus    KrsStatus `json:"krsStatus"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Version      int64     `json:"version"`
}

// Record is an academic_term row to insert or update (dipakai service → storage).
type Record struct {
	ID           string
	StartYear    int
	Semester     Semester
	StartDate    string
	EndDate      string
	KrsStartDate *string
	KrsEndDate   *string
	ActorID      *string
	Version      int64
}

type ListQuery struct {
	pagination.Query
	StartYear int      `query:"startYear" minimum:"2000" maximum:"2100"`
	Semester  Semester `query:"semester"`
}

// ---- Label -----------------------------------------------------------------------------------

// AcademicYearLabel formats the start year as an academic year, e.g. 2026 → "2026/2027".
func AcademicYearLabel(startYear int) string {
	return fmt.Sprintf("%d/%d", startYear, startYear+1)
}

// SemesterLabel is the Indonesian display name of a semester.
func SemesterLabel(s Semester) string {
	switch s {
	case SemesterGanjil:
		return "Ganjil"
	case SemesterGenap:
		return "Genap"
	case SemesterPendek:
		return "Pendek"
	default:
		return string(s)
	}
}

// TermName is the display name of a term, e.g. "Ganjil 2026/2027".
func TermName(s Semester, startYear int) string {
	return SemesterLabel(s) + " " + AcademicYearLabel(startYear)
}
