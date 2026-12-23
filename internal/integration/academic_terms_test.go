package integration_test

import (
	"net/http"
	"testing"
	"time"
)

// Tes integrasi modul Periode Akademik: router sungguhan + MySQL siakad_test.

func createTerm(t *testing.T, c *client, body map[string]any) resp {
	t.Helper()
	r := c.do("POST", "/api/v1/academic-terms", body)
	expect(t, r, http.StatusCreated, "")
	return r
}

// termCodes returns the codes of a GET /academic-terms page, in order.
func termCodes(r resp) []string {
	items, _ := r.body["items"].([]any)
	out := make([]string, 0, len(items))
	for _, raw := range items {
		out = append(out, raw.(map[string]any)["code"].(string))
	}
	return out
}

func equalCodes(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestAcademicTermCRUDActivationAndAudit(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	// Belum ada periode aktif.
	expect(t, admin.do("GET", "/api/v1/academic-terms/active", nil), http.StatusNotFound, "ACTIVE_ACADEMIC_TERM_NOT_FOUND")

	// Tambah: kode PDDikti dan nama dihitung, periode baru tidak aktif.
	ganjil := createTerm(t, admin, map[string]any{
		"startYear": 2026, "semester": "GANJIL", "startDate": "2026-09-01", "endDate": "2027-01-31",
		"krsStartDate": "2026-08-15", "krsEndDate": "2026-08-31",
	})
	if ganjil.body["code"] != "20261" || ganjil.body["name"] != "Ganjil 2026/2027" || ganjil.body["academicYear"] != "2026/2027" ||
		ganjil.body["isActive"] != false || ganjil.body["version"] != float64(0) || ganjil.body["krsStartDate"] != "2026-08-15" {
		t.Fatalf("unexpected term: %s", ganjil.raw)
	}
	genap := createTerm(t, admin, map[string]any{
		"startYear": 2026, "semester": "GENAP", "startDate": "2027-02-15", "endDate": "2027-07-15",
		"krsStartDate": nil, "krsEndDate": nil,
	})
	if genap.body["code"] != "20262" || genap.body["krsStatus"] != "NOT_SCHEDULED" || genap.body["krsStartDate"] != nil {
		t.Fatalf("term without KRS window: %s", genap.raw)
	}

	// Periode unik → 409 dengan error di field semester.
	dup := admin.do("POST", "/api/v1/academic-terms", map[string]any{
		"startYear": 2026, "semester": "GANJIL", "startDate": "2026-09-02", "endDate": "2027-01-30",
	})
	expect(t, dup, http.StatusConflict, "ACADEMIC_TERM_EXISTS")
	if dup.fieldErr("semester") == "" {
		t.Fatalf("duplicate period should be a field error: %s", dup.raw)
	}

	// Bentuk data (tag validate) → 400 per field.
	bad := admin.do("POST", "/api/v1/academic-terms", map[string]any{
		"startYear": 1999, "semester": "SISIPAN", "startDate": "01-09-2026", "endDate": "",
	})
	expect(t, bad, http.StatusBadRequest, "VALIDATION_ERROR")
	for _, f := range []string{"startYear", "semester", "startDate", "endDate"} {
		if bad.fieldErr(f) == "" {
			t.Fatalf("expected field error %s: %s", f, bad.raw)
		}
	}
	// Aturan antar-field (service) → 400 di field yang tepat.
	crossField := map[string]map[string]any{
		"endDate":      {"startYear": 2027, "semester": "GANJIL", "startDate": "2027-09-01", "endDate": "2027-08-01"},
		"krsStartDate": {"startYear": 2027, "semester": "GANJIL", "startDate": "2027-09-01", "endDate": "2028-01-31", "krsEndDate": "2027-08-31"},
		"krsEndDate":   {"startYear": 2027, "semester": "GANJIL", "startDate": "2027-09-01", "endDate": "2028-01-31", "krsStartDate": "2027-08-15", "krsEndDate": "2028-02-01"},
	}
	for field, body := range crossField {
		r := admin.do("POST", "/api/v1/academic-terms", body)
		expect(t, r, http.StatusBadRequest, "VALIDATION_ERROR")
		if r.fieldErr(field) == "" {
			t.Fatalf("expected field error %s: %s", field, r.raw)
		}
	}

	// Daftar: terbaru dulu; filter dan pencarian.
	createTerm(t, admin, map[string]any{"startYear": 2025, "semester": "GENAP", "startDate": "2026-02-15", "endDate": "2026-07-15"})
	checks := map[string][]string{
		"/api/v1/academic-terms":                    {"20262", "20261", "20252"},
		"/api/v1/academic-terms?semester=GANJIL":    {"20261"},
		"/api/v1/academic-terms?startYear=2025":     {"20252"},
		"/api/v1/academic-terms?q=2026%2F2027":      {"20262", "20261"},
		"/api/v1/academic-terms?sort=startDate,asc": {"20252", "20261", "20262"},
		"/api/v1/academic-terms?size=1&page=1":      {"20261"},
	}
	for path, want := range checks {
		r := admin.do("GET", path, nil)
		expect(t, r, http.StatusOK, "")
		if got := termCodes(r); !equalCodes(got, want) {
			t.Fatalf("%s: got %v, want %v", path, got, want)
		}
	}
	expect(t, admin.do("GET", "/api/v1/academic-terms?semester=SISIPAN", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("GET", "/api/v1/academic-terms?startYear=abc", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("GET", "/api/v1/academic-terms?sort=semester,asc", nil), http.StatusBadRequest, "")

	// Aktivasi: hanya satu periode aktif; mengaktifkan yang lain menonaktifkan yang lama.
	ganjilID, genapID := ganjil.str("id"), genap.str("id")
	act := admin.do("POST", "/api/v1/academic-terms/"+ganjilID+"/activate", nil)
	expect(t, act, http.StatusOK, "")
	if act.body["isActive"] != true {
		t.Fatalf("activate: %s", act.raw)
	}
	if active := admin.do("GET", "/api/v1/academic-terms/active", nil); active.body["code"] != "20261" {
		t.Fatalf("active term: %s", active.raw)
	}
	expect(t, admin.do("POST", "/api/v1/academic-terms/"+genapID+"/activate", nil), http.StatusOK, "")
	if active := admin.do("GET", "/api/v1/academic-terms/active", nil); active.body["code"] != "20262" {
		t.Fatalf("active term after switch: %s", active.raw)
	}
	if g := admin.do("GET", "/api/v1/academic-terms/"+ganjilID, nil); g.body["isActive"] != false {
		t.Fatalf("previous term must be inactive: %s", g.raw)
	}
	if n := e.count("SELECT COUNT(*) FROM academic_term WHERE is_active = 1"); n != 1 {
		t.Fatalf("exactly one active term expected, got %d", n)
	}
	// Mengaktifkan yang sudah aktif tidak mengubah apa pun (version tetap).
	before := admin.do("GET", "/api/v1/academic-terms/"+genapID, nil).body["version"]
	again := admin.do("POST", "/api/v1/academic-terms/"+genapID+"/activate", nil)
	expect(t, again, http.StatusOK, "")
	if again.body["version"] != before {
		t.Fatalf("re-activating must be a no-op: %s", again.raw)
	}

	// Ubah: version benar → naik; version basi → 409; ganti ke periode yang sudah ada → 409.
	g := admin.do("GET", "/api/v1/academic-terms/"+ganjilID, nil)
	upd := admin.do("PATCH", "/api/v1/academic-terms/"+ganjilID, map[string]any{
		"startYear": 2026, "semester": "GANJIL", "startDate": "2026-09-01", "endDate": "2027-01-31",
		"krsStartDate": nil, "krsEndDate": nil, "version": g.body["version"],
	})
	expect(t, upd, http.StatusOK, "")
	if upd.body["krsStatus"] != "NOT_SCHEDULED" || upd.body["version"] == g.body["version"] {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	expect(t, admin.do("PATCH", "/api/v1/academic-terms/"+ganjilID, map[string]any{
		"startYear": 2026, "semester": "GANJIL", "startDate": "2026-09-01", "endDate": "2027-01-31", "version": g.body["version"],
	}), http.StatusConflict, "VERSION_CONFLICT")
	taken := admin.do("PATCH", "/api/v1/academic-terms/"+ganjilID, map[string]any{
		"startYear": 2026, "semester": "GENAP", "startDate": "2026-09-01", "endDate": "2027-01-31", "version": upd.body["version"],
	})
	expect(t, taken, http.StatusConflict, "ACADEMIC_TERM_EXISTS")

	// Hapus: periode aktif ditolak, yang tidak aktif boleh.
	expect(t, admin.do("DELETE", "/api/v1/academic-terms/"+genapID, nil), http.StatusConflict, "ACADEMIC_TERM_ACTIVE")
	expect(t, admin.do("DELETE", "/api/v1/academic-terms/"+ganjilID, nil), http.StatusNoContent, "")
	expect(t, admin.do("GET", "/api/v1/academic-terms/"+ganjilID, nil), http.StatusNotFound, "ACADEMIC_TERM_NOT_FOUND")
	expect(t, admin.do("GET", "/api/v1/academic-terms/bukan-uuid", nil), http.StatusNotFound, "ACADEMIC_TERM_NOT_FOUND")
	expect(t, admin.do("POST", "/api/v1/academic-terms/01938a70-0000-7000-8000-000000000000/activate", nil), http.StatusNotFound, "ACADEMIC_TERM_NOT_FOUND")

	// Audit dalam transaksi yang sama; request gagal tidak meninggalkan jejak.
	for action, want := range map[string]int{
		"ACADEMIC_TERM_CREATED": 3, "ACADEMIC_TERM_UPDATED": 1, "ACADEMIC_TERM_ACTIVATED": 2, "ACADEMIC_TERM_DELETED": 1,
	} {
		if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity = 'academic_term' AND action = ?", action); n != want {
			t.Fatalf("audit %s: got %d, want %d", action, n, want)
		}
	}
	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity = 'academic_term'"); n != 7 {
		t.Fatalf("failed or no-op requests must not be audited, got %d rows", n)
	}
}

func TestAcademicTermKrsStatusFollowsClock(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	day := func(offset int) string {
		return e.clock.Now().In(jakarta).AddDate(0, 0, offset).Format("2006-01-02")
	}
	// KRS dibuka 3–5 hari lagi; perkuliahan setelahnya.
	term := createTerm(t, admin, map[string]any{
		"startYear": 2026, "semester": "GANJIL", "startDate": day(6), "endDate": day(150),
		"krsStartDate": day(3), "krsEndDate": day(5),
	})
	path := "/api/v1/academic-terms/" + term.str("id")
	status := func() any { return admin.do("GET", path, nil).body["krsStatus"] }

	if term.body["krsStatus"] != "UPCOMING" {
		t.Fatalf("before window: %s", term.raw)
	}
	e.clock.Advance(4 * 24 * time.Hour)
	if s := status(); s != "OPEN" {
		t.Fatalf("inside window: got %v", s)
	}
	e.clock.Advance(3 * 24 * time.Hour)
	if s := status(); s != "CLOSED" {
		t.Fatalf("after window: got %v", s)
	}
}

func TestAcademicTermPermissions(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	term := createTerm(t, admin, map[string]any{"startYear": 2026, "semester": "GANJIL", "startDate": "2026-09-01", "endDate": "2027-01-31"})
	expect(t, admin.do("POST", "/api/v1/academic-terms/"+term.str("id")+"/activate", nil), http.StatusOK, "")

	// Peran hanya-baca: boleh melihat, tidak boleh menulis atau mengaktifkan.
	viewer := createRole(t, admin, "VIEWER_PERIODE", "Lihat Periode", []string{"academic_term:read"})
	createUser(t, admin, "staf.baa", "Staf BAA", "", "Sementara123", []string{viewer["id"].(string)})
	staf := loginFresh(t, e, "staf.baa", "Sementara123", "PeriodeAkademik2026")
	expect(t, staf.do("GET", "/api/v1/academic-terms", nil), http.StatusOK, "")
	expect(t, staf.do("GET", "/api/v1/academic-terms/"+term.str("id"), nil), http.StatusOK, "")
	expect(t, staf.do("POST", "/api/v1/academic-terms", map[string]any{"startYear": 2026, "semester": "GENAP", "startDate": "2027-02-01", "endDate": "2027-07-01"}), http.StatusForbidden, "FORBIDDEN")
	expect(t, staf.do("POST", "/api/v1/academic-terms/"+term.str("id")+"/activate", nil), http.StatusForbidden, "FORBIDDEN")
	expect(t, staf.do("DELETE", "/api/v1/academic-terms/"+term.str("id"), nil), http.StatusForbidden, "FORBIDDEN")

	// Tanpa izin academic_term:* : daftar ditolak, tetapi periode aktif tetap bisa dibaca
	// (dibutuhkan dosen dan mahasiswa); tanpa login → 401.
	createUser(t, admin, "tanpa.izin", "Tanpa Izin", "", "Sementara123", nil)
	none := loginFresh(t, e, "tanpa.izin", "Sementara123", "TanpaIzin2026")
	expect(t, none.do("GET", "/api/v1/academic-terms", nil), http.StatusForbidden, "FORBIDDEN")
	if active := none.do("GET", "/api/v1/academic-terms/active", nil); active.status != http.StatusOK || active.body["code"] != "20261" {
		t.Fatalf("active term must be readable by any signed-in user: %s", active.raw)
	}
	expect(t, e.newClient().do("GET", "/api/v1/academic-terms/active", nil), http.StatusUnauthorized, "")
}
