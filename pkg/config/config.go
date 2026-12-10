package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config represents the root configuration mirroring his-backend's YAML schema
// while supporting SIAKAD environment variable overrides.
type Config struct {
	General General `mapstructure:"general"`
	Log     Log     `mapstructure:"log"`
	Http    Http    `mapstructure:"http"`
	Cors    Cors    `mapstructure:"cors"`
	JwtAuth JwtAuth `mapstructure:"jwtAuth"`
	DbMySQL DbMySQL `mapstructure:"dbMySQL"`
	Redis   Redis   `mapstructure:"redis"`
	Auth    Auth    `mapstructure:"auth"`
	Mail    Mail    `mapstructure:"mail"`
}

type General struct {
	BuildMode   string `mapstructure:"buildMode"`
	EnablePprof bool   `mapstructure:"enablePprof"`
	Timezone    string `mapstructure:"timezone"`
}

type Log struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

type Http struct {
	Address         string        `mapstructure:"address"`
	Port            int           `mapstructure:"port"`
	ShutdownTimeout time.Duration `mapstructure:"shutdownTimeout"`
	ReadTimeout     time.Duration `mapstructure:"readTimeout"`
	WriteTimeout    time.Duration `mapstructure:"writeTimeout"`
	EndpointPrefix  string        `mapstructure:"endpointPrefix"`
	EndpointVersion string        `mapstructure:"endpointVersion"`
	// TrustedProxies are CIDRs/IPs of reverse proxies whose X-Forwarded-For header is honoured.
	TrustedProxies []string `mapstructure:"trustedProxies"`
}

type Cors struct {
	AllowedOrigins   []string `mapstructure:"allowedOrigins"`
	AllowedMethods   []string `mapstructure:"allowedMethods"`
	AllowedHeaders   []string `mapstructure:"allowedHeaders"`
	ExposedHeaders   []string `mapstructure:"exposedHeaders"`
	AllowCredentials bool     `mapstructure:"allowCredentials"`
	MaxAge           int      `mapstructure:"maxAge"`
	Debug            bool     `mapstructure:"debug"`
}

type JwtAuth struct {
	Secret              string `mapstructure:"jwtSecret"`
	Algorithm           string `mapstructure:"jwtAlgorithm"`
	ExpiredInSec        int    `mapstructure:"jwtExpiredInSec"`
	RefreshExpiredInSec int    `mapstructure:"jwtRefreshExpiredInSec"`
}

type DbMySQL struct {
	Host            string        `mapstructure:"host"`
	Port            string        `mapstructure:"port"`
	User            string        `mapstructure:"user"`
	Pass            string        `mapstructure:"pass"`
	DbName          string        `mapstructure:"dbName"`
	Timeout         time.Duration `mapstructure:"timeout"`
	MaxOpenConns    int           `mapstructure:"maxOpenConns"`
	MaxIdleConns    int           `mapstructure:"maxIdleConns"`
	ConnMaxLifetime time.Duration `mapstructure:"connMaxLifetime"`
	ConnMaxIdleTime time.Duration `mapstructure:"connMaxIdleTime"`
}

