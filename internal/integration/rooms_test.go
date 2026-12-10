package integration_test

import (
	"net/http"
	"testing"
)

// Tes integrasi modul Ruang Kuliah (langkah 8 tutorial): router sungguhan + MySQL siakad_test.
// Satu tes = satu cerita pengguna; setiap tes mulai dari database kosong (newEnv → resetDatabase).

func createRoom(t *testing.T, c *client, body map[string]any) resp {
	t.Helper()
	r := c.do("POST", "/api/v1/rooms", body)
	expect(t, r, http.StatusCreated, "")
	return r
}

// roomCodes returns the codes of a GET /rooms page, in order.
func roomCodes(r resp) []string {
	items, _ := r.body["items"].([]any)
	out := make([]string, 0, len(items))
	for _, raw := range items {
		out = append(out, raw.(map[string]any)["code"].(string))
	}
	return out
}

func TestRoomCRUDValidationAndAudit(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	// Tambah: status awal ACTIVE, version 0, field opsional tersimpan.
	k201 := createRoom(t, admin, map[string]any{
		"code": "K-201", "name": "Ruang Kuliah 201", "building": "Gedung K", "floor": 2, "capacity": 40,
		"type": "KELAS", "notes": "Proyektor, AC",
	})
	if k201.body["status"] != "ACTIVE" || k201.body["version"] != float64(0) || k201.body["floor"] != float64(2) {
		t.Fatalf("unexpected room: %s", k201.raw)
	}
	lab := createRoom(t, admin, map[string]any{"code": "LAB-KOM1", "name": "Lab Komputer 1", "building": "Gedung K", "capacity": 30, "type": "LAB"})
	if lab.body["floor"] != nil || lab.body["notes"] != nil {
		t.Fatalf("optional fields should be null: %s", lab.raw)
	}
	createRoom(t, admin, map[string]any{"code": "AULA-1", "name": "Aula Utama", "building": "Gedung Pusat", "floor": 0, "capacity": 300, "type": "AULA"})

	// Kode unik → 409 dengan error di field code (dipasang frontend ke input Kode).
	dup := admin.do("POST", "/api/v1/rooms", map[string]any{"code": "K-201", "name": "X", "building": "Y", "capacity": 10, "type": "KELAS"})
	expect(t, dup, http.StatusConflict, "ROOM_CODE_TAKEN")
	if dup.fieldErr("code") == "" {
		t.Fatalf("duplicate code should be a field error: %s", dup.raw)
	}

	// Validasi bentuk data (tag validate di DTO) → 400 dengan error per field.
	bad := admin.do("POST", "/api/v1/rooms", map[string]any{"code": "k 201", "name": "", "building": "", "floor": 200, "capacity": 0, "type": "GUDANG"})
	expect(t, bad, http.StatusBadRequest, "VALIDATION_ERROR")
	for _, f := range []string{"code", "name", "building", "floor", "capacity", "type"} {
		if bad.fieldErr(f) == "" {
			t.Fatalf("expected field error %s: %s", f, bad.raw)
		}
	}

	// Daftar: urut default code,asc; filter; sort; paginasi.
	list := admin.do("GET", "/api/v1/rooms", nil)
	expect(t, list, http.StatusOK, "")
	if got := roomCodes(list); len(got) != 3 || got[0] != "AULA-1" || got[1] != "K-201" || got[2] != "LAB-KOM1" {
		t.Fatalf("default order should be code asc: %v", got)
	}
	checks := map[string][]string{
		"/api/v1/rooms?type=LAB":                        {"LAB-KOM1"},
		"/api/v1/rooms?minCapacity=100":                 {"AULA-1"},
		"/api/v1/rooms?q=gedung%20k":                    {"K-201", "LAB-KOM1"},
		"/api/v1/rooms?sort=capacity,desc":              {"AULA-1", "K-201", "LAB-KOM1"},
		"/api/v1/rooms?q=komputer&type=LAB":             {"LAB-KOM1"},
		"/api/v1/rooms?sort=capacity,asc&size=1&page=1": {"K-201"},
	}
	for path, want := range checks {
		r := admin.do("GET", path, nil)
		expect(t, r, http.StatusOK, "")
		got := roomCodes(r)
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", path, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", path, got, want)
			}
		}
	}
	if page := admin.do("GET", "/api/v1/rooms?size=1", nil); page.body["totalItems"] != float64(3) || page.body["totalPages"] != float64(3) {
		t.Fatalf("pagination totals: %s", page.raw)
	}
	expect(t, admin.do("GET", "/api/v1/rooms?type=GUDANG", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("GET", "/api/v1/rooms?minCapacity=abc", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("GET", "/api/v1/rooms?sort=notes,asc", nil), http.StatusBadRequest, "")

	// Ubah dengan version yang benar → version naik; version lama → 409 VERSION_CONFLICT.
	id := k201.str("id")
	upd := admin.do("PATCH", "/api/v1/rooms/"+id, map[string]any{
		"code": "K-201", "name": "Ruang Kuliah 201", "building": "Gedung K", "floor": 2, "capacity": 45,
		"type": "KELAS", "status": "INACTIVE", "notes": nil, "version": 0,
	})
	expect(t, upd, http.StatusOK, "")
	if upd.body["version"] != float64(1) || upd.body["capacity"] != float64(45) || upd.body["status"] != "INACTIVE" || upd.body["notes"] != nil {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	stale := admin.do("PATCH", "/api/v1/rooms/"+id, map[string]any{
		"code": "K-201", "name": "Basi", "building": "Gedung K", "capacity": 45, "type": "KELAS", "status": "ACTIVE", "version": 0,
	})
	expect(t, stale, http.StatusConflict, "VERSION_CONFLICT")
	taken := admin.do("PATCH", "/api/v1/rooms/"+id, map[string]any{
		"code": "LAB-KOM1", "name": "X", "building": "Gedung K", "capacity": 45, "type": "KELAS", "status": "ACTIVE", "version": 1,
	})
	expect(t, taken, http.StatusConflict, "ROOM_CODE_TAKEN")
	if inactive := admin.do("GET", "/api/v1/rooms?status=INACTIVE", nil); len(roomCodes(inactive)) != 1 {
		t.Fatalf("status filter: %s", inactive.raw)
	}

	// Detail & hapus.
	expect(t, admin.do("GET", "/api/v1/rooms/"+id, nil), http.StatusOK, "")
	expect(t, admin.do("GET", "/api/v1/rooms/bukan-uuid", nil), http.StatusNotFound, "ROOM_NOT_FOUND")
	expect(t, admin.do("GET", "/api/v1/rooms/01938a70-0000-7000-8000-000000000000", nil), http.StatusNotFound, "ROOM_NOT_FOUND")
	expect(t, admin.do("DELETE", "/api/v1/rooms/"+id, nil), http.StatusNoContent, "")
	expect(t, admin.do("GET", "/api/v1/rooms/"+id, nil), http.StatusNotFound, "ROOM_NOT_FOUND")
	expect(t, admin.do("DELETE", "/api/v1/rooms/"+id, nil), http.StatusNotFound, "ROOM_NOT_FOUND")

	// Audit tercatat dalam transaksi yang sama dengan perubahan data.
	for action, want := range map[string]int{"ROOM_CREATED": 3, "ROOM_UPDATED": 1, "ROOM_DELETED": 1} {
		if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity = 'room' AND action = ?", action); n != want {
			t.Fatalf("audit %s: got %d, want %d", action, n, want)
		}
	}
	// Request yang gagal (duplikat, versi basi) tidak meninggalkan jejak audit.
	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity = 'room'"); n != 5 {
		t.Fatalf("failed requests must not be audited, got %d rows", n)
	}
}

