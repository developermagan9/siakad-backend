package academicterm

import (
	"testing"

	"github.com/example/siakad-backend/pkg/apperror"
	termdto "github.com/example/siakad-backend/pkg/dto/academicterm"
)

func ptr(s string) *string { return &s }

func TestValidateDates(t *testing.T) {
	cases := []struct {
		name             string
		start, end       string
		krsStart, krsEnd *string
		wantField        string // "" = valid
	}{
		{"valid tanpa KRS", "2026-09-01", "2027-01-31", nil, nil, ""},
		{"valid dengan KRS sebelum perkuliahan", "2026-09-01", "2027-01-31", ptr("2026-08-15"), ptr("2026-08-31"), ""},
		{"KRS satu hari", "2026-09-01", "2027-01-31", ptr("2026-08-20"), ptr("2026-08-20"), ""},
		{"KRS tutup di hari terakhir periode", "2026-09-01", "2027-01-31", ptr("2027-01-01"), ptr("2027-01-31"), ""},
		{"selesai sama dengan mulai", "2026-09-01", "2026-09-01", nil, nil, "endDate"},
		{"selesai sebelum mulai", "2026-09-01", "2026-08-01", nil, nil, "endDate"},
		{"hanya tanggal tutup KRS", "2026-09-01", "2027-01-31", nil, ptr("2026-08-31"), "krsStartDate"},
		{"hanya tanggal buka KRS", "2026-09-01", "2027-01-31", ptr("2026-08-15"), nil, "krsEndDate"},
		{"KRS tutup sebelum buka", "2026-09-01", "2027-01-31", ptr("2026-08-31"), ptr("2026-08-15"), "krsEndDate"},
		{"KRS tutup setelah periode", "2026-09-01", "2027-01-31", ptr("2026-08-15"), ptr("2027-02-01"), "krsEndDate"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateDates(c.start, c.end, c.krsStart, c.krsEnd)
			if c.wantField == "" {
				if err != nil {
					t.Fatalf("expected valid, got %v", err)
				}
				return
			}
			appErr, ok := apperror.As(err)
			if !ok || appErr.Code != "VALIDATION_ERROR" {
				t.Fatalf("expected VALIDATION_ERROR, got %v", err)
			}
			found := false
			for _, f := range appErr.Fields {
				found = found || f.Field == c.wantField
			}
			if !found {
				t.Fatalf("expected error on %s, got %+v", c.wantField, appErr.Fields)
			}
		})
	}
}

func TestKrsStatus(t *testing.T) {
	krsOpen, krsClose := ptr("2026-08-15"), ptr("2026-08-31")
	cases := map[string]termdto.KrsStatus{
		"2026-08-14": termdto.KrsUpcoming,
		"2026-08-15": termdto.KrsOpen, // tanggal buka inklusif
		"2026-08-20": termdto.KrsOpen,
		"2026-08-31": termdto.KrsOpen, // tanggal tutup inklusif
		"2026-09-01": termdto.KrsClosed,
	}
	for today, want := range cases {
		if got := krsStatus(krsOpen, krsClose, today); got != want {
			t.Errorf("%s: got %s, want %s", today, got, want)
		}
	}
	if got := krsStatus(nil, nil, "2026-08-20"); got != termdto.KrsNotScheduled {
		t.Errorf("tanpa jadwal KRS: got %s", got)
	}
}

func TestEmptyToNil(t *testing.T) {
	if emptyToNil(ptr("")) != nil || emptyToNil(nil) != nil {
		t.Fatal("empty string and nil must become nil")
	}
	if v := emptyToNil(ptr("2026-08-15")); v == nil || *v != "2026-08-15" {
		t.Fatal("non-empty value must be kept")
	}
}

func TestTermName(t *testing.T) {
	if got := termdto.TermName(termdto.SemesterGanjil, 2026); got != "Ganjil 2026/2027" {
		t.Fatalf("got %q", got)
	}
	if got := termdto.TermName(termdto.SemesterPendek, 2025); got != "Pendek 2025/2026" {
		t.Fatalf("got %q", got)
	}
}