type Redis struct {
	Enabled  bool   `mapstructure:"enabled"`
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

// Auth configures sessions, lockout, and password reset.
type Auth struct {
	MaxFailedLogins   int           `mapstructure:"maxFailedLogins"`
	LockoutDuration   time.Duration `mapstructure:"lockoutDuration"`
	SessionMaxAge     time.Duration `mapstructure:"sessionMaxAge"`
	RefreshReuseGrace time.Duration `mapstructure:"refreshReuseGrace"`
	PasswordResetTTL  time.Duration `mapstructure:"passwordResetTtl"`
	// ActivationTTL is how long the "set your password" link for a new account stays valid.
	ActivationTTL time.Duration `mapstructure:"activationTtl"`
	// FrontendBaseURL is used to build links in emails (reset password).
	FrontendBaseURL string `mapstructure:"frontendBaseUrl"`
}

// Mail configures outgoing SMTP.
type Mail struct {
	Enabled  bool          `mapstructure:"enabled"`
	Host     string        `mapstructure:"host"`
	Port     int           `mapstructure:"port"`
	Username string        `mapstructure:"username"`
	Password string        `mapstructure:"password"`
	From     string        `mapstructure:"from"`
	StartTLS bool          `mapstructure:"startTls"`
	Timeout  time.Duration `mapstructure:"timeout"`
}

// Get loads config.yaml (plus optional profile config-<profile>.yaml) and applies env overrides.
func Get() (*Config, error) {
	v := viper.New()
	setDefaults(v)

	cfgPath := strings.TrimSpace(os.Getenv("SIAKAD_CONFIG"))
	if cfgPath != "" {
		v.SetConfigFile(cfgPath)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
		v.AddConfigPath("./config")
	}

	if err := v.ReadInConfig(); err != nil {
		if _, notFound := err.(viper.ConfigFileNotFoundError); !notFound && cfgPath != "" {
			return nil, fmt.Errorf("read config %q: %w", cfgPath, err)
		}
	}

	profile := firstNonEmpty(os.Getenv("SIAKAD_PROFILE"), os.Getenv("SPRING_PROFILES_ACTIVE"))
	if profile != "" && cfgPath == "" {
		pv := viper.New()
		pv.SetConfigName("config-" + profile)
		pv.SetConfigType("yaml")
		pv.AddConfigPath(".")
		pv.AddConfigPath("./config")
		if err := pv.ReadInConfig(); err == nil {
			if mergeErr := v.MergeConfigMap(pv.AllSettings()); mergeErr != nil {
				return nil, fmt.Errorf("merge profile config %q: %w", profile, mergeErr)
			}
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	if err := applyEnvOverrides(&cfg); err != nil {
		return nil, err
	}
	cfg.Sanitize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Sanitize applies safe defaults for pool limits, HTTP timeouts, and prefixes.
func (c *Config) Sanitize() {
	if c.General.Timezone == "" {
		c.General.Timezone = "Asia/Jakarta"
	}
	if c.General.BuildMode == "" {
		c.General.BuildMode = "local"
	}
	if c.Log.Level == "" {
		c.Log.Level = "INFO"
	}
	if c.Log.Format == "" {
		c.Log.Format = "json"
	}
	if c.Http.Address == "" {
		c.Http.Address = "0.0.0.0"
	}
	if c.Http.Port <= 0 {
		c.Http.Port = 8080
	}
	if c.Http.ShutdownTimeout <= 0 {
		c.Http.ShutdownTimeout = 10 * time.Second
	}
	if c.Http.ReadTimeout <= 0 {
		c.Http.ReadTimeout = 15 * time.Second
	}
	if c.Http.WriteTimeout <= 0 {
		c.Http.WriteTimeout = 30 * time.Second
	}
	if c.Http.EndpointPrefix == "" {
		c.Http.EndpointPrefix = "api"
	}
	if c.Http.EndpointVersion == "" {
		c.Http.EndpointVersion = "v1"
	}
	if c.JwtAuth.Algorithm == "" {
		c.JwtAuth.Algorithm = "HS256"
	}
	if c.JwtAuth.ExpiredInSec <= 0 {
		c.JwtAuth.ExpiredInSec = 900
	}
	if c.JwtAuth.RefreshExpiredInSec <= 0 {
		c.JwtAuth.RefreshExpiredInSec = 7 * 24 * 3600
	}
	if c.Auth.MaxFailedLogins <= 0 {
		c.Auth.MaxFailedLogins = 5
	}
	if c.Auth.LockoutDuration <= 0 {
		c.Auth.LockoutDuration = 15 * time.Minute
	}
	if c.Auth.SessionMaxAge <= 0 {
		c.Auth.SessionMaxAge = 30 * 24 * time.Hour
	}
	if c.Auth.RefreshReuseGrace < 0 {
		c.Auth.RefreshReuseGrace = 0
	}
	if c.Auth.PasswordResetTTL <= 0 {
		c.Auth.PasswordResetTTL = 30 * time.Minute
	}
	if c.Auth.ActivationTTL <= 0 {
		c.Auth.ActivationTTL = 7 * 24 * time.Hour
	}
	c.Auth.FrontendBaseURL = strings.TrimRight(strings.TrimSpace(c.Auth.FrontendBaseURL), "/")
	if c.Auth.FrontendBaseURL == "" {
		c.Auth.FrontendBaseURL = "http://localhost:5173"
	}
	if c.Mail.Port <= 0 {
		c.Mail.Port = 25
	}
	if c.Mail.Timeout <= 0 {
		c.Mail.Timeout = 10 * time.Second
	}
	c.DbMySQL.Sanitize()
}

// IsProduction reports whether the build mode is a deployed environment (staging included).
func (c *Config) IsProduction() bool {
	switch strings.ToLower(strings.TrimSpace(c.General.BuildMode)) {
	case "prod", "production", "staging":
		return true
	}
	return false
}

// Validate refuses insecure settings in deployed environments.
func (c *Config) Validate() error {
	if !c.IsProduction() {
		return nil
	}
	secret := strings.TrimSpace(c.JwtAuth.Secret)
	if len(secret) < 32 || secret == defaultJWTSecret || strings.HasPrefix(secret, "REPLACE_") {
		return fmt.Errorf("JWT_SECRET must be set to a random value of at least 32 characters in %s mode", c.General.BuildMode)
	}
	if strings.HasPrefix(c.DbMySQL.Pass, "REPLACE_") {
		return fmt.Errorf("DB_PASSWORD must be set in %s mode", c.General.BuildMode)
	}
	if c.Mail.Enabled && strings.HasPrefix(c.Mail.Password, "REPLACE_") {
		return fmt.Errorf("MAIL_PASSWORD must be set in %s mode", c.General.BuildMode)
	}
	return nil
}

const defaultJWTSecret = "dev-change-me-in-production"

// Sanitize applies bounded MySQL connection pool defaults.
func (d *DbMySQL) Sanitize() {
	if d.Host == "" {
		d.Host = "localhost"
	}
	if d.Port == "" {
		d.Port = "3316"
	}
	if d.User == "" {
		d.User = "siakad_app"
	}
	if d.DbName == "" {
		d.DbName = "siakad"
	}
	if d.Timeout <= 0 {
		d.Timeout = 30 * time.Second
	}
	if d.MaxOpenConns <= 0 {
		d.MaxOpenConns = 10
	}
	if d.MaxIdleConns <= 0 {
		d.MaxIdleConns = max(1, d.MaxOpenConns/2)
	}
	if d.ConnMaxLifetime <= 0 {
		d.ConnMaxLifetime = 5 * time.Minute
	}
	if d.ConnMaxIdleTime <= 0 {
		d.ConnMaxIdleTime = 1 * time.Minute
	}
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("general.buildMode", "local")
	v.SetDefault("general.timezone", "Asia/Jakarta")
	v.SetDefault("log.level", "INFO")
	v.SetDefault("log.format", "json")
	v.SetDefault("http.address", "0.0.0.0")
	v.SetDefault("http.port", 8080)
	v.SetDefault("http.shutdownTimeout", "10s")
	v.SetDefault("http.readTimeout", "15s")
	v.SetDefault("http.writeTimeout", "30s")
	v.SetDefault("http.endpointPrefix", "api")
	v.SetDefault("http.endpointVersion", "v1")
	v.SetDefault("http.trustedProxies", []string{"127.0.0.1/32", "::1/128"})
	v.SetDefault("cors.allowedOrigins", []string{"http://localhost:5173", "http://127.0.0.1:5173"})
	v.SetDefault("cors.allowedMethods", []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"})
	v.SetDefault("cors.allowedHeaders", []string{"Accept", "Authorization", "Content-Type", "Idempotency-Key", "X-Request-Id"})
	v.SetDefault("cors.exposedHeaders", []string{"ETag", "X-Request-Id"})
	v.SetDefault("cors.allowCredentials", true)
	v.SetDefault("cors.maxAge", 600)
	v.SetDefault("jwtAuth.jwtSecret", defaultJWTSecret)
	v.SetDefault("jwtAuth.jwtAlgorithm", "HS256")
	v.SetDefault("jwtAuth.jwtExpiredInSec", 900)
	v.SetDefault("jwtAuth.jwtRefreshExpiredInSec", 604800)
	v.SetDefault("dbMySQL.host", "localhost")
	v.SetDefault("dbMySQL.port", "3316")
	v.SetDefault("dbMySQL.user", "siakad_app")
	v.SetDefault("dbMySQL.pass", "siakad_app_dev")
	v.SetDefault("dbMySQL.dbName", "siakad")
	v.SetDefault("dbMySQL.timeout", "30s")
	v.SetDefault("dbMySQL.maxOpenConns", 10)
	v.SetDefault("dbMySQL.maxIdleConns", 5)
	v.SetDefault("dbMySQL.connMaxLifetime", "5m")
	v.SetDefault("dbMySQL.connMaxIdleTime", "1m")
	v.SetDefault("redis.host", "localhost")
	v.SetDefault("redis.port", 6389)
	v.SetDefault("auth.maxFailedLogins", 5)
	v.SetDefault("auth.lockoutDuration", "15m")
	v.SetDefault("auth.sessionMaxAge", "720h")
	v.SetDefault("auth.refreshReuseGrace", "10s")
	v.SetDefault("auth.passwordResetTtl", "30m")
	v.SetDefault("auth.activationTtl", "168h")
	v.SetDefault("auth.frontendBaseUrl", "http://localhost:5173")
	v.SetDefault("mail.port", 1035)
	v.SetDefault("mail.host", "localhost")
	v.SetDefault("mail.from", "SIAKAD Universitas Sanata Dharma <no-reply@siakad.local>")
	v.SetDefault("mail.timeout", "10s")
}

func applyEnvOverrides(cfg *Config) error {
	if rawPort := strings.TrimSpace(os.Getenv("SERVER_PORT")); rawPort != "" {
		port, err := strconv.Atoi(rawPort)
		if err != nil {
			return fmt.Errorf("invalid SERVER_PORT %q: %w", rawPort, err)
		}
		cfg.Http.Port = port
	}

	if rawDBURL := strings.TrimSpace(os.Getenv("DB_URL")); rawDBURL != "" {
		trimmed := strings.TrimPrefix(rawDBURL, "jdbc:")
		if strings.HasPrefix(trimmed, "mysql://") {
			u, err := url.Parse(trimmed)
			if err != nil {
				return fmt.Errorf("invalid DB_URL %q: %w", rawDBURL, err)
			}
			if h := u.Hostname(); h != "" {
				cfg.DbMySQL.Host = h
			}
			if p := u.Port(); p != "" {
				cfg.DbMySQL.Port = p
			}
			if db := strings.TrimPrefix(u.Path, "/"); db != "" {
				cfg.DbMySQL.DbName = db
			}
		}
	}

	if v := strings.TrimSpace(os.Getenv("DB_HOST")); v != "" {
		cfg.DbMySQL.Host = v
	}
	if v := strings.TrimSpace(os.Getenv("DB_PORT")); v != "" {
		cfg.DbMySQL.Port = v
	}
	if v := strings.TrimSpace(os.Getenv("DB_NAME")); v != "" {
		cfg.DbMySQL.DbName = v
	}
	if v := strings.TrimSpace(os.Getenv("DB_USER")); v != "" {
		cfg.DbMySQL.User = v
	}
	if v, ok := os.LookupEnv("DB_PASSWORD"); ok {
		cfg.DbMySQL.Pass = v
	}
	if v := strings.TrimSpace(os.Getenv("DB_POOL_SIZE")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid DB_POOL_SIZE %q: %w", v, err)
		}
		cfg.DbMySQL.MaxOpenConns = n
	}

	if v := strings.TrimSpace(os.Getenv("REDIS_HOST")); v != "" {
		cfg.Redis.Host = v
	}
	if v := strings.TrimSpace(os.Getenv("REDIS_PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid REDIS_PORT %q: %w", v, err)
		}
		cfg.Redis.Port = p
	}
	if v, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
		cfg.Redis.Password = v
	}

	if v := strings.TrimSpace(os.Getenv("REDIS_ENABLED")); v != "" {
		cfg.Redis.Enabled = v == "true" || v == "1"
	}
	if v := strings.TrimSpace(os.Getenv("JWT_SECRET")); v != "" {
		cfg.JwtAuth.Secret = v
	}
	if v := strings.TrimSpace(os.Getenv("FRONTEND_BASE_URL")); v != "" {
		cfg.Auth.FrontendBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); v != "" {
		cfg.Http.TrustedProxies = strings.Split(v, ",")
	}
	if v := strings.TrimSpace(os.Getenv("MAIL_ENABLED")); v != "" {
		cfg.Mail.Enabled = v == "true" || v == "1"
	}
	if v := strings.TrimSpace(os.Getenv("MAIL_HOST")); v != "" {
		cfg.Mail.Host = v
	}
	if v := strings.TrimSpace(os.Getenv("MAIL_PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid MAIL_PORT %q: %w", v, err)
		}
		cfg.Mail.Port = p
	}
	if v, ok := os.LookupEnv("MAIL_USERNAME"); ok {
		cfg.Mail.Username = v
	}
	if v, ok := os.LookupEnv("MAIL_PASSWORD"); ok {
		cfg.Mail.Password = v
	}
	if v := strings.TrimSpace(os.Getenv("MAIL_FROM")); v != "" {
		cfg.Mail.From = v
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, s := range vals {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}
