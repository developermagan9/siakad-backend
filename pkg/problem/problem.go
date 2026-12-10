package problem

import (
	"net/http"
	"strings"
)

// TypeBase is the canonical base URI for SIAKAD RFC 7807 error types.
const TypeBase = "https://siakad.example/errors/"

// FieldError maps validation failures to specific request fields for frontend forms.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ProblemDetail represents RFC 7807 error responses expected by siakad-frontend.
type ProblemDetail struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Code     string       `json:"code"`
	TraceID  string       `json:"traceId,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
}

// Of constructs a standardized RFC 7807 ProblemDetail matching ApiProblems.of(...).
func Of(status int, code, title, detail string) ProblemDetail {
	slug := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(code)), "_", "-")
	if slug == "" {
		slug = "internal-error"
	}
	if title == "" {
		title = http.StatusText(status)
	}
	return ProblemDetail{
		Type:   TypeBase + slug,
		Title:  title,
		Status: status,
		Detail: detail,
		Code:   code,
	}
}
