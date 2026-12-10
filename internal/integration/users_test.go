package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/example/siakad-backend/pkg/apperror"
	userdto "github.com/example/siakad-backend/pkg/dto/user"
	"github.com/example/siakad-backend/pkg/principal"
)

func createUser(t *testing.T, c *client, username, fullName, email, password string, roleIDs []string) map[string]any {
	t.Helper()
	if roleIDs == nil {
		roleIDs = []string{}
	}
	body := map[string]any{"username": username, "fullName": fullName, "password": password, "roleIds": roleIDs}
	if email != "" {
		body["email"] = email
	}
	r := c.do("POST", "/api/v1/users", body)
	expect(t, r, http.StatusCreated, "")
	return r.body
}

func createRole(t *testing.T, c *client, code, name string, perms []string) map[string]any {
	t.Helper()
	r := c.do("POST", "/api/v1/roles", map[string]any{"code": code, "name": name, "permissions": perms})
	expect(t, r, http.StatusCreated, "")
	return r.body
}

func userID(t *testing.T, c *client, username string) string {
	t.Helper()
	r := c.do("GET", "/api/v1/users?q="+username, nil)
	items, _ := r.body["items"].([]any)
	for _, raw := range items {
		u := raw.(map[string]any)
		if u["username"] == username {
			return u["id"].(string)
		}
	}
	t.Fatalf("user %s not found: %s", username, r.raw)
	return ""
}

