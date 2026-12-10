// Package pagination implements the list convention of dokumen 06, 6.4:
// `?page=0&size=20&sort=field,asc&q=...` → `{items, page, size, totalItems, totalPages}`.
package pagination

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/example/siakad-backend/pkg/apperror"
)

const (
	DefaultSize = 20
	MaxSize     = 100
)

// Params are validated list parameters. SortColumn is a trusted SQL expression taken from the
// caller's whitelist, never from user input.
type Params struct {
	Page       int
	Size       int
	SortColumn string
	SortDesc   bool
	Q          string
}

// Offset returns the SQL OFFSET for the page.
func (p Params) Offset() int { return p.Page * p.Size }

// OrderBy returns "column ASC|DESC".
func (p Params) OrderBy() string {
	if p.SortDesc {
		return p.SortColumn + " DESC"
	}
	return p.SortColumn + " ASC"
}

// Parse reads page/size/sort/q. sortable maps API field names to SQL columns; defaultSort uses the
// API form ("fullName,asc").
func Parse(values url.Values, sortable map[string]string, defaultSort string) (Params, error) {
	p := Params{Page: 0, Size: DefaultSize, Q: strings.TrimSpace(values.Get("q"))}

	if raw := values.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return p, apperror.FieldInvalid("page", "Nomor halaman tidak valid.")
		}
		p.Page = n
	}
	if raw := values.Get("size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return p, apperror.FieldInvalid("size", "Ukuran halaman tidak valid.")
		}
		p.Size = min(n, MaxSize)
	}
	if len([]rune(p.Q)) > 100 {
		return p, apperror.FieldInvalid("q", "Kata kunci pencarian maksimal 100 karakter.")
	}

	sort := values.Get("sort")
	if sort == "" {
		sort = defaultSort
	}
	field, dir, _ := strings.Cut(sort, ",")
	column, ok := sortable[field]
	if !ok {
		return p, apperror.FieldInvalid("sort", "Kolom pengurutan tidak didukung.")
	}
	switch strings.ToLower(dir) {
	case "", "asc":
	case "desc":
		p.SortDesc = true
	default:
		return p, apperror.FieldInvalid("sort", "Arah pengurutan harus asc atau desc.")
	}
	p.SortColumn = column
	return p, nil
}

// Page is the standard list response.
type Page[T any] struct {
	Items      []T   `json:"items"`
	Page       int   `json:"page"`
	Size       int   `json:"size"`
	TotalItems int64 `json:"totalItems"`
	TotalPages int   `json:"totalPages"`
}

// NewPage builds a Page, never returning a nil Items slice.
func NewPage[T any](items []T, p Params, total int64) Page[T] {
	if items == nil {
		items = []T{}
	}
	pages := 0
	if total > 0 {
		pages = int((total + int64(p.Size) - 1) / int64(p.Size))
	}
	return Page[T]{Items: items, Page: p.Page, Size: p.Size, TotalItems: total, TotalPages: pages}
}

// EscapeLike escapes %, _ and \ for a LIKE pattern.
func EscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

type Query struct {
	Page int    `query:"page" minimum:"0" default:"0"`
	Size int    `query:"size" minimum:"1" maximum:"100" default:"20"`
	Sort string `query:"sort"`
	Q    string `query:"q" maxLength:"100" description:"Kata kunci pencarian"`
}
