package integration_test

import (
	"net/http"
	"strings"
	"testing"
)

// seedProgram creates faculty FST with study program TI (S1) and returns the program ID.
func seedProgram(t *testing.T, admin *client) (facultyID, programID string) {
	t.Helper()
	f := admin.do("POST", "/api/v1/faculties", map[string]any{"code": "FST", "name": "Fakultas Sains dan Teknologi"})
	expect(t, f, http.StatusCreated, "")
	sp := admin.do("POST", "/api/v1/study-programs", map[string]any{
		"facultyId": f.str("id"), "code": "TI", "name": "Informatika", "level": "S1",
	})
	expect(t, sp, http.StatusCreated, "")
	return f.str("id"), sp.str("id")
}

func createStudent(t *testing.T, admin *client, body map[string]any) resp {
	t.Helper()
	r := admin.do("POST", "/api/v1/students", body)
	expect(t, r, http.StatusCreated, "")
	return r
}

func TestFacultyAndStudyProgramManagement(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	facultyID, programID := seedProgram(t, admin)
	expect(t, admin.do("POST", "/api/v1/faculties", map[string]any{"code": "FST", "name": "Lagi"}), http.StatusConflict, "CODE_TAKEN")
	bad := admin.do("POST", "/api/v1/study-programs", map[string]any{"facultyId": facultyID, "code": "x y", "name": "", "level": "S9"})
	for _, f := range []string{"code", "name", "level"} {
		if bad.fieldErr(f) == "" {
			t.Fatalf("expected field error %s: %s", f, bad.raw)
		}
	}

	list := admin.do("GET", "/api/v1/faculties", nil)
	expect(t, list, http.StatusOK, "")
	fac := list.list[0].(map[string]any)
	if programs := fac["studyPrograms"].([]any); len(programs) != 1 {
		t.Fatalf("faculty should list its study program: %s", list.raw)
	}

	upd := admin.do("PATCH", "/api/v1/faculties/"+facultyID, map[string]any{"code": "FST", "name": "FST Baru", "version": fac["version"]})
	expect(t, upd, http.StatusOK, "")
	expect(t, admin.do("PATCH", "/api/v1/faculties/"+facultyID, map[string]any{"code": "FST", "name": "X", "version": fac["version"]}), http.StatusConflict, "VERSION_CONFLICT")
	expect(t, admin.do("DELETE", "/api/v1/faculties/"+facultyID, nil), http.StatusConflict, "FACULTY_IN_USE")

	createStudent(t, admin, map[string]any{"nim": "235314001", "fullName": "Ani", "studyProgramId": programID, "entryYear": 2023})
	expect(t, admin.do("DELETE", "/api/v1/study-programs/"+programID, nil), http.StatusConflict, "STUDY_PROGRAM_IN_USE")

	other := admin.do("POST", "/api/v1/study-programs", map[string]any{"facultyId": facultyID, "code": "MAT", "name": "Matematika", "level": "S1"})
	expect(t, other, http.StatusCreated, "")
	expect(t, admin.do("DELETE", "/api/v1/study-programs/"+other.str("id"), nil), http.StatusNoContent, "")
	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity IN ('faculty','study_program')"); n < 5 {
		t.Fatalf("expected faculty/study program audit rows, got %d", n)
	}
}

