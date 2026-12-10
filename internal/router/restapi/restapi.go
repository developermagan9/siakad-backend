package restrouter

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/example/siakad-backend/docs"
	"github.com/example/siakad-backend/internal/application"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/router/servicestatus"
)

func restAPIRoutes(deps *application.Dependencies) chi.Router {
	router := chi.NewRouter()
	if deps.Cfg.Http.WriteTimeout > 0 {
		router.Use(chimw.Timeout(deps.Cfg.Http.WriteTimeout))
	}

	if deps.Cfg.General.EnablePprof {
		router.Mount("/debug", chimw.Profiler())
	}

	// Health & OpenAPI routes at root (used by compose probes & siakad-frontend `pnpm gen:api`).
	router.Get("/health", servicestatus.HealthHandler(deps.Db))
	router.Get("/actuator/health", servicestatus.HealthHandler(deps.Db))
	router.Get("/actuator/info", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, deps.AppInfo)
	})
	prefix := fmt.Sprintf("/%s/%s", deps.Cfg.Http.EndpointPrefix, deps.Cfg.Http.EndpointVersion)
	v1, doc := buildVersionOne(deps, prefix)
	router.Method(http.MethodGet, "/v3/api-docs", doc)
	router.Get("/swagger-ui.html", docs.ServeSwaggerUI)
	router.Mount(prefix, v1)

	router.NotFound(httpx.NotFound)
	router.MethodNotAllowed(httpx.MethodNotAllowed)
	return router
}
