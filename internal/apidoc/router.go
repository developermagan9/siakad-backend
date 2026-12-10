package apidoc

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/example/siakad-backend/internal/middleware"
)

type Router struct {
	chi    chi.Router
	doc    *Doc
	prefix string
	tag    string
	errors []int
}

func NewRouter(r chi.Router, doc *Doc, prefix string) *Router {
	return &Router{chi: r, doc: doc, prefix: strings.TrimSuffix(prefix, "/")}
}

func (r *Router) Chi() chi.Router { return r.chi }

func (r *Router) Use(mw ...func(http.Handler) http.Handler) { r.chi.Use(mw...) }

func (r *Router) DocErrors(statuses ...int) { r.errors = append(r.errors, statuses...) }

func (r *Router) Group(fn func(*Router)) {
	r.chi.Group(func(c chi.Router) {
		fn(&Router{chi: c, doc: r.doc, prefix: r.prefix, tag: r.tag, errors: append([]int(nil), r.errors...)})
	})
}

func (r *Router) Route(pattern, tag string, fn func(*Router)) {
	r.chi.Route(pattern, func(c chi.Router) {
		fn(&Router{chi: c, doc: r.doc, prefix: r.prefix + pattern, tag: tag, errors: append([]int(nil), r.errors...)})
	})
}

func (r *Router) Get(pattern string, h http.HandlerFunc, op Op) {
	r.handle(http.MethodGet, pattern, h, op)
}
func (r *Router) Post(pattern string, h http.HandlerFunc, op Op) {
	r.handle(http.MethodPost, pattern, h, op)
}
func (r *Router) Put(pattern string, h http.HandlerFunc, op Op) {
	r.handle(http.MethodPut, pattern, h, op)
}
func (r *Router) Patch(pattern string, h http.HandlerFunc, op Op) {
	r.handle(http.MethodPatch, pattern, h, op)
}
func (r *Router) Delete(pattern string, h http.HandlerFunc, op Op) {
	r.handle(http.MethodDelete, pattern, h, op)
}

func (r *Router) handle(method, pattern string, h http.HandlerFunc, op Op) {
	path := strings.TrimSuffix(r.prefix+pattern, "/")
	r.doc.add(method, path, r.tag, r.errors, op)

	var handler http.Handler = h
	switch op.Access.kind {
	case accessAll:
		handler = middleware.RequirePermission(op.Access.perms...)(handler)
	case accessAny:
		handler = middleware.RequireAnyPermission(op.Access.perms...)(handler)
	}
	r.chi.Method(method, pattern, handler)
}
