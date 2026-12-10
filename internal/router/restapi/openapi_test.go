package restrouter_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/docs"
	"github.com/example/siakad-backend/internal/application"
	restrouter "github.com/example/siakad-backend/internal/router/restapi"
	"github.com/example/siakad-backend/pkg/clientip"
	"github.com/example/siakad-backend/pkg/config"
	"github.com/example/siakad-backend/pkg/logger"
)

func testDeps(t *testing.T) *application.Dependencies {
	t.Helper()
	cfg := &config.Config{}
	cfg.Sanitize()
	resolver, err := clientip.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &application.Dependencies{
		Cfg:            cfg,
		Log:            logger.NewNop(),
		ClientIP:       resolver,
		AppServiceList: &application.AppServiceList{},
	}
}

// TestOpenAPIMatchesRoutes keeps docs/openapi.json (the source of the frontend's generated types)
// in sync with the routes actually registered under /api/v1.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	router := restrouter.GetRouter(testDeps(t))

	routes := map[string]bool{}
	_ = chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(strings.ReplaceAll(route, "/*/", "/"), "/")
		if !strings.HasPrefix(route, "/api/v1/") || route == "/api/v1/swagger" {
			return nil
		}
		routes[strings.ToUpper(method)+" "+route] = true
		return nil
	})

	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(docs.OpenAPIJSON, &spec); err != nil {
		t.Fatalf("docs/openapi.json is not valid JSON: %v", err)
	}
	documented := map[string]bool{}
	for path, ops := range spec.Paths {
		for method := range ops {
			switch method {
			case "get", "post", "put", "patch", "delete":
				documented[strings.ToUpper(method)+" "+path] = true
			}
		}
	}

	var missing, stale []string
	for r := range routes {
		if !documented[r] {
			missing = append(missing, r)
		}
	}
	for d := range documented {
		if !routes[d] {
			stale = append(stale, d)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("routes missing from docs/openapi.json:\n  %s", strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("documented operations without a route:\n  %s", strings.Join(stale, "\n  "))
	}
	if len(routes) < 20 {
		t.Fatalf("expected at least 20 API routes, found %d", len(routes))
	}
}

func TestDocsAndProtectedRoutes(t *testing.T) {
	router := restrouter.GetRouter(testDeps(t))
	for path, want := range map[string]int{
		"/v3/api-docs":           http.StatusOK,
		"/swagger-ui.html":       http.StatusOK,
		"/api/v1/service-status": http.StatusOK,
		"/api/v1/me":             http.StatusUnauthorized,
		"/api/v1/users":          http.StatusUnauthorized,
		"/api/v1/roles":          http.StatusUnauthorized,
		"/api/v1/permissions":    http.StatusUnauthorized,
		"/api/v1/does-not-exist": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s: got %d, want %d (%s)", path, rec.Code, want, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("API responses must not be cached, got Cache-Control=%q", got)
	}
	if !strings.Contains(rec.Body.String(), `"code":"UNAUTHORIZED"`) {
		t.Errorf("expected RFC 7807 body with code, got %s", rec.Body.String())
	}
}
