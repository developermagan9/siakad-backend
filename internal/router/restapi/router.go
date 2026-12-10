package restrouter

import (
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"github.com/example/siakad-backend/internal/application"
	"github.com/example/siakad-backend/internal/middleware"
)

// GetRouter builds the top-level chi router with request ID, client info, logging, panic recovery,
// security headers, CORS, and versioned REST routes, mirroring his-backend/internal/router/restapi/router.go.
func GetRouter(deps *application.Dependencies) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.ClientInfo(deps.ClientIP))
	r.Use(middleware.RequestLogger(deps.Log))
	r.Use(middleware.Recoverer(deps.Log))
	r.Use(middleware.SecurityHeaders)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   deps.Cfg.Cors.AllowedOrigins,
		AllowedMethods:   deps.Cfg.Cors.AllowedMethods,
		AllowedHeaders:   deps.Cfg.Cors.AllowedHeaders,
		ExposedHeaders:   deps.Cfg.Cors.ExposedHeaders,
		AllowCredentials: deps.Cfg.Cors.AllowCredentials,
		MaxAge:           deps.Cfg.Cors.MaxAge,
		Debug:            deps.Cfg.Cors.Debug,
	}))

	r.Mount("/", restAPIRoutes(deps))
	return r
}