func TestRoomPermissions(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	room := createRoom(t, admin, map[string]any{"code": "K-101", "name": "Ruang 101", "building": "Gedung K", "capacity": 40, "type": "KELAS"})

	// Peran hanya-baca: boleh melihat, tidak boleh menulis.
	viewer := createRole(t, admin, "VIEWER_RUANG", "Lihat Ruang", []string{"room:read"})
	createUser(t, admin, "staf.ruang", "Staf Ruang", "", "Sementara123", []string{viewer["id"].(string)})
	staf := loginFresh(t, e, "staf.ruang", "Sementara123", "RuangKuliah2026")
	expect(t, staf.do("GET", "/api/v1/rooms", nil), http.StatusOK, "")
	expect(t, staf.do("GET", "/api/v1/rooms/"+room.str("id"), nil), http.StatusOK, "")
	expect(t, staf.do("POST", "/api/v1/rooms", map[string]any{"code": "K-102", "name": "R", "building": "G", "capacity": 10, "type": "KELAS"}), http.StatusForbidden, "FORBIDDEN")
	expect(t, staf.do("DELETE", "/api/v1/rooms/"+room.str("id"), nil), http.StatusForbidden, "FORBIDDEN")

	// Tanpa izin room:* sama sekali → 403; tanpa login → 401.
	createUser(t, admin, "tanpa.izin", "Tanpa Izin", "", "Sementara123", nil)
	none := loginFresh(t, e, "tanpa.izin", "Sementara123", "TanpaIzin2026")
	expect(t, none.do("GET", "/api/v1/rooms", nil), http.StatusForbidden, "FORBIDDEN")
	expect(t, e.newClient().do("GET", "/api/v1/rooms", nil), http.StatusUnauthorized, "")
}
