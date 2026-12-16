package integration_test

import (
	"net/http"
	"testing"
)

func TestLecturerAccount(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	l := admin.do("POST", "/api/v1/lecturers", map[string]any{"nidn": "0512037801", "fullName": "Dr. Maria Sari"})
	expect(t, l, http.StatusCreated, "")
	id := l.str("id")
	if l.body["userId"] != nil {
		t.Fatalf("new lecturer must not have an account: %s", l.raw)
	}

	r := admin.do("POST", "/api/v1/lecturers/"+id+"/account", map[string]any{"username": "0512037801"})
	expect(t, r, http.StatusCreated, "")
	activation := r.body["activation"].(map[string]any)
	temp, _ := activation["temporaryPassword"].(string)
	if activation["method"] != "TEMPORARY_PASSWORD" || temp == "" || r.body["lecturer"].(map[string]any)["userId"] == nil {
		t.Fatalf("expected a linked account with a temporary password: %s", r.raw)
	}
	expect(t, admin.do("POST", "/api/v1/lecturers/"+id+"/account", map[string]any{"username": "maria"}), http.StatusConflict, "LECTURER_ACCOUNT_EXISTS")

	maria := e.newClient()
	user := maria.mustLogin("0512037801", temp)
	roles, _ := user["roles"].([]any)
	if user["mustChangePassword"] != true || len(roles) != 1 || roles[0].(map[string]any)["code"] != "DOSEN" {
		t.Fatalf("expected DOSEN role and forced password change: %v", user)
	}

	upd := admin.do("PATCH", "/api/v1/lecturers/"+id, map[string]any{
		"nidn": "0512037801", "fullName": "Dr. Maria Sari, M.Kom.", "email": "maria@usd.test", "status": "ACTIVE",
		"version": r.body["lecturer"].(map[string]any)["version"],
	})
	expect(t, upd, http.StatusOK, "")
	if n := e.count("SELECT COUNT(*) FROM app_user WHERE username = '0512037801' AND full_name = 'Dr. Maria Sari, M.Kom.' AND email = 'maria@usd.test'"); n != 1 {
		t.Fatal("lecturer name and email must be synced to the account")
	}

	other := admin.do("POST", "/api/v1/lecturers", map[string]any{"fullName": "Andi", "email": "andi@usd.test"})
	expect(t, other, http.StatusCreated, "")
	taken := admin.do("POST", "/api/v1/lecturers/"+other.str("id")+"/account", map[string]any{"username": "0512037801"})
	expect(t, taken, http.StatusConflict, "USER_USERNAME_TAKEN")
	if taken.fieldErr("username") == "" {
		t.Fatalf("username conflict must be a field error: %s", taken.raw)
	}
	byEmail := admin.do("POST", "/api/v1/lecturers/"+other.str("id")+"/account", map[string]any{"username": "andi"})
	expect(t, byEmail, http.StatusCreated, "")
	if byEmail.body["activation"].(map[string]any)["method"] != "EMAIL" || len(e.mail.messages()) != 1 {
		t.Fatalf("lecturer with email must get an activation link: %s", byEmail.raw)
	}

	viewer := createRole(t, admin, "LIHAT_DOSEN", "Lihat Dosen", []string{"lecturer:read"})
	createUser(t, admin, "staf.dosen", "Staf", "", "Sementara123", []string{viewer["id"].(string)})
	staf := loginFresh(t, e, "staf.dosen", "Sementara123", "StafDosen2026")
	expect(t, staf.do("POST", "/api/v1/lecturers/"+id+"/account", map[string]any{"username": "x123"}), http.StatusForbidden, "FORBIDDEN")
	expect(t, admin.do("POST", "/api/v1/lecturers/bukan-uuid/account", map[string]any{"username": "x123"}), http.StatusNotFound, "LECTURER_NOT_FOUND")
}