func TestLecturerManagement(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	_, programID := seedProgram(t, admin)

	l := admin.do("POST", "/api/v1/lecturers", map[string]any{
		"nidn": "0512037801", "fullName": "Dr. Maria Sari", "email": "maria@usd.test", "studyProgramId": programID,
	})
	expect(t, l, http.StatusCreated, "")
	if l.body["status"] != "ACTIVE" || l.body["adviseeCount"] != float64(0) {
		t.Fatalf("unexpected lecturer: %s", l.raw)
	}
	expect(t, admin.do("POST", "/api/v1/lecturers", map[string]any{"nidn": "0512037801", "fullName": "X"}), http.StatusConflict, "LECTURER_NIDN_TAKEN")
	if r := admin.do("POST", "/api/v1/lecturers", map[string]any{"nidn": "05-12", "fullName": "X"}); r.fieldErr("nidn") == "" {
		t.Fatalf("NIDN must be digits: %s", r.raw)
	}

	createStudent(t, admin, map[string]any{"nim": "235314001", "fullName": "Ani", "studyProgramId": programID, "entryYear": 2023, "advisorId": l.str("id")})
	got := admin.do("GET", "/api/v1/lecturers/"+l.str("id"), nil)
	if got.body["adviseeCount"] != float64(1) {
		t.Fatalf("advisee count should be 1: %s", got.raw)
	}
	upd := admin.do("PATCH", "/api/v1/lecturers/"+l.str("id"), map[string]any{
		"nidn": "0512037801", "fullName": "Dr. Maria Sari, M.Kom.", "email": nil, "studyProgramId": programID,
		"status": "INACTIVE", "version": got.body["version"],
	})
	expect(t, upd, http.StatusOK, "")
	if upd.body["status"] != "INACTIVE" || upd.body["email"] != nil {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	page := admin.do("GET", "/api/v1/lecturers?status=INACTIVE&q=maria", nil)
	if page.body["totalItems"] != float64(1) {
		t.Fatalf("filter failed: %s", page.raw)
	}
}

func TestStudentAccountActivatedByEmail(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	_, programID := seedProgram(t, admin)

	r := createStudent(t, admin, map[string]any{
		"nim": "235314001", "fullName": "Ani Wijaya", "email": "ani@student.usd.test", "studyProgramId": programID,
		"entryYear": 2023, "gender": "P", "birthPlace": "Yogyakarta", "birthDate": "2005-08-17", "phone": "08123",
	})
	activation := r.body["activation"].(map[string]any)
	if activation["method"] != "EMAIL" || activation["temporaryPassword"] != nil {
		t.Fatalf("expected email activation without a password in the response: %s", r.raw)
	}
	student := r.body["student"].(map[string]any)
	if student["birthDate"] != "2005-08-17" || student["account"] == nil {
		t.Fatalf("unexpected student detail: %s", r.raw)
	}

	e.deps.AppServiceList.AuthSvc.Wait()
	sent := e.mail.messages()
	if len(sent) != 1 || sent[0].To != "ani@student.usd.test" || !strings.Contains(sent[0].Text, "235314001") {
		t.Fatalf("expected one activation email with the username: %+v", sent)
	}
	token := resetToken(t, sent[0].Text)

	ani := e.newClient()
	expect(t, ani.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": token, "newPassword": "Mawar2026a"}), http.StatusOK, "")
	user := ani.mustLogin("235314001", "Mawar2026a")
	if user["mustChangePassword"] != false || user["studentId"] != student["id"] {
		t.Fatalf("student should be active and linked: %v", user)
	}
	if perms := user["permissions"].([]any); len(perms) != 1 || perms[0] != "student:read_own" {
		t.Fatalf("MAHASISWA should only hold student:read_own: %v", perms)
	}

	mine := ani.do("GET", "/api/v1/me/student", nil)
	expect(t, mine, http.StatusOK, "")
	if mine.body["nim"] != "235314001" || mine.body["account"] != nil {
		t.Fatalf("own biodata must not include account details: %s", mine.raw)
	}
	// A student cannot list other students, users or roles.
	expect(t, ani.do("GET", "/api/v1/students", nil), http.StatusForbidden, "FORBIDDEN")
	expect(t, ani.do("GET", "/api/v1/students/"+student["id"].(string), nil), http.StatusForbidden, "FORBIDDEN")
	expect(t, ani.do("GET", "/api/v1/users", nil), http.StatusForbidden, "FORBIDDEN")

	// An administrator without a student record gets 404 on the self-service endpoint.
	expect(t, admin.do("GET", "/api/v1/me/student", nil), http.StatusNotFound, "STUDENT_PROFILE_NOT_FOUND")
}

func TestStudentAccountWithTemporaryPassword(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	_, programID := seedProgram(t, admin)

	r := createStudent(t, admin, map[string]any{"nim": "235314002", "fullName": "Budi Santoso", "studyProgramId": programID, "entryYear": 2023})
	activation := r.body["activation"].(map[string]any)
	temp, _ := activation["temporaryPassword"].(string)
	if activation["method"] != "TEMPORARY_PASSWORD" || len(temp) != 12 {
		t.Fatalf("expected a temporary password: %s", r.raw)
	}
	if len(e.mail.messages()) != 0 {
		t.Fatal("no email should be sent without an address")
	}

	budi := e.newClient()
	if u := budi.mustLogin("235314002", temp); u["mustChangePassword"] != true {
		t.Fatalf("temporary password must be changed: %v", u)
	}
	expect(t, budi.do("GET", "/api/v1/me/student", nil), http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED")
	expect(t, budi.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": temp, "newPassword": "Melati2026b"}), http.StatusNoContent, "")
	expect(t, budi.do("GET", "/api/v1/me/student", nil), http.StatusOK, "")

	// Resending issues a new temporary password and ends existing sessions.
	studentID := r.body["student"].(map[string]any)["id"].(string)
	again := admin.do("POST", "/api/v1/students/"+studentID+"/activation", nil)
	expect(t, again, http.StatusOK, "")
	if again.body["method"] != "TEMPORARY_PASSWORD" || again.body["temporaryPassword"] == temp {
		t.Fatalf("expected a new temporary password: %s", again.raw)
	}
	expect(t, budi.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, budi.login("235314002", "Melati2026b"), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
}

func TestStudentValidationUpdateAndConflicts(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	_, programID := seedProgram(t, admin)

	r := createStudent(t, admin, map[string]any{"nim": "235314003", "fullName": "Citra", "email": "citra@student.usd.test", "studyProgramId": programID, "entryYear": 2024})
	student := r.body["student"].(map[string]any)

	dup := admin.do("POST", "/api/v1/students", map[string]any{"nim": "235314003", "fullName": "X", "studyProgramId": programID, "entryYear": 2024})
	expect(t, dup, http.StatusConflict, "STUDENT_NIM_TAKEN")
	if dup.fieldErr("nim") == "" {
		t.Fatalf("NIM conflict must map to the field: %s", dup.raw)
	}
	// A NIM equal to an existing username (here the super admin) is rejected too.
	expect(t, admin.do("POST", "/api/v1/students", map[string]any{"nim": superUser, "fullName": "X", "studyProgramId": programID, "entryYear": 2024}), http.StatusConflict, "STUDENT_NIM_TAKEN")
	expect(t, admin.do("POST", "/api/v1/students", map[string]any{"nim": "235314999", "fullName": "X", "email": "CITRA@student.usd.test", "studyProgramId": programID, "entryYear": 2024}), http.StatusConflict, "USER_EMAIL_TAKEN")
	bad := admin.do("POST", "/api/v1/students", map[string]any{
		"nim": "2a-b", "fullName": "", "studyProgramId": "00000000-0000-0000-0000-000000000000", "entryYear": 1900,
		"gender": "X", "birthDate": "17-08-2005",
	})
	for _, f := range []string{"nim", "fullName", "entryYear", "gender", "birthDate"} {
		if bad.fieldErr(f) == "" {
			t.Fatalf("expected field error %s: %s", f, bad.raw)
		}
	}
	unknown := admin.do("POST", "/api/v1/students", map[string]any{"nim": "235314998", "fullName": "X", "studyProgramId": "00000000-0000-0000-0000-000000000000", "entryYear": 2024})
	if unknown.fieldErr("studyProgramId") == "" {
		t.Fatalf("unknown study program must be rejected: %s", unknown.raw)
	}

	upd := admin.do("PATCH", "/api/v1/students/"+student["id"].(string), map[string]any{
		"fullName": "Citra Lestari", "email": "citra.lestari@student.usd.test", "studyProgramId": programID,
		"entryYear": 2024, "status": "LEAVE", "version": student["version"],
	})
	expect(t, upd, http.StatusOK, "")
	if upd.body["status"] != "LEAVE" || upd.body["fullName"] != "Citra Lestari" {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	// Name and email are synced to the login account.
	account := admin.do("GET", "/api/v1/users/"+student["userId"].(string), nil)
	if account.body["fullName"] != "Citra Lestari" || account.body["email"] != "citra.lestari@student.usd.test" {
		t.Fatalf("account not synced: %s", account.raw)
	}
	expect(t, admin.do("PATCH", "/api/v1/students/"+student["id"].(string), map[string]any{
		"fullName": "Lagi", "studyProgramId": programID, "entryYear": 2024, "status": "ACTIVE", "version": student["version"],
	}), http.StatusConflict, "VERSION_CONFLICT")

	list := admin.do("GET", "/api/v1/students?status=LEAVE&entryYear=2024&q=lestari", nil)
	if list.body["totalItems"] != float64(1) {
		t.Fatalf("filters failed: %s", list.raw)
	}
	expect(t, admin.do("GET", "/api/v1/students?entryYear=abc", nil), http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestSelfServicePermissionsAndBuiltinRoles(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	_, programID := seedProgram(t, admin)

	// An academic admin who does NOT hold student:read_own can still create students (which assigns
	// MAHASISWA) and grant self-service permissions, because they cannot escalate anyone.
	staff := createRole(t, admin, "ADMIN_AKADEMIK", "Admin Akademik", []string{
		"user:read", "user:write", "role:read", "role:write", "student:read", "student:write", "faculty:read",
	})
	createUser(t, admin, "baa1", "Staf BAA", "", "Sementara1", []string{staff["id"].(string)})
	baa := loginFresh(t, e, "baa1", "Sementara1", "Stafbaa2026")
	expect(t, baa.do("POST", "/api/v1/students", map[string]any{"nim": "235314010", "fullName": "Dedi", "studyProgramId": programID, "entryYear": 2023}), http.StatusCreated, "")
	expect(t, baa.do("POST", "/api/v1/roles", map[string]any{"code": "ASISTEN", "name": "Asisten", "permissions": []string{"student:read_own"}}), http.StatusCreated, "")
	plain := createUser(t, admin, "tamu1", "Tamu", "", "Sementara1", nil)
	expect(t, baa.do("PUT", "/api/v1/users/"+plain["id"].(string)+"/roles", map[string]any{"roleIds": []string{e.roleID("MAHASISWA")}}), http.StatusOK, "")
	// ...but still cannot grant a controlled permission they lack.
	expect(t, baa.do("POST", "/api/v1/roles", map[string]any{"code": "X1", "name": "X", "permissions": []string{"lecturer:write"}}), http.StatusForbidden, "PERMISSION_GRANT_FORBIDDEN")

	// MAHASISWA is built in: editable by a super admin, never deletable. SUPER_ADMIN stays locked.
	roles := admin.do("GET", "/api/v1/roles", nil)
	var mhs, super map[string]any
	for _, raw := range roles.list {
		r := raw.(map[string]any)
		switch r["code"] {
		case "MAHASISWA":
			mhs = r
		case "SUPER_ADMIN":
			super = r
		}
	}
	expect(t, admin.do("DELETE", "/api/v1/roles/"+mhs["id"].(string), nil), http.StatusForbidden, "ROLE_BUILTIN")
	expect(t, admin.do("PATCH", "/api/v1/roles/"+super["id"].(string), map[string]any{"name": "X", "permissions": []string{}, "version": super["version"]}), http.StatusForbidden, "ROLE_BUILTIN")

	student := e.newClient()
	r := admin.do("POST", "/api/v1/students", map[string]any{"nim": "235314011", "fullName": "Eka", "studyProgramId": programID, "entryYear": 2023})
	temp := r.body["activation"].(map[string]any)["temporaryPassword"].(string)
	student.mustLogin("235314011", temp)
	expect(t, student.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": temp, "newPassword": "Kenanga2026"}), http.StatusNoContent, "")
	expect(t, student.do("GET", "/api/v1/me/student", nil), http.StatusOK, "")

	// Removing student:read_own from MAHASISWA applies immediately to every student.
	expect(t, admin.do("PATCH", "/api/v1/roles/"+mhs["id"].(string), map[string]any{
		"name": "Mahasiswa", "permissions": []string{}, "version": mhs["version"],
	}), http.StatusOK, "")
	expect(t, student.do("GET", "/api/v1/me/student", nil), http.StatusForbidden, "FORBIDDEN")
}
