package academicterm

import (
	"github.com/example/siakad-backend/pkg/apperror"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
	"github.com/example/siakad-backend/pkg/problem"
)

// Aturan murni (tanpa database) sehingga mudah diuji unit. Semua tanggal berformat YYYY-MM-DD
// (sudah divalidasi tag `datetime` di DTO), jadi perbandingan string sama dengan perbandingan
// tanggal.

// validateDates checks the cross-field date rules and returns one error per offending field.
func validateDates(startDate, endDate string, krsStart, krsEnd *string) error {
	var fields []problem.FieldError
	add := func(field, msg string) { fields = append(fields, problem.FieldError{Field: field, Message: msg}) }

	if endDate <= startDate {
		add("endDate", "Tanggal selesai harus setelah tanggal mulai.")
	}
	switch {
	case krsStart == nil && krsEnd != nil:
		add("krsStartDate", "Isi tanggal buka KRS, atau kosongkan keduanya.")
	case krsStart != nil && krsEnd == nil:
		add("krsEndDate", "Isi tanggal tutup KRS, atau kosongkan keduanya.")
	case krsStart != nil && krsEnd != nil:
		if *krsEnd < *krsStart {
			add("krsEndDate", "Tanggal tutup KRS tidak boleh sebelum tanggal buka.")
		} else if *krsEnd > endDate {
			add("krsEndDate", "KRS harus ditutup paling lambat pada tanggal selesai periode.")
		}
	}
	if len(fields) > 0 {
		return apperror.Validation(fields)
	}
	return nil
}

// krsStatus derives the KRS state of a term for a given day (YYYY-MM-DD in the campus timezone).
// Tanggal buka dan tutup sama-sama inklusif.
func krsStatus(krsStart, krsEnd *string, today string) termdto.KrsStatus {
	switch {
	case krsStart == nil || krsEnd == nil:
		return termdto.KrsNotScheduled
	case today < *krsStart:
		return termdto.KrsUpcoming
	case today > *krsEnd:
		return termdto.KrsClosed
	default:
		return termdto.KrsOpen
	}
}

// emptyToNil treats "" as not filled (form tanggal yang dikosongkan).
func emptyToNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}
