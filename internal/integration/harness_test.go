// Package integration_test runs the real HTTP router against a real MySQL database (siakad_test,
// migrated by siakad-migrations). Enable with SIAKAD_INTEGRATION=1; see DEVELOPMENT.md "Tes integrasi".
package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/example/siakad-backend/internal/application"
	restrouter "github.com/example/siakad-backend/internal/router/restapi"
	"github.com/example/siakad-backend/pkg/appinfo"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/ratelimit"
)

const (
	superUser = "superadmin"
	superPass = "Siakad2026x"
)

// ---- clock & mailer --------------------------------------------------------------------------

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakeMailer struct {
	mu   sync.Mutex
	sent []mailer.Message
}

func (m *fakeMailer) Enabled() bool { return true }

func (m *fakeMailer) Send(_ context.Context, msg mailer.Message) error {
	m.mu.Lock()
	m.sent = append(m.sent, msg)
	m.mu.Unlock()
	return nil
}

func (m *fakeMailer) messages() []mailer.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mailer.Message(nil), m.sent...)
}

// ---- environment -----------------------------------------------------------------------------

type env struct {
	t     *testing.T
	srv   *httptest.Server
	deps  *application.Dependencies
	admin *sqlx.DB // migrator account: cleanup and assertions
	clock *clock
	mail  *fakeMailer
}

func dbConfig(user, pass string) config.DbMySQL {
	c := config.DbMySQL{
		Host:   envOr("SIAKAD_IT_DB_HOST", "127.0.0.1"),
		Port:   envOr("SIAKAD_IT_DB_PORT", "3316"),
		DbName: envOr("SIAKAD_IT_DB_NAME", "siakad_test"),
		User:   user,
		Pass:   pass,
	}
	c.Sanitize()
	return c
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if os.Getenv("SIAKAD_INTEGRATION") != "1" {
		t.Skip("set SIAKAD_INTEGRATION=1 to run integration tests against MySQL (siakad_test)")
	}
	appCfg := dbConfig(envOr("SIAKAD_IT_APP_USER", "siakad_app"), envOr("SIAKAD_IT_APP_PASS", "siakad_app_dev"))
	if !strings.HasSuffix(appCfg.DbName, "_test") {
		t.Fatalf("refusing to run against %q: database name must end with _test", appCfg.DbName)
	}
	log := logger.NewNop()
	db, err := mysqldb.DbConnect(log, appCfg)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	admin, err := sqlx.Open("mysql", mysqldb.DSN(dbConfig(
		envOr("SIAKAD_IT_ADMIN_USER", "siakad_migrator"), envOr("SIAKAD_IT_ADMIN_PASS", "migrator_dev"))))
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	resetDatabase(t, admin)

	cfg := &config.Config{}
	cfg.DbMySQL = appCfg
	cfg.JwtAuth.Secret = "integration-test-secret-integration-test-secret"
	cfg.Cors.AllowedOrigins = []string{"http://localhost:5173"}
	cfg.Http.TrustedProxies = []string{"127.0.0.1/32", "::1/128"}
	cfg.Auth.RefreshReuseGrace = 10 * time.Second
	cfg.Auth.FrontendBaseURL = "http://localhost:5173"
	cfg.Sanitize()

	deps, err := application.BuildDependenciesWithDB(cfg, log, appinfo.AppInfo{AppName: "it"}, "it", db)
	if err != nil {
		t.Fatalf("build deps: %v", err)
	}
	clk := &clock{now: time.Now().UTC()}
	mail := &fakeMailer{}
	limiter := ratelimit.NewMemory()
	limiter.SetClock(clk.Now)
	deps.AppServiceList.BuildAllServices(cfg, deps.Storage, application.ServiceInfra{
		TokenAuth: deps.TokenAuth, Limiter: limiter, Mailer: mail, Now: clk.Now,
	})
	srv := httptest.NewServer(restrouter.GetRouter(deps))
	t.Cleanup(func() {
		srv.Close()
		deps.Close()
	})
	return &env{t: t, srv: srv, deps: deps, admin: admin, clock: clk, mail: mail}
}

// resetDatabase empties every table except the seeded permissions and built-in roles. It uses the
// migrator account because TRUNCATE (unlike DELETE) bypasses the append-only audit_log trigger.
func resetDatabase(t *testing.T, admin *sqlx.DB) {
	t.Helper()
	ctx := context.Background()
	conn, err := admin.Conn(ctx)
	if err != nil {
		t.Fatalf("admin conn: %v", err)
	}
	defer conn.Close()
	stmts := []string{
		"SET FOREIGN_KEY_CHECKS = 0",
		"TRUNCATE TABLE audit_log",
		"TRUNCATE TABLE refresh_token",
		"TRUNCATE TABLE user_session",
		"TRUNCATE TABLE password_reset_token",
		"TRUNCATE TABLE student",
		"TRUNCATE TABLE lecturer",
		"TRUNCATE TABLE study_program",
		"TRUNCATE TABLE faculty",
		"TRUNCATE TABLE room",
		"TRUNCATE TABLE academic_term",
		"TRUNCATE TABLE user_role",
		"TRUNCATE TABLE app_user",
		"DELETE FROM role_permission WHERE role_id IN (SELECT id FROM role WHERE is_builtin = 0)",
		"DELETE FROM role WHERE is_builtin = 0",
		// Built-in MAHASISWA is editable; restore its seeded name, description, and permissions (V8).
		"UPDATE role SET name = 'Mahasiswa', description = 'Peran bawaan mahasiswa, diberikan otomatis saat data mahasiswa dibuat. Izinnya dapat disesuaikan Super Admin.', version = 0 WHERE code = 'MAHASISWA'",
		"DELETE FROM role_permission WHERE role_id = (SELECT id FROM role WHERE code = 'MAHASISWA')",
		"INSERT INTO role_permission (role_id, permission_code) SELECT id, 'student:read_own' FROM role WHERE code = 'MAHASISWA'",
		"SET FOREIGN_KEY_CHECKS = 1",
	}
	for _, s := range stmts {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			t.Fatalf("reset %q: %v", s, err)
		}
	}
}

