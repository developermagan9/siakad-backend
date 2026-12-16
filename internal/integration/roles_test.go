package integration_test

import (
	"net/http"
	"testing"
)

func TestRoleManagement(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	perms := admin.do("GET", "/api/v1/permissions", nil)
	expect(t, perms, http.StatusOK, "")
	if len(perms.list) != e.permissionCount() {
		t.Fatalf("expected %d permissions: %s", e.permissionCount(), perms.raw)
	}

	list := admin.do("GET", "/api/v1/roles", nil)
	if len(list.list) != 3 {
		t.Fatalf("expected built-in SUPER_ADMIN, MAHASISWA, and DOSEN: %s", list.raw)
	}
	var super map[string]any
	for _, raw := range list.list {
		if r := raw.(map[string]any); r["code"] == "SUPER_ADMIN" {
			super = r
		}
	}
	if super["builtin"] != true || super["userCount"] != float64(1) {
		t.Fatalf("unexpected built-in role: %v", super)
	}

	bad := admin.do("POST", "/api/v1/roles", map[string]any{"code": "admin prodi", "name": "", "permissions": []string{}})
	if bad.fieldErr("code") == "" || bad.fieldErr("name") == "" {
		t.Fatalf("expected code and name errors: %s", bad.raw)
	}
	unknown := admin.do("POST", "/api/v1/roles", map[string]any{"code": "X1", "name": "X", "permissions": []string{"grade:write"}})
	if unknown.fieldErr("permissions") == "" {
		t.Fatalf("unknown permission must be rejected: %s", unknown.raw)
	}

	role := createRole(t, admin, "ADMIN_PRODI", "Admin Prodi", []string{"user:read", "user:read"})
	if p, _ := role["permissions"].([]any); len(p) != 1 || role["builtin"] != false {
		t.Fatalf("permissions must be de-duplicated: %v", role)
	}
	dup := admin.do("POST", "/api/v1/roles", map[string]any{"code": "ADMIN_PRODI", "name": "Lagi", "permissions": []string{}})
	expect(t, dup, http.StatusConflict, "ROLE_CODE_TAKEN")

	id := role["id"].(string)
	upd := admin.do("PATCH", "/api/v1/roles/"+id, map[string]any{
		"name": "Admin Program Studi", "description": "Kelola pengguna prodi",
		"permissions": []string{"user:read", "user:write"}, "version": role["version"],
	})
	expect(t, upd, http.StatusOK, "")
	if upd.body["name"] != "Admin Program Studi" || len(upd.body["permissions"].([]any)) != 2 {
		t.Fatalf("update not applied: %s", upd.raw)
	}
	expect(t, admin.do("PATCH", "/api/v1/roles/"+id, map[string]any{"name": "X", "permissions": []string{}, "version": role["version"]}), http.StatusConflict, "VERSION_CONFLICT")

	superID := super["id"].(string)
	expect(t, admin.do("PATCH", "/api/v1/roles/"+superID, map[string]any{"name": "X", "permissions": []string{}, "version": super["version"]}), http.StatusForbidden, "ROLE_BUILTIN")
	expect(t, admin.do("DELETE", "/api/v1/roles/"+superID, nil), http.StatusForbidden, "ROLE_BUILTIN")

	// A role in use cannot be deleted.
	user := createUser(t, admin, "prodi1", "Admin TI", "", "Sementara1", []string{id})
	inUse := admin.do("DELETE", "/api/v1/roles/"+id, nil)
	expect(t, inUse, http.StatusConflict, "ROLE_IN_USE")
	expect(t, admin.do("PUT", "/api/v1/users/"+user["id"].(string)+"/roles", map[string]any{"roleIds": []string{}}), http.StatusOK, "")
	expect(t, admin.do("DELETE", "/api/v1/roles/"+id, nil), http.StatusNoContent, "")
	expect(t, admin.do("GET", "/api/v1/roles/"+id, nil), http.StatusNotFound, "ROLE_NOT_FOUND")

	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE entity = 'role'"); n != 3 {
		t.Fatalf("expected ROLE_CREATED, ROLE_UPDATED, ROLE_DELETED audit rows, got %d", n)
	}
}

func TestRoleManagerCannotGrantPermissionsItLacks(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)

	manager := createRole(t, admin, "ROLE_MANAGER", "Pengelola Peran", []string{"role:read", "role:write"})
	createUser(t, admin, "rm1", "Pengelola", "", "Sementara1", []string{manager["id"].(string)})
	rm := loginFresh(t, e, "rm1", "Sementara1", "Pengelola2026")

	expect(t, rm.do("POST", "/api/v1/roles", map[string]any{"code": "SNEAKY", "name": "Sneaky", "permissions": []string{"user:write"}}), http.StatusForbidden, "PERMISSION_GRANT_FORBIDDEN")
	ok := rm.do("POST", "/api/v1/roles", map[string]any{"code": "READER", "name": "Pembaca", "permissions": []string{"role:read"}})
	expect(t, ok, http.StatusCreated, "")
	// Editing its own role to add user:* is refused too.
	expect(t, rm.do("PATCH", "/api/v1/roles/"+manager["id"].(string), map[string]any{
		"name": "Pengelola Peran", "permissions": []string{"role:read", "role:write", "user:write"}, "version": manager["version"],
	}), http.StatusForbidden, "PERMISSION_GRANT_FORBIDDEN")
	expect(t, rm.do("GET", "/api/v1/users", nil), http.StatusForbidden, "FORBIDDEN")
}
