package integration_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLoginAndForcedPasswordChange(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	e.exec("UPDATE app_user SET must_change_password = 1 WHERE username = ?", superUser)

	c := e.newClient()
	expect(t, c.login(superUser, "wrong-pass1"), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
	expect(t, c.login("nobody", "wrong-pass1"), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")

	// Username lookup is case-insensitive.
	user := c.mustLogin("SuperAdmin", superPass)
	if user["mustChangePassword"] != true {
		t.Fatalf("expected mustChangePassword, got %v", user)
	}
	if perms, _ := user["permissions"].([]any); len(perms) != e.permissionCount() {
		t.Fatalf("super admin should hold every permission, got %v", perms)
	}
	if cookie := c.refreshCookie(); cookie == "" {
		t.Fatal("expected HttpOnly refresh cookie after login")
	}

	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusOK, "")
	expect(t, c.do("GET", "/api/v1/users", nil), http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED")
	expect(t, c.do("GET", "/api/v1/me/sessions", nil), http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED")

	r := c.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": "nope-123x", "newPassword": "NewPass2026"})
	expect(t, r, http.StatusBadRequest, "VALIDATION_ERROR")
	if r.fieldErr("currentPassword") == "" {
		t.Fatalf("expected currentPassword field error: %s", r.raw)
	}
	r = c.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": superPass, "newPassword": "superadmin99"})
	if r.fieldErr("newPassword") == "" {
		t.Fatalf("password containing the username must be rejected: %s", r.raw)
	}
	r = c.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": superPass, "newPassword": superPass})
	if r.fieldErr("newPassword") == "" {
		t.Fatalf("same password must be rejected: %s", r.raw)
	}
	expect(t, c.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": superPass, "newPassword": "NewPass2026"}), http.StatusNoContent, "")

	me := c.do("GET", "/api/v1/me", nil)
	if me.body["mustChangePassword"] != false {
		t.Fatalf("flag should be cleared: %s", me.raw)
	}
	expect(t, c.do("GET", "/api/v1/users", nil), http.StatusOK, "")
	if n := e.count("SELECT COUNT(*) FROM audit_log WHERE action = 'AUTH_PASSWORD_CHANGED'"); n != 1 {
		t.Fatalf("expected 1 AUTH_PASSWORD_CHANGED audit row, got %d", n)
	}
}

func TestLockoutAfterRepeatedFailures(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	admin := e.newClient()
	admin.mustLogin(superUser, superPass)
	createUser(t, admin, "budi", "Budi Santoso", "budi@siakad.test", "Rahasia123", nil)
	e.exec("UPDATE app_user SET must_change_password = 0 WHERE username = 'budi'")

	c := e.newClient()
	for i := 1; i <= 4; i++ {
		expect(t, c.login("budi", "salah-123x"), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
	}
	r := c.login("budi", "salah-123x")
	expect(t, r, http.StatusForbidden, "AUTH_ACCOUNT_LOCKED")
	if !strings.Contains(r.str("detail"), "15 menit") {
		t.Fatalf("lock message should mention the remaining time: %s", r.raw)
	}
	// Even the right password is refused while locked.
	expect(t, c.login("budi", "Rahasia123"), http.StatusForbidden, "AUTH_ACCOUNT_LOCKED")

	list := admin.do("GET", "/api/v1/users?status=LOCKED", nil)
	if items, _ := list.body["items"].([]any); len(items) != 1 {
		t.Fatalf("expected budi in LOCKED filter: %s", list.raw)
	}

	e.clock.Advance(16 * time.Minute)
	c.mustLogin("budi", "Rahasia123")

	// Lock again, then an administrator unlocks the account.
	for i := 1; i <= 5; i++ {
		c.login("budi", "salah-123x")
	}
	expect(t, c.login("budi", "Rahasia123"), http.StatusForbidden, "AUTH_ACCOUNT_LOCKED")
	budiID := userID(t, admin, "budi")
	u := admin.do("POST", "/api/v1/users/"+budiID+"/unlock", nil)
	expect(t, u, http.StatusOK, "")
	if u.body["locked"] != false {
		t.Fatalf("expected unlocked: %s", u.raw)
	}
	c.mustLogin("budi", "Rahasia123")
}

func TestLoginRateLimitPerIP(t *testing.T) {
	e := newEnv(t)
	c := e.newClient()
	for i := 0; i < 10; i++ {
		expect(t, c.login("ghost", "salah-123x"), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
	}
	expect(t, c.login("ghost", "salah-123x"), http.StatusTooManyRequests, "AUTH_RATE_LIMITED")
}

func TestRefreshRotationStaleAndReuse(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	c := e.newClient()
	c.mustLogin(superUser, superPass)
	tokenA := c.refreshCookie()

	expect(t, c.refresh(), http.StatusOK, "")
	tokenB := c.refreshCookie()
	if tokenB == "" || tokenB == tokenA {
		t.Fatal("refresh must rotate the cookie")
	}

	// Second tab still holding A within the grace window: 409, nothing revoked, cookie untouched.
	r := c.refreshWith(tokenA)
	expect(t, r, http.StatusConflict, "AUTH_REFRESH_STALE")
	for _, ck := range r.cookies {
		if ck.Name == "siakad_refresh_token" {
			t.Fatalf("stale refresh must not touch the cookie, got %+v", ck)
		}
	}
	expect(t, c.refresh(), http.StatusOK, "")
	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusOK, "")

	// Reuse after the grace window = theft: the whole session is revoked.
	e.clock.Advance(11 * time.Second)
	expect(t, c.refreshWith(tokenA), http.StatusUnauthorized, "AUTH_REFRESH_REUSED")
	expect(t, c.refresh(), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	if n := e.count("SELECT COUNT(*) FROM user_session WHERE revoke_reason = 'REUSE_DETECTED'"); n != 1 {
		t.Fatalf("expected session revoked for reuse, got %d", n)
	}
}

func TestSessionExpiresAfterMaxAge(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	c := e.newClient()
	c.mustLogin(superUser, superPass)
	e.clock.Advance(8 * 24 * time.Hour) // refresh token lifetime is 7 days
	expect(t, c.refresh(), http.StatusUnauthorized, "AUTH_SESSION_EXPIRED")
}

func TestTokensAreRequiredAndVerified(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	c := e.newClient()
	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "UNAUTHORIZED")
	c.token = "not-a-jwt"
	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "TOKEN_INVALID")
	expect(t, c.refresh(), http.StatusUnauthorized, "AUTH_REFRESH_MISSING")
	expect(t, c.refreshWith("forged-token"), http.StatusUnauthorized, "AUTH_REFRESH_INVALID")
}

func TestLogoutRevokesSession(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	c := e.newClient()
	c.mustLogin(superUser, superPass)
	expect(t, c.do("POST", "/api/v1/auth/logout", nil), http.StatusNoContent, "")
	expect(t, c.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, c.refresh(), http.StatusUnauthorized, "AUTH_REFRESH_MISSING")
	// Logging out twice is harmless.
	expect(t, c.do("POST", "/api/v1/auth/logout", nil), http.StatusNoContent, "")
}

func TestOwnSessionsManagement(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	laptop, phone, tablet := e.newClient(), e.newClient(), e.newClient()
	laptop.mustLogin(superUser, superPass)
	phone.mustLogin(superUser, superPass)
	tablet.mustLogin(superUser, superPass)

	r := laptop.do("GET", "/api/v1/me/sessions", nil)
	expect(t, r, http.StatusOK, "")
	if len(r.list) != 3 {
		t.Fatalf("expected 3 sessions, got %s", r.raw)
	}
	currents := 0
	var phoneOrTablet string
	for _, raw := range r.list {
		s := raw.(map[string]any)
		if s["current"] == true {
			currents++
		} else if phoneOrTablet == "" {
			phoneOrTablet = s["id"].(string)
		}
	}
	if currents != 1 {
		t.Fatalf("exactly one session must be current: %s", r.raw)
	}

	expect(t, laptop.do("DELETE", "/api/v1/me/sessions/"+phoneOrTablet, nil), http.StatusNoContent, "")
	expect(t, laptop.do("DELETE", "/api/v1/me/sessions/"+phoneOrTablet, nil), http.StatusNotFound, "SESSION_NOT_FOUND")

	rv := laptop.do("POST", "/api/v1/me/sessions/revoke-others", nil)
	expect(t, rv, http.StatusOK, "")
	if rv.body["revoked"] != float64(1) {
		t.Fatalf("expected 1 more session revoked: %s", rv.raw)
	}
	expect(t, phone.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, tablet.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, laptop.do("GET", "/api/v1/me", nil), http.StatusOK, "")
}

func TestChangePasswordEndsOtherSessions(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	a, b := e.newClient(), e.newClient()
	a.mustLogin(superUser, superPass)
	b.mustLogin(superUser, superPass)
	expect(t, a.do("POST", "/api/v1/me/password", map[string]any{"currentPassword": superPass, "newPassword": "Ganti2026"}), http.StatusNoContent, "")
	expect(t, a.do("GET", "/api/v1/me", nil), http.StatusOK, "")
	expect(t, b.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, b.login(superUser, superPass), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
	b.mustLogin(superUser, "Ganti2026")
}

func TestForgotAndResetPassword(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	old := e.newClient()
	old.mustLogin(superUser, superPass)

	anon := e.newClient()
	r := anon.do("POST", "/api/v1/auth/password/forgot", map[string]any{"identity": "superadmin@siakad.test"})
	expect(t, r, http.StatusAccepted, "")
	msg := r.str("message")
	unknown := anon.do("POST", "/api/v1/auth/password/forgot", map[string]any{"identity": "tidak-ada"})
	expect(t, unknown, http.StatusAccepted, "")
	if unknown.str("message") != msg {
		t.Fatal("responses must not reveal whether the account exists")
	}

	e.deps.AppServiceList.AuthSvc.Wait()
	sent := e.mail.messages()
	if len(sent) != 1 || sent[0].To != "superadmin@siakad.test" {
		t.Fatalf("expected exactly one reset email to the account, got %+v", sent)
	}
	token := resetToken(t, sent[0].Text)

	expect(t, anon.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": "bogus", "newPassword": "BaruSekali1"}), http.StatusBadRequest, "AUTH_RESET_TOKEN_INVALID")
	weak := anon.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": token, "newPassword": "pendek"})
	if weak.fieldErr("newPassword") == "" {
		t.Fatalf("weak password must be rejected: %s", weak.raw)
	}
	expect(t, anon.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": token, "newPassword": "BaruSekali1"}), http.StatusOK, "")
	expect(t, anon.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": token, "newPassword": "BaruSekali2"}), http.StatusBadRequest, "AUTH_RESET_TOKEN_INVALID")

	expect(t, old.do("GET", "/api/v1/me", nil), http.StatusUnauthorized, "AUTH_SESSION_REVOKED")
	expect(t, anon.login(superUser, superPass), http.StatusUnauthorized, "AUTH_INVALID_CREDENTIALS")
	anon.mustLogin(superUser, "BaruSekali1")
}

func TestResetTokenExpires(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	anon := e.newClient()
	expect(t, anon.do("POST", "/api/v1/auth/password/forgot", map[string]any{"identity": superUser}), http.StatusAccepted, "")
	e.deps.AppServiceList.AuthSvc.Wait()
	token := resetToken(t, e.mail.messages()[0].Text)
	e.clock.Advance(31 * time.Minute)
	expect(t, anon.do("POST", "/api/v1/auth/password/reset", map[string]any{"token": token, "newPassword": "BaruSekali1"}), http.StatusBadRequest, "AUTH_RESET_TOKEN_INVALID")
}

func TestRequestValidation(t *testing.T) {
	e := newEnv(t)
	e.seedSuperAdmin()
	c := e.newClient()
	r := c.do("POST", "/api/v1/auth/login", map[string]any{"username": "x", "password": "y", "extra": 1})
	expect(t, r, http.StatusBadRequest, "VALIDATION_ERROR")
	if r.fieldErr("extra") == "" {
		t.Fatalf("unknown fields must be reported: %s", r.raw)
	}
	r = c.do("POST", "/api/v1/auth/login", map[string]any{"username": "", "password": ""})
	if r.fieldErr("username") == "" || r.fieldErr("password") == "" {
		t.Fatalf("required fields must be reported: %s", r.raw)
	}
	c.mustLogin(superUser, superPass)
	expect(t, c.do("GET", "/api/v1/users?sort=password,asc", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	big := c.do("GET", "/api/v1/users?size=1000", nil)
	expect(t, big, http.StatusOK, "")
	if big.body["size"] != float64(100) {
		t.Fatalf("page size must be capped at 100: %s", big.raw)
	}
	expect(t, c.do("GET", "/api/v1/nope", nil), http.StatusNotFound, "NOT_FOUND")
}

// resetToken extracts the token from the reset link in an email body.
func resetToken(t *testing.T, text string) string {
	t.Helper()
	idx := strings.Index(text, "/reset-password?token=")
	if idx < 0 {
		t.Fatalf("no reset link in email: %s", text)
	}
	raw := strings.Fields(text[idx+len("/reset-password?token="):])[0]
	token, err := url.QueryUnescape(raw)
	if err != nil {
		t.Fatalf("unescape token: %v", err)
	}
	return token
}