// seedSuperAdmin creates the bootstrap Super Admin and clears the forced password change.
func (e *env) seedSuperAdmin() {
	e.t.Helper()
	email := "superadmin@siakad.test"
	if _, err := e.deps.AppServiceList.UserSvc.CreateSuperAdmin(context.Background(), superUser, "Super Admin", &email, superPass, false); err != nil {
		e.t.Fatalf("seed super admin: %v", err)
	}
	e.exec("UPDATE app_user SET must_change_password = 0 WHERE username = ?", superUser)
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.admin.Exec(query, args...); err != nil {
		e.t.Fatalf("exec %q: %v", query, err)
	}
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.admin.Get(&n, query, args...); err != nil && err != sql.ErrNoRows {
		e.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// ---- HTTP client -----------------------------------------------------------------------------

// client is one browser: it keeps its own cookie jar (refresh token) and access token.
type client struct {
	e     *env
	http  *http.Client
	token string
}

func (e *env) newClient() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}}
}

type resp struct {
	status  int
	body    map[string]any
	list    []any
	raw     []byte
	cookies []*http.Cookie
}

func (r resp) code() string {
	if r.body == nil {
		return ""
	}
	c, _ := r.body["code"].(string)
	return c
}

func (r resp) str(key string) string {
	v, _ := r.body[key].(string)
	return v
}

// fieldErr returns the message of a field error in an RFC 7807 body.
func (r resp) fieldErr(field string) string {
	errs, _ := r.body["errors"].([]any)
	for _, raw := range errs {
		fe, _ := raw.(map[string]any)
		if fe["field"] == field {
			msg, _ := fe["message"].(string)
			return msg
		}
	}
	return ""
}

func (c *client) do(method, path string, body any) resp {
	c.e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.e.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.e.srv.URL+path, reader)
	if err != nil {
		c.e.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{status: res.StatusCode, raw: raw, cookies: res.Cookies()}
	if len(raw) > 0 {
		if raw[0] == '[' {
			_ = json.Unmarshal(raw, &out.list)
		} else {
			_ = json.Unmarshal(raw, &out.body)
		}
	}
	return out
}

func (c *client) login(username, password string) resp {
	c.e.t.Helper()
	r := c.do("POST", "/api/v1/auth/login", map[string]any{"username": username, "password": password})
	if r.status == http.StatusOK {
		c.token = r.str("accessToken")
	}
	return r
}

func (c *client) mustLogin(username, password string) map[string]any {
	c.e.t.Helper()
	r := c.login(username, password)
	if r.status != http.StatusOK {
		c.e.t.Fatalf("login %s: %d %s", username, r.status, r.raw)
	}
	user, _ := r.body["user"].(map[string]any)
	return user
}

func (c *client) refresh() resp {
	c.e.t.Helper()
	r := c.do("POST", "/api/v1/auth/refresh", nil)
	if r.status == http.StatusOK {
		c.token = r.str("accessToken")
	}
	return r
}

// refreshCookie returns the refresh token currently stored in the jar.
func (c *client) refreshCookie() string {
	req, _ := http.NewRequest("POST", c.e.srv.URL+"/api/v1/auth/refresh", nil)
	for _, ck := range c.http.Jar.Cookies(req.URL) {
		if ck.Name == "siakad_refresh_token" {
			return ck.Value
		}
	}
	return ""
}

// refreshWith sends a refresh request with an explicit (possibly old) refresh token.
func (c *client) refreshWith(token string) resp {
	c.e.t.Helper()
	req, _ := http.NewRequest("POST", c.e.srv.URL+"/api/v1/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: "siakad_refresh_token", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatalf("refresh: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{status: res.StatusCode, raw: raw, cookies: res.Cookies()}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.status != status || (code != "" && r.code() != code) {
		t.Fatalf("expected %d %s, got %d %s: %s", status, code, r.status, r.code(), r.raw)
	}
}

// superAdminRoleID returns the ID of the built-in SUPER_ADMIN role.
func (e *env) superAdminRoleID() string { return e.roleID("SUPER_ADMIN") }

// roleID returns the ID of a role by code.
func (e *env) roleID(code string) string {
	e.t.Helper()
	var id string
	if err := e.admin.Get(&id, "SELECT BIN_TO_UUID(id) FROM role WHERE code = ?", code); err != nil {
		e.t.Fatalf("role %s: %v", code, err)
	}
	return id
}

// permissionCount is the number of registered permissions (a super admin holds all of them).
func (e *env) permissionCount() int {
	return e.count("SELECT COUNT(*) FROM permission")
}
