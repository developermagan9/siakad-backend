package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func chdirTemp(t *testing.T, files map[string]string) {
	t.Helper()
	tmp := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	origWD, _ := os.Getwd()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
}

func TestGetLoadsProfileAndJDBCEnvOverrides(t *testing.T) {
	chdirTemp(t, map[string]string{
		"config.yaml": `
http:
  port: 8080
dbMySQL:
  host: localhost
  port: "3316"
  user: siakad_app
  pass: siakad_app_dev
  dbName: siakad
mail:
  enabled: false
`,
		"config-local.yaml": `
mail:
  enabled: true
auth:
  lockoutDuration: 20m
`,
	})

	t.Setenv("SIAKAD_PROFILE", "local")
	t.Setenv("DB_URL", "jdbc:mysql://db.internal:3307/siakad_prod?connectionTimeZone=UTC")
	t.Setenv("DB_POOL_SIZE", "25")
	t.Setenv("SERVER_PORT", "9090")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8,192.168.1.10")

	cfg, err := Get()
	if err != nil {
		t.Fatalf("Get() failed: %v", err)
	}
	if cfg.Http.Port != 9090 {
		t.Fatalf("expected port 9090, got %d", cfg.Http.Port)
	}
	if cfg.DbMySQL.Host != "db.internal" || cfg.DbMySQL.Port != "3307" || cfg.DbMySQL.DbName != "siakad_prod" {
		t.Fatalf("unexpected DB override: %+v", cfg.DbMySQL)
	}
	if cfg.DbMySQL.MaxOpenConns != 25 {
		t.Fatalf("expected pool size 25, got %d", cfg.DbMySQL.MaxOpenConns)
	}
	if !cfg.Mail.Enabled {
		t.Fatal("expected local profile to enable mail")
	}
	if cfg.Auth.LockoutDuration != 20*time.Minute || cfg.Auth.MaxFailedLogins != 5 {
		t.Fatalf("unexpected auth config: %+v", cfg.Auth)
	}
	if len(cfg.Http.TrustedProxies) != 2 {
		t.Fatalf("expected 2 trusted proxies, got %v", cfg.Http.TrustedProxies)
	}
}

func TestProductionRejectsDefaultJWTSecret(t *testing.T) {
	chdirTemp(t, map[string]string{"config.yaml": "general:\n  buildMode: prod\n"})
	t.Setenv("SIAKAD_PROFILE", "")

	_, err := Get()
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("expected JWT_SECRET error in prod, got %v", err)
	}

	t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
	if _, err := Get(); err != nil {
		t.Fatalf("expected strong secret to be accepted, got %v", err)
	}
}
