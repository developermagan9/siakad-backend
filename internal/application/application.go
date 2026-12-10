package application

import (
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"

	"github.com/example/siakad-backend/internal/storage"
	"github.com/example/siakad-backend/pkg/appinfo"
	"github.com/example/siakad-backend/pkg/clientip"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/jwtauth"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/mailer"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/ratelimit"
	"github.com/example/siakad-backend/pkg/redis"
)

// Dependencies holds shared infrastructure primitives and wired services for the application,
// following the composition-root pattern in his-backend/internal/application.
type Dependencies struct {
	SvcID          string
	Cfg            *config.Config
	Db             *sqlx.DB
	Log            *logger.Logger
	TokenAuth      *jwtauth.JWTAuth
	RedisSvc       *redis.Service
	ClientIP       *clientip.Resolver
	AppInfo        appinfo.AppInfo
	Storage        *mysqldb.Storage
	TimeLocation   *time.Location
	AppServiceList *AppServiceList
}

// BuildDependencies initializes infrastructure connections, storage, and domain services.
func BuildDependencies(cfg *config.Config, log *logger.Logger, appInfo appinfo.AppInfo, svcID string) (*Dependencies, error) {
	db, err := storage.DbConnect(log, cfg.DbMySQL)
	if err != nil {
		return nil, err
	}
	deps, err := BuildDependenciesWithDB(cfg, log, appInfo, svcID, db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return deps, nil
}

// BuildDependenciesWithDB wires everything on top of an existing connection pool (used by the
// integration tests).
func BuildDependenciesWithDB(cfg *config.Config, log *logger.Logger, appInfo appinfo.AppInfo, svcID string, db *sqlx.DB) (*Dependencies, error) {
	location, err := time.LoadLocation(cfg.General.Timezone)
	if err != nil {
		return nil, err
	}
	storageDB := mysqldb.NewStorage(db, log, cfg.DbMySQL.Timeout, cfg.General.Timezone, location)

	jwtAuth, err := jwtauth.New(cfg.JwtAuth.Algorithm, cfg.JwtAuth.Secret)
	if err != nil {
		return nil, err
	}

	resolver, err := clientip.New(cfg.Http.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("http.trustedProxies: %w", err)
	}

	// Rate limits must be shared when more than one backend instance runs, so Redis is used when
	// enabled; otherwise counters live in this process only.
	var redisSvc *redis.Service
	var limiter ratelimit.Counter = ratelimit.NewMemory()
	if cfg.Redis.Enabled {
		redisSvc, err = redis.NewService(log, cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.Password, cfg.Redis.DB)
		if err != nil {
			log.Warn("redis unavailable at startup; rate limits fall back to in-process memory", zap.Error(err))
		} else {
			limiter = ratelimit.NewRedis(redisSvc.Client)
		}
	}

	appServiceList := NewAppServiceList(log)
	appServiceList.BuildAllServices(cfg, storageDB, ServiceInfra{
		TokenAuth: jwtAuth,
		Limiter:   limiter,
		Mailer:    mailer.New(cfg.Mail, log),
	})

	return &Dependencies{
		SvcID:          svcID,
		Cfg:            cfg,
		Db:             db,
		Log:            log,
		TokenAuth:      jwtAuth,
		RedisSvc:       redisSvc,
		ClientIP:       resolver,
		AppInfo:        appInfo,
		Storage:        storageDB,
		TimeLocation:   location,
		AppServiceList: appServiceList,
	}, nil
}

// Close waits for background work and releases database and cache connections.
func (d *Dependencies) Close() {
	if d == nil {
		return
	}
	if d.AppServiceList != nil && d.AppServiceList.AuthSvc != nil {
		d.AppServiceList.AuthSvc.Wait()
	}
	if d.RedisSvc != nil {
		if err := d.RedisSvc.Close(); err != nil && d.Log != nil {
			d.Log.Warn("failed to close redis connection", zap.Error(err))
		}
	}
	if d.Db != nil {
		if err := d.Db.Close(); err != nil && d.Log != nil {
			d.Log.Warn("failed to close database connection", zap.Error(err))
		}
	}
}
