// Package apperror defines the single error type that services return for expected failures
// (validation, not found, conflict, forbidden, ...). The HTTP layer converts it to an RFC 7807
// response; any other error is treated as an unexpected 500 and logged.
package apperror

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/example/siakad-backend/pkg/problem"
)

// Error is an expected, user-facing failure with a stable machine-readable Code.
type Error struct {
	Status int
	Code   string
	Title  string
	Detail string
	Fields []problem.FieldError
	cause  error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Detail, e.cause)
	}
	return e.Code + ": " + e.Detail
}

func (e *Error) Unwrap() error { return e.cause }

// Problem converts the error into an RFC 7807 problem body.
func (e *Error) Problem() problem.ProblemDetail {
	p := problem.Of(e.Status, e.Code, e.Title, e.Detail)
	p.Errors = e.Fields
	return p
}

// WithCause attaches an underlying error for logging without exposing it to clients.
func (e *Error) WithCause(err error) *Error {
	cp := *e
	cp.cause = err
	return &cp
}

// WithField attaches a field-level validation message (mapped to form fields by the frontend).
func (e *Error) WithField(field, message string) *Error {
	cp := *e
	cp.Fields = append(append([]problem.FieldError{}, e.Fields...), problem.FieldError{Field: field, Message: message})
	return &cp
}

// New builds an Error with an explicit status.
func New(status int, code, title, detail string) *Error {
	return &Error{Status: status, Code: code, Title: title, Detail: detail}
}

// As returns the *Error inside err, if any.
func As(err error) (*Error, bool) {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

// HasCode reports whether err is an *Error with the given code.
func HasCode(err error, code string) bool {
	appErr, ok := As(err)
	return ok && appErr.Code == code
}

func BadRequest(code, detail string) *Error {
	return New(http.StatusBadRequest, code, "Permintaan tidak valid", detail)
}

// Validation is a 400 with per-field messages.
func Validation(fields []problem.FieldError) *Error {
	return &Error{
		Status: http.StatusBadRequest,
		Code:   "VALIDATION_ERROR",
		Title:  "Validasi gagal",
		Detail: "Periksa kembali isian Anda.",
		Fields: fields,
	}
}

// FieldInvalid is a 400 validation error for a single field.
func FieldInvalid(field, message string) *Error {
	return Validation([]problem.FieldError{{Field: field, Message: message}})
}

func Unauthorized(code, detail string) *Error {
	return New(http.StatusUnauthorized, code, "Tidak terautentikasi", detail)
}

func Forbidden(code, detail string) *Error {
	return New(http.StatusForbidden, code, "Akses ditolak", detail)
}

func NotFound(code, detail string) *Error {
	return New(http.StatusNotFound, code, "Data tidak ditemukan", detail)
}

func Conflict(code, detail string) *Error {
	return New(http.StatusConflict, code, "Konflik data", detail)
}

func TooManyRequests(code, detail string) *Error {
	return New(http.StatusTooManyRequests, code, "Terlalu banyak permintaan", detail)
}

// VersionConflict is the standard optimistic-locking failure (dokumen 06, 6.1).
func VersionConflict() *Error {
	return Conflict("VERSION_CONFLICT", "Data sudah diubah oleh pengguna lain. Muat ulang halaman lalu coba lagi.")
}
