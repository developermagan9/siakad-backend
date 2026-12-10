package apidoc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi3"

	"github.com/example/siakad-backend/pkg/problem"
)

var collision = regexp.MustCompile(`Type\d+$`)

type Op struct {
	ID      string
	Summary string
	Access  Access
	Tag     string

	Query  any
	Req    any
	Resp   any
	Status int

	Sort      *SortDoc
	Errors    []int
	Security  []string
	SetCookie bool
}

type SortDoc struct {
	Default string
	Fields  map[string]string
}

func Sort(def string, fields map[string]string) *SortDoc {
	return &SortDoc{Default: def, Fields: fields}
}

type accessKind int

const (
	accessUnset accessKind = iota
	accessPublic
	accessLogin
	accessAll
	accessAny
)

type Access struct {
	kind  accessKind
	perms []string
}

func Public() Access { return Access{kind: accessPublic} }

func LoginOnly() Access { return Access{kind: accessLogin} }

func Perm(perms ...string) Access { return Access{kind: accessAll, perms: perms} }

func AnyPerm(perms ...string) Access { return Access{kind: accessAny, perms: perms} }

func (a Access) describe() string {
	switch a.kind {
	case accessAll:
		return "izin " + strings.Join(a.perms, " + ")
	case accessAny:
		return "salah satu izin: " + strings.Join(a.perms, ", ")
	case accessLogin:
		return "login"
	default:
		return "publik"
	}
}

type Info struct {
	Title, Version, Description string
	Tags                        []Tag
}

type Tag struct{ Name, Description string }

type Doc struct {
	reflector *openapi3.Reflector
	info      Info
	fixups    []func(spec map[string]any)
	ops       map[string]bool
	ids       map[string]bool

	once sync.Once
	json []byte
	err  error
}

var standardResponses = []struct {
	status      int
	name, descr string
}{
	{http.StatusBadRequest, "BadRequest", "Validasi gagal / permintaan tidak valid"},
	{http.StatusUnauthorized, "Unauthorized", "Belum login atau token tidak valid"},
	{http.StatusForbidden, "Forbidden", "Tidak memiliki izin, atau kata sandi sementara belum diganti"},
	{http.StatusNotFound, "NotFound", "Data tidak ditemukan"},
	{http.StatusConflict, "Conflict", "Konflik data (duplikat, versi berubah, atau masih dipakai)"},
	{http.StatusTooManyRequests, "TooManyRequests", "Terlalu banyak percobaan, coba lagi nanti"},
}

func New(info Info) *Doc {
	r := openapi3.NewReflector()
	r.Spec = &openapi3.Spec{Openapi: "3.0.3"}
	r.Spec.Info.WithTitle(info.Title).WithVersion(info.Version).WithDescription(info.Description)
	r.Spec.WithServers(openapi3.Server{URL: "/"})
	for _, t := range info.Tags {
		tag := openapi3.Tag{Name: t.Name}
		if t.Description != "" {
			tag.WithDescription(t.Description)
		}
		r.Spec.Tags = append(r.Spec.Tags, tag)
	}
	r.DefaultOptions = append(r.DefaultOptions,
		jsonschema.InterceptDefName(defName),
		jsonschema.InterceptProp(applyFieldRules),
		jsonschema.InterceptSchema(enumNotNull),
	)
	comps := r.SpecEns().ComponentsEns()
	comps.SecuritySchemesEns().
		WithMapOfSecuritySchemeOrRefValuesItem("bearerAuth", openapi3.SecuritySchemeOrRef{SecurityScheme: &openapi3.SecurityScheme{
			HTTPSecurityScheme: (&openapi3.HTTPSecurityScheme{}).WithScheme("bearer").WithBearerFormat("JWT"),
		}}).
		WithMapOfSecuritySchemeOrRefValuesItem("refreshCookie", openapi3.SecuritySchemeOrRef{SecurityScheme: &openapi3.SecurityScheme{
			APIKeySecurityScheme: (&openapi3.APIKeySecurityScheme{}).WithName("siakad_refresh_token").WithIn(openapi3.APIKeySecuritySchemeInCookie),
		}})
	return &Doc{reflector: r, info: info, ops: map[string]bool{}, ids: map[string]bool{}}
}

func (d *Doc) add(method, path, tag string, extraErrors []int, op Op) {
	key := method + " " + path
	if err := d.validate(key, op); err != nil {
		panic("apidoc: " + err.Error())
	}
	d.ops[key] = true
	d.ids[op.ID] = true

	oc, err := d.reflector.NewOperationContext(method, path)
	if err != nil {
		panic(fmt.Sprintf("apidoc: %s: %v", key, err))
	}
	oc.SetID(op.ID)
	oc.SetSummary(op.Summary)
	oc.SetDescription("Akses: " + op.Access.describe() + ".")
	if op.Tag != "" {
		tag = op.Tag
	}
	if tag != "" {
		oc.SetTags(tag)
	}

	if params := pathParams(path); params != nil {
		oc.AddReqStructure(params)
	}
	if op.Query != nil {
		oc.AddReqStructure(op.Query)
	}
	if op.Req != nil {
		oc.AddReqStructure(op.Req)
	}
	status := op.Status
	if status == 0 {
		status = http.StatusOK
		if op.Resp == nil {
			status = http.StatusNoContent
		}
	}
	oc.AddRespStructure(op.Resp, openapi.WithHTTPStatus(status))
	for _, code := range errorStatuses(path, op, extraErrors) {
		for _, sr := range standardResponses {
			if sr.status == code {
				oc.AddRespStructure(problem.ProblemDetail{}, openapi.WithHTTPStatus(code),
					openapi.WithContentType("application/problem+json"),
					openapi.WithReference("#/components/responses/"+sr.name))
			}
		}
	}
	if err := d.reflector.AddOperation(oc); err != nil {
		panic(fmt.Sprintf("apidoc: %s: %v", key, err))
	}

	security := op.Security
	if security == nil && op.Access.kind != accessPublic {
		security = []string{"bearerAuth"}
	}
	lower := strings.ToLower(method)
	d.fixups = append(d.fixups, func(spec map[string]any) {
		o := dig(spec, "paths", path, lower)
		if o == nil {
			return
		}
		if security != nil {
			list := make([]any, 0, len(security))
			for _, s := range security {
				if s == "" {
					list = append(list, map[string]any{})
				} else {
					list = append(list, map[string]any{s: []any{}})
				}
			}
			o["security"] = list
		}
		if op.Req != nil {
			if body := dig(o, "requestBody"); body != nil {
				body["required"] = true
			}
		}
		if op.Sort != nil {
			setSortParam(o, op.Sort)
		}
		if op.SetCookie {
			if resp := dig(o, "responses", fmt.Sprint(status)); resp != nil {
				resp["headers"] = map[string]any{"Set-Cookie": map[string]any{
					"description": "Refresh token (HttpOnly, path /api/v1/auth)",
					"schema":      map[string]any{"type": "string"},
				}}
			}
		}
	})
}