// loginFresh logs a newly created user in and replaces the temporary password.
func loginFresh(t *testing.T, e *env, username, tempPass, newPass string) *client {
	t.Helper()
	c := e.newClient()
	user := c.mustLogin(username, tempPass)
	if user["mustChangePassword"] != true {
		t.Fatalf("new users must change their password: %v", user)
	}
	expect(t, c.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": tempPass, "newPassword": newPass}), http.StatusNoContent, "")
	return c
}

func TestUserCRUDAndValidation(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	op := createRole(t, admin, "OPERATOR", "Operator", []string{"user:read", "user:write"})
	created := createUser(t, admin, "235314001", "Ani Wijaya", "ani@siakad.test", "Sementara1", []string{op["id"].(string)})
	if created["mustChangePassword"] != true || created["status"] != "ACTIVE" {
		t.Fatalf("unexpected created user: %v", created)
	}
	if roles, _ := created["roles"].([]any); len(roles) != 1 {
		t.Fatalf("expected OPERATOR role: %v", created)
	}

	dup := admin.do("POST", "/api/v1/users", map[string]any{"username": "235314001", "fullName": "X", "password": "Sementara1", "roleIds": []string{}})
	expect(t, dup, http.StatusConflict, "USER_USERNAME_TAKEN")
	if dup.fieldErr("username") == "" {
		t.Fatalf("duplicate username must map to the field: %s", dup.raw)
	}
	dupEmail := admin.do("POST", "/api/v1/users", map[string]any{"username": "lain", "fullName": "X", "email": "ANI@siakad.test", "password": "Sementara1", "roleIds": []string{}})
	expect(t, dupEmail, http.StatusConflict, "USER_EMAIL_TAKEN")
	bad := admin.do("POST", "/api/v1/users", map[string]any{"username": "a b", "fullName": "", "email": "bukan-email", "password": "x", "roleIds": []string{"zzz"}})
	expect(t, bad, http.StatusBadRequest, "VALIDATION_ERROR")
	// The password policy runs after field validation (it needs a valid username).
	for _, f := range []string{"username", "fullName", "email", "roleIds[0]"} {
		if bad.fieldErr(f) == "" {
			t.Fatalf("expected field error for %s: %s", f, bad.raw)
		}
	}
	weak := admin.do("POST", "/api/v1/users", map[string]any{"username": "lemah", "fullName": "X", "password": "lemah123", "roleIds": []string{}})
	if weak.fieldErr("password") == "" {
		t.Fatalf("password containing username must be rejected: %s", weak.raw)
	}
	unknownRole := admin.do("POST", "/api/v1/users", map[string]any{"username": "rolex", "fullName": "X", "password": "Sementara1", "roleIds": []string{"01938a70-0000-7000-8100-0000000000ff"}})
	if unknownRole.fieldErr("roleIds") == "" {
		t.Fatalf("unknown role must be rejected: %s", unknownRole.raw)
	}

	createUser(t, admin, "budi", "Budi Santoso", "", "Sementara1", nil)
	createUser(t, admin, "citra", "Citra Lestari", "citra@siakad.test", "Sementara1", nil)

	// List: search, filters, sort, paging.
	all := admin.do("GET", "/api/v1/users?sort=username,asc&size=2", nil)
	expect(t, all, http.StatusOK, "")
	if all.body["totalItems"] != float64(4) || all.body["totalPages"] != float64(2) {
		t.Fatalf("unexpected paging: %s", all.raw)
	}
	first := all.body["items"].([]any)[0].(map[string]any)
	if first["username"] != "235314001" {
		t.Fatalf("sort by username failed: %s", all.raw)
	}
	search := admin.do("GET", "/api/v1/users?q=lestari", nil)
	if search.body["totalItems"] != float64(1) {
		t.Fatalf("search by name failed: %s", search.raw)
	}
	byRole := admin.do("GET", "/api/v1/users?roleId="+op["id"].(string), nil)
	if byRole.body["totalItems"] != float64(1) {
		t.Fatalf("filter by role failed: %s", byRole.raw)
	}
	// LIKE wildcards in the query are literal.
	if r := admin.do("GET", "/api/v1/users?q=%25", nil); r.body["totalItems"] != float64(0) {
		t.Fatalf("%% must not match everything: %s", r.raw)
	}

	// Update with optimistic locking.
	id := created["id"].(string)
	detail := admin.do("GET", "/api/v1/users/"+id, nil)
	version := detail.body["version"]
	upd := admin.do("PATCH", "/api/v1/users/"+id, map[string]any{"username": "235314001", "fullName": "Ani W.", "email": nil, "version": version})
	expect(t, upd, http.StatusOK, "")
	if upd.body["fullName"] != "Ani W." || upd.body["email"] != nil {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	expect(t, admin.do("PATCH", "/api/v1/users/"+id, map[string]any{"username": "235314001", "fullName": "Lagi", "version": version}), http.StatusConflict, "VERSION_CONFLICT")
	expect(t, admin.do("GET", "/api/v1/users/00000000-0000-0000-0000-000000000000", nil), http.StatusNotFound, "USER_NOT_FOUND")
	expect(t, admin.do("GET", "/api/v1/users/not-a-uuid", nil), http.StatusNotFound, "USER_NOT_FOUND")

	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE action IN ('USER_CREATED','USER_UPDATED')"); n != 4 {
		t.Fatalf("expected 3 USER_CREATED + 1 USER_UPDATED audit rows, got %d", n)
	}
}

func TestUserStatusPasswordAndSessions(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	u := createUser(t, admin, "dewi", "Dewi", "", "Sementara1", nil)
	id := u["id"].(string)
	dewi := loginFresh(t, e, "dewi", "Sementara1", "Mawar2026a")
	dewi2 := e.newClient()
	dewi2.mustLogin("dewi", "Mawar2026a")

	sessions := admin.do("GET", "/api/v1/users/"+id+"/sessions", nil)
	if len(sessions.list) != 2 {
		t.Fatalf("expected 2 sessions for dewi: %s", sessions.raw)
	}
	rv := admin.do("POST", "/api/v1/users/"+id+"/revoke-sessions", nil)
	if rv.body["revoked"] != float64(2) {
		t.Fatalf("expected 2 revoked: %s", rv.raw)
	}
	expect(t, dewi.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")

	// Admin reset: temporary password, must change, sessions ended.
	dewi.mustLogin("dewi", "Mawar2026a")
	expect(t, admin.do("POST", "/api/v1/users/"+id+"/reset-password", map[string]any{"newPassword": "pendek"}), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("POST", "/api/v1/users/"+id+"/reset-password", map[string]any{"newPassword": "Reset2026a"}), http.StatusNoContent, "")
	expect(t, dewi.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	loginFresh(t, e, "dewi", "Reset2026a", "Mawar2026b")

	// Disable: sessions end immediately and login is refused.
	dewi.mustLogin("dewi", "Mawar2026b")
	d := admin.do("PUT", "/api/v1/users/"+id+"/status", map[string]any{"status": "DISABLED"})
	expect(t, d, http.StatusOK, "")
	if d.body["status"] != "DISABLED" {
		t.Fatalf("not disabled: %s", d.raw)
	}
	expect(t, dewi.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, dewi.login("dewi", "Mawar2026b"), http.StatusForbidden, "AUTH_ACCOUNT_DISABLED")
	expect(t, admin.do("PUT", "/api/v1/users/"+id+"/status", map[string]any{"status": "BANNED"}), http.StatusBadRequest, "VALIDATION_ERROR")
	expect(t, admin.do("PUT", "/api/v1/users/"+id+"/status", map[string]any{"status": "ACTIVE"}), http.StatusOK, "")
	dewi.mustLogin("dewi", "Mawar2026b")

	// Self-protection for the acting administrator.
	selfID := userID(t, admin, superUser)
	expect(t, admin.do("PUT", "/api/v1/users/"+selfID+"/status", map[string]any{"status": "DISABLED"}), http.StatusForbidden, "USER_SELF_FORBIDDEN")
	expect(t, admin.do("PUT", "/api/v1/users/"+selfID+"/roles", map[string]any{"roleIds": []string{}}), http.StatusForbidden, "USER_SELF_FORBIDDEN")
	expect(t, admin.do("POST", "/api/v1/users/"+selfID+"/reset-password", map[string]any{"newPassword": "Reset2026a"}), http.StatusForbidden, "USER_SELF_FORBIDDEN")
	expect(t, admin.do("POST", "/api/v1/users/"+selfID+"/revoke-sessions", nil), http.StatusForbidden, "USER_SELF_FORBIDDEN")
}

func TestDelegatedAdminCannotEscalate(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	opRole := createRole(t, admin, "OPERATOR", "Operator Pengguna", []string{"user:read", "user:write"})
	viewer := createRole(t, admin, "VIEWER", "Peninjau Peran", []string{"role:read"})
	createUser(t, admin, "operator1", "Operator Satu", "", "Sementara1", []string{opRole["id"].(string)})
	op := loginFresh(t, e, "operator1", "Sementara1", "Operator2026")

	// Operator can manage users but not roles.
	expect(t, op.do("GET", "/api/v1/users", nil), http.StatusOK, "")
	expect(t, op.do("GET", "/api/v1/roles", nil), http.StatusForbidden, "FORBIDDEN")
	expect(t, op.do("GET", "/api/v1/permissions", nil), http.StatusForbidden, "FORBIDDEN")

	// It may create users with roles whose permissions it holds...
	plain := createUser(t, op, "plain1", "Pengguna Biasa", "", "Sementara1", []string{opRole["id"].(string)})
	// ...but not grant SUPER_ADMIN or a role with permissions it lacks.
	r := op.do("POST", "/api/v1/users", map[string]any{"username": "evil", "fullName": "Evil", "password": "Sementara1", "roleIds": []string{e.superAdminRoleID()}})
	expect(t, r, http.StatusForbidden, "ROLE_ASSIGN_FORBIDDEN")
	r = op.do("PUT", "/api/v1/users/"+plain["id"].(string)+"/roles", map[string]any{"roleIds": []string{viewer["id"].(string)}})
	expect(t, r, http.StatusForbidden, "ROLE_ASSIGN_FORBIDDEN")
	// Nor change its own roles, nor touch a Super Admin account.
	opID := userID(t, op, "operator1")
	expect(t, op.do("PUT", "/api/v1/users/"+opID+"/roles", map[string]any{"roleIds": []string{}}), http.StatusForbidden, "USER_SELF_FORBIDDEN")
	superID := userID(t, op, superUser)
	superDetail := op.do("GET", "/api/v1/users/"+superID, nil)
	expect(t, op.do("PATCH", "/api/v1/users/"+superID, map[string]any{"username": superUser, "fullName": "Hacked", "version": superDetail.body["version"]}), http.StatusForbidden, "USER_SUPER_ADMIN_PROTECTED")
	expect(t, op.do("PUT", "/api/v1/users/"+superID+"/status", map[string]any{"status": "DISABLED"}), http.StatusForbidden, "USER_SUPER_ADMIN_PROTECTED")
	expect(t, op.do("POST", "/api/v1/users/"+superID+"/reset-password", map[string]any{"newPassword": "Reset2026a"}), http.StatusForbidden, "USER_SUPER_ADMIN_PROTECTED")

	// Permission changes apply immediately, with the same access token.
	expect(t, admin.do("PATCH", "/api/v1/roles/"+opRole["id"].(string), map[string]any{
		"name": "Operator Pengguna", "permissions": []string{"user:read"}, "version": opRole["version"],
	}), http.StatusOK, "")
	expect(t, op.do("POST", "/api/v1/users", map[string]any{"username": "late", "fullName": "Late", "password": "Sementara1", "roleIds": []string{}}), http.StatusForbidden, "FORBIDDEN")
	expect(t, op.do("GET", "/api/v1/users", nil), http.StatusOK, "")
}

func TestLastActiveSuperAdminIsProtected(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	second := createUser(t, admin, "kepala", "Kepala BAA", "", "Sementara1", []string{e.superAdminRoleID()})

	// With two super admins, one may demote the other.
	expect(t, admin.do("PUT", "/api/v1/users/"+second["id"].(string)+"/roles", map[string]any{"roleIds": []string{}}), http.StatusOK, "")

	// An actor outside the table (e.g. a script) still cannot remove the last active super admin.
	ghost := &principal.Principal{UserID: "01938a70-0000-7000-8000-0000000000aa", SuperAdmin: true}
	superID := userID(t, admin, superUser)
	_, err := e.deps.AppServiceList.UserSvc.SetStatus(context.Background(), ghost, superID, userdto.SetStatusRequest{Status: "DISABLED"})
	if !apperror.HasCode(err, "LAST_SUPER_ADMIN") {
		t.Fatalf("expected LAST_SUPER_ADMIN, got %v", err)
	}
	_, err = e.deps.AppServiceList.UserSvc.SetRoles(context.Background(), ghost, superID, userdto.SetRolesRequest{RoleIDs: []string{}})
	if !apperror.HasCode(err, "LAST_SUPER_ADMIN") {
		t.Fatalf("expected LAST_SUPER_ADMIN, got %v", err)
	}
}
