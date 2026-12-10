package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/example/siakad-backend/internal/application"
	restrouter "github.com/example/siakad-backend/internal/router/restapi"
	"github.com/example/siakad-backend/pkg/appinfo"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
)

var (
	Version    = "0.1.0-dev"
	Tag        = "v0.1.0"
	HashCommit = "local"
	BuildTime  = "development"
	AppName    = "siakad-backend"
	AppDesc    = "SIAKAD Universitas Sanata Dharma - Backend API"
)

// @title SIAKAD Backend REST API
// @version 0.1.0
// @description Backend API SIAKAD Universitas Sanata Dharma (Go modular monolith)
// @BasePath /api/v1
func main() {
	cfg, err := config.Get()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New(cfg.Log.Level, cfg.Log.Format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = log.Sync() }()

	os.Exit(runApp(cfg, log))
}

func runApp(cfg *config.Config, log *logger.Logger) int {
	appInfo := appinfo.AppInfo{
		Version:    Version,
		Tag:        Tag,
		HashCommit: HashCommit,
		BuildTime:  BuildTime,
		AppName:    AppName,
		AppDesc:    AppDesc,
	}

	svcID := uuid.NewString()
	deps, err := application.BuildDependencies(cfg, log, appInfo, svcID)
	if err != nil {
		log.Error("failed to initialize dependencies", zap.Error(err))
		return 1
	}
	defer deps.Close()

	hostname, _ := os.Hostname()
	log.Info("starting SIAKAD REST API service",
		zap.String("serviceId", deps.SvcID),
		zap.String("hostname", hostname),
		zap.String("version", Version),
		zap.String("tag", Tag),
		zap.String("buildMode", cfg.General.BuildMode),
	)

	router := restrouter.GetRouter(deps)
	_ = chi.Walk(router, func(method, route string, _ http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		log.Debug("registered route",
			zap.String("method", method),
			zap.String("route", route),
			zap.Int("middlewares", len(middlewares)),
		)
		return nil
	})

	addr := fmt.Sprintf("%s:%d", cfg.Http.Address, cfg.Http.Port)
	server := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  cfg.Http.ReadTimeout,
		WriteTimeout: cfg.Http.WriteTimeout,
	}

	log.Info("listening for HTTP requests", zap.String("address", addr))

	serverErrCh := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErrCh:
		if err != nil {
			log.Error("http server failed", zap.Error(err))
			return 1
		}
		return 0
	case <-sigCh:
		log.Info("graceful shutdown started", zap.Duration("timeout", cfg.Http.ShutdownTimeout))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Http.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("forced server shutdown", zap.Error(err))
		return 1
	}

	log.Info("gracefully shut down siakad-backend")
	return 0
}