func (d *Doc) validate(key string, op Op) error {
	switch {
	case op.ID == "":
		return fmt.Errorf("%s: Op.ID is required", key)
	case d.ids[op.ID]:
		return fmt.Errorf("%s: duplicate operationId %q", key, op.ID)
	case d.ops[key]:
		return fmt.Errorf("%s: registered twice", key)
	case op.Access.kind == accessUnset:
		return fmt.Errorf("%s: Op.Access is required (Public, LoginOnly, Perm, AnyPerm)", key)
	case (op.Access.kind == accessAll || op.Access.kind == accessAny) && len(op.Access.perms) == 0:
		return fmt.Errorf("%s: Perm/AnyPerm needs at least one permission", key)
	}
	return nil
}

func errorStatuses(path string, op Op, extra []int) []int {
	set := map[int]bool{}
	if op.Access.kind != accessPublic {
		set[http.StatusUnauthorized] = true
	}
	if op.Access.kind == accessAll || op.Access.kind == accessAny {
		set[http.StatusForbidden] = true
	}
	if op.Req != nil || op.Query != nil {
		set[http.StatusBadRequest] = true
	}
	if strings.Contains(path, "{") {
		set[http.StatusNotFound] = true
	}
	for _, c := range append(extra, op.Errors...) {
		set[c] = true
	}
	out := make([]int, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Ints(out)
	return out
}

func pathParams(path string) any {
	var fields []reflect.StructField
	for i, part := range strings.Split(path, "/") {
		if !strings.HasPrefix(part, "{") {
			continue
		}
		name := strings.Trim(part, "{}")
		tag := fmt.Sprintf(`path:"%s"`, name)
		if name == "id" || strings.HasSuffix(name, "Id") {
			tag += ` format:"uuid"`
		}
		fields = append(fields, reflect.StructField{Name: fmt.Sprintf("P%d", i), Type: reflect.TypeOf(""), Tag: reflect.StructTag(tag)})
	}
	if fields == nil {
		return nil
	}
	return reflect.New(reflect.StructOf(fields)).Elem().Interface()
}

func setSortParam(o map[string]any, s *SortDoc) {
	params, _ := o["parameters"].([]any)
	fields := make([]string, 0, len(s.Fields))
	for f := range s.Fields {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, raw := range params {
		p, _ := raw.(map[string]any)
		if p["name"] == "sort" && p["in"] == "query" {
			p["description"] = "Field: " + strings.Join(fields, ", ") + " (format field,asc|desc)"
			if schema, ok := p["schema"].(map[string]any); ok && s.Default != "" {
				schema["default"] = s.Default
			}
		}
	}
}

func (d *Doc) JSON() ([]byte, error) {
	d.once.Do(func() {
		comps := d.reflector.SpecEns().ComponentsEns().ResponsesEns()
		for _, sr := range standardResponses {
			resp := openapi3.Response{Description: sr.descr}
			resp.WithContentItem("application/problem+json", openapi3.MediaType{
				Schema: &openapi3.SchemaOrRef{SchemaReference: &openapi3.SchemaReference{Ref: "#/components/schemas/ProblemDetail"}},
			})
			comps.WithMapOfResponseOrRefValuesItem(sr.name, openapi3.ResponseOrRef{Response: &resp})
		}
		raw, err := json.Marshal(d.reflector.Spec)
		if err != nil {
			d.err = err
			return
		}
		var spec map[string]any
		if err := json.Unmarshal(raw, &spec); err != nil {
			d.err = err
			return
		}
		if schemas := dig(spec, "components", "schemas"); schemas != nil {
			for name := range schemas {
				if collision.MatchString(name) {
					d.err = fmt.Errorf("schema name collision %q: give one of the types a SchemaName()", name)
					return
				}
			}
		}
		for _, f := range d.fixups {
			f(spec)
		}
		d.json, d.err = json.MarshalIndent(spec, "", "  ")
	})
	return d.json, d.err
}

func (d *Doc) Operations() map[string]bool { return d.ops }

func (d *Doc) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	body, err := d.JSON()
	if err != nil {
		http.Error(w, "openapi: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func dig(m map[string]any, keys ...string) map[string]any {
	cur := m
	for _, k := range keys {
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil
		}
		cur = next
	}
	return cur
}
