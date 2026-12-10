// Package httpx holds the HTTP plumbing shared by middleware and route handlers: JSON responses,
// RFC 7807 errors, and request decoding/validation.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/example/siakad-backend/pkg/apperror"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/problem"
	"github.com/example/siakad-backend/pkg/reqctx"
	"github.com/example/siakad-backend/pkg/validator"
)

// MaxBodyBytes bounds JSON request bodies.
const MaxBodyBytes = 1 << 20

// WriteJSON writes payload as JSON (no envelope; matches the OpenAPI contract).
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// NoContent writes 204.
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// WriteProblem writes an RFC 7807 application/problem+json response with instance and traceId.
func WriteProblem(w http.ResponseWriter, r *http.Request, prob problem.ProblemDetail) {
	if prob.Instance == "" && r != nil {
		prob.Instance = r.URL.Path
	}
	if prob.TraceID == "" && r != nil {
		prob.TraceID = reqctx.TraceID(r.Context())
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(prob.Status)
	_ = json.NewEncoder(w).Encode(prob)
}

// Error writes err as a problem response. *apperror.Error keeps its status and code; anything else
// is logged and returned as a generic 500 so internal details never leak to clients.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	if appErr, ok := apperror.As(err); ok {
		if appErr.Status >= 500 {
			logger.FromContext(r.Context()).Error("request failed", zap.String("code", appErr.Code), zap.Error(err))
		}
		WriteProblem(w, r, appErr.Problem())
		return
	}
	logger.FromContext(r.Context()).Error("unexpected error", zap.Error(err))
	WriteProblem(w, r, problem.Of(
		http.StatusInternalServerError,
		"INTERNAL_ERROR",
		"Terjadi kesalahan server",
		"Terjadi kesalahan tak terduga. Sertakan kode referensi saat menghubungi dukungan.",
	))
}

// Bind decodes a JSON body into dst and validates its struct tags.
func Bind(w http.ResponseWriter, r *http.Request, dst any) error {
	if err := DecodeJSON(w, r, dst); err != nil {
		return err
	}
	if fields := validator.ValidateStruct(dst); len(fields) > 0 {
		return apperror.Validation(fields)
	}
	return nil
}

// DecodeJSON decodes exactly one JSON object, rejecting unknown fields and oversized bodies.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return apperror.New(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE",
			"Format tidak didukung", "Kirim data dalam format application/json.")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &maxErr):
			return apperror.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE",
				"Data terlalu besar", "Ukuran data melebihi batas yang diizinkan.")
		case errors.Is(err, io.EOF):
			return apperror.BadRequest("INVALID_JSON", "Body permintaan kosong.")
		case errors.As(err, &typeErr):
			return apperror.FieldInvalid(typeErr.Field, "Tipe data tidak sesuai.")
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
			return apperror.FieldInvalid(field, "Field tidak dikenal.")
		default:
			return apperror.BadRequest("INVALID_JSON", "Format JSON tidak valid.")
		}
	}
	if dec.More() {
		return apperror.BadRequest("INVALID_JSON", "Body harus berisi satu objek JSON.")
	}
	return nil
}

// Param returns a chi URL parameter.
func Param(r *http.Request, name string) string {
	return chi.URLParam(r, name)
}

// NotFound is the JSON 404 handler.
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteProblem(w, r, problem.Of(http.StatusNotFound, "NOT_FOUND",
		"Endpoint tidak ditemukan", "Resource yang diminta tidak tersedia."))
}

// MethodNotAllowed is the JSON 405 handler.
func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteProblem(w, r, problem.Of(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED",
		"Metode tidak diizinkan", fmt.Sprintf("Metode %s tidak didukung untuk endpoint ini.", r.Method)))
}
