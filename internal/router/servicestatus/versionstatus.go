package servicestatus

import (
	"context"
	"net/http"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/appinfo"
	"github.com/example/siakad-backend/pkg/problem"
)

// StatusResponse reports application build metadata (matching his-backend/internal/router/servicestatus).
type StatusResponse struct {
	StatusCode int    `json:"status_code"`
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	HashCommit string `json:"hashCommit"`
	BuildTime  string `json:"buildTime"`
	AppName    string `json:"appName"`
	AppDesc    string `json:"appDesc"`
}

func (StatusResponse) SchemaName() string { return "ServiceStatus" }

// HealthResponse aligns with Spring Actuator health format for existing probes and monitoring.
type HealthResponse struct {
	Status     string            `json:"status"`
	Components map[string]string `json:"components,omitempty"`
}

// Handler mounts service-status routes under /api/v1/service-status.
func Route(info appinfo.AppInfo) func(*apidoc.Router) {
	return func(r *apidoc.Router) {
		r.Get("/service-status", func(w http.ResponseWriter, r *http.Request) {
			httpx.WriteJSON(w, http.StatusOK, StatusResponse{
				StatusCode: http.StatusOK,
				Version:    info.Version,
				Tag:        info.Tag,
				HashCommit: info.HashCommit,
				BuildTime:  info.BuildTime,
				AppName:    info.AppName,
				AppDesc:    info.AppDesc,
			})
		}, apidoc.Op{ID: "getServiceStatus", Summary: "Versi build layanan", Access: apidoc.Public(), Tag: "Status", Resp: StatusResponse{}})
	}
}

// HealthHandler serves /health and /actuator/health with a live MySQL ping check.
func HealthHandler(db *sqlx.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			httpx.WriteProblem(w, r, problem.Of(
				http.StatusServiceUnavailable,
				"DB_UNAVAILABLE",
				"Database tidak tersedia",
				"Koneksi database belum diinisialisasi.",
			))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, HealthResponse{
				Status:     "DOWN",
				Components: map[string]string{"db": "DOWN"},
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, HealthResponse{
			Status:     "UP",
			Components: map[string]string{"db": "UP"},
		})
	}
}
