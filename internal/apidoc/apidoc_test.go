package apidoc_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/pkg/pagination"
)

type Color string

func (Color) Enum() []any { return []any{"RED", "BLUE"} }

type Child struct {
	Name string `json:"name"`
}

type Thing struct {
	ID       string   `json:"id"`
	Color    Color    `json:"color"`
	Note     *string  `json:"note"`
	Tags     []string `json:"tags"`
	Child    *Child   `json:"child"`
	Optional string   `json:"optional,omitempty"`
}

type Detail struct {
	ID string `json:"id"`
}

func (Detail) SchemaName() string { return "ThingDetail" }

type CreateThingRequest struct {
	Code    string  `json:"code" validate:"required,unitcode"`
	Size    int     `json:"size" validate:"gte=1,lte=10"`
	Email   *string `json:"email" validate:"omitempty,email,max=254"`
	Color   Color   `json:"color" validate:"required"`
	Version *int64  `json:"version" validate:"required"`
}

type ListQuery struct {
	pagination.Query
	Color Color `query:"color"`
}

func build(t *testing.T, register func(r *apidoc.Router)) (map[string]any, chi.Router) {
	t.Helper()
	doc := apidoc.New(apidoc.Info{Title: "T", Version: "1"})
	mux := chi.NewRouter()
	register(apidoc.NewRouter(mux, doc, "/api/v1"))
	raw, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	return spec, mux
}

func schema(spec map[string]any, name string) map[string]any {
	return spec["components"].(map[string]any)["schemas"].(map[string]any)[name].(map[string]any)
}

func prop(s map[string]any, name string) map[string]any {
	return s["properties"].(map[string]any)[name].(map[string]any)
}

func required(s map[string]any) string {
	var out []string
	for _, r := range s["required"].([]any) {
		out = append(out, r.(string))
	}
	return strings.Join(out, ",")
}

func TestSchemaRules(t *testing.T) {
	noop := func(http.ResponseWriter, *http.Request) {}
	spec, _ := build(t, func(r *apidoc.Router) {
		r.Route("/things", "Things", func(r *apidoc.Router) {
			r.Get("/", noop, apidoc.Op{ID: "listThings", Summary: "x", Access: apidoc.Perm("thing:read"),
				Query: ListQuery{}, Resp: pagination.Page[Thing]{}, Sort: apidoc.Sort("name,asc", map[string]string{"name": "t.name"})})
			r.Post("/", noop, apidoc.Op{ID: "createThing", Summary: "x", Access: apidoc.Perm("thing:write"),
				Req: CreateThingRequest{}, Resp: Thing{}, Status: http.StatusCreated, Errors: []int{http.StatusConflict}})
			r.Get("/{id}", noop, apidoc.Op{ID: "getThing", Summary: "x", Access: apidoc.LoginOnly(), Resp: Detail{}})
		})
	})

	thing := schema(spec, "Thing")
	if got := required(thing); got != "id,color,note,tags,child" {
		t.Errorf("response required: %s", got)
	}
	if prop(thing, "tags")["nullable"] != nil || prop(thing, "note")["nullable"] != true {
		t.Errorf("slices must not be nullable, pointers must: %v", thing["properties"])
	}
	if child := prop(thing, "child"); child["nullable"] != true || child["allOf"] == nil {
		t.Errorf("optional struct pointer must be allOf+nullable: %v", child)
	}
	if prop(thing, "id")["format"] != "uuid" {
		t.Errorf("id must be uuid")
	}
	if _, ok := spec["components"].(map[string]any)["schemas"].(map[string]any)["ThingPage"]; !ok {
		t.Errorf("Page[Thing] must be named ThingPage")
	}
	if _, ok := spec["components"].(map[string]any)["schemas"].(map[string]any)["ThingDetail"]; !ok {
		t.Errorf("SchemaName() must name the schema")
	}
	if enum := schema(spec, "Color")["enum"]; len(enum.([]any)) != 2 {
		t.Errorf("Enum() must produce a named enum: %v", enum)
	}

	req := schema(spec, "CreateThingRequest")
	if got := required(req); got != "code,size,color,version" {
		t.Errorf("request required: %s", got)
	}
	if prop(req, "code")["pattern"] == nil || prop(req, "size")["minimum"] != float64(1) ||
		prop(req, "email")["format"] != "email" || prop(req, "email")["maxLength"] != float64(254) {
		t.Errorf("validate tags not translated: %v", req["properties"])
	}
	if prop(req, "version")["nullable"] != nil {
		t.Errorf("required pointer must not be nullable")
	}

	list := spec["paths"].(map[string]any)["/api/v1/things"].(map[string]any)["get"].(map[string]any)
	for _, raw := range list["parameters"].([]any) {
		p := raw.(map[string]any)
		if p["name"] == "sort" && p["schema"].(map[string]any)["default"] != "name,asc" {
			t.Errorf("sort default not documented: %v", p)
		}
		if p["required"] == true {
			t.Errorf("query parameter %v must be optional", p["name"])
		}
	}
	codes := func(method, path string) string {
		op := spec["paths"].(map[string]any)[path].(map[string]any)[method].(map[string]any)
		var out []string
		for c := range op["responses"].(map[string]any) {
			out = append(out, c)
		}
		return strings.Join(sortStrings(out), ",")
	}
	if got := codes("post", "/api/v1/things"); got != "201,400,401,403,409" {
		t.Errorf("create responses: %s", got)
	}
	if got := codes("get", "/api/v1/things/{id}"); got != "200,401,404" {
		t.Errorf("get responses: %s", got)
	}
}

func TestPermissionMiddlewareIsMounted(t *testing.T) {
	noop := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	_, mux := build(t, func(r *apidoc.Router) {
		r.Get("/open", noop, apidoc.Op{ID: "open", Summary: "x", Access: apidoc.Public()})
		r.Get("/closed", noop, apidoc.Op{ID: "closed", Summary: "x", Access: apidoc.Perm("thing:read")})
	})
	for path, want := range map[string]int{"/open": http.StatusOK, "/closed": http.StatusUnauthorized} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}

func TestOpMustDeclareAccess(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registering a route without Access must panic")
		}
	}()
	build(t, func(r *apidoc.Router) {
		r.Get("/x", func(http.ResponseWriter, *http.Request) {}, apidoc.Op{ID: "x", Summary: "x"})
	})
}

func sortStrings(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}
