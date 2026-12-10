package middleware

import (
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/clientip"
	"github.com/example/siakad-backend/pkg/logger"
	"github.com/example/siakad-backend/pkg/problem"
	"github.com/example/siakad-backend/pkg/reqctx"
)

const RequestIDHeader = "X-Request-Id"

// RequestID reads X-Request-Id from the incoming request (when it looks sane) or generates a UUID
// traceId, storing it in context and setting the X-Request-Id response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		if traceID == "" || len(traceID) > 64 || strings.ContainsAny(traceID, " \t\r\n") {
			traceID = uuid.NewString()
		}
		w.Header().Set(RequestIDHeader, traceID)
		next.ServeHTTP(w, r.WithContext(reqctx.WithTraceID(r.Context(), traceID)))
	})
}

// ClientInfo stores the real client IP (honouring X-Forwarded-For only from trusted proxies) and the
// user agent in the context for rate limiting and audit logs.
func ClientInfo(resolver *clientip.Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := reqctx.WithClientIP(r.Context(), resolver.FromRequest(r))
			ctx = reqctx.WithUserAgent(ctx, r.UserAgent())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequestLogger logs method, path, status, duration and traceId, and puts a request-scoped logger
// (with traceId) in the context.
func RequestLogger(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqLog := &logger.Logger{Logger: log.With(zap.String("traceId", reqctx.TraceID(r.Context())))}
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r.WithContext(logger.WithContext(r.Context(), reqLog)))
			reqLog.Info("http request",
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.Int("status", sw.status),
				zap.Duration("duration", time.Since(start)),
				zap.String("clientIp", reqctx.ClientIP(r.Context())),
			)
		})
	}
}

// Recoverer catches panics, logs stack traces, and responds with RFC 7807 JSON.
func Recoverer(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec)
					}
					log.Error("recovered from panic",
						zap.Any("panic", rec),
						zap.ByteString("stack", debug.Stack()),
						zap.String("traceId", reqctx.TraceID(r.Context())),
					)
					httpx.WriteProblem(w, r, problem.Of(
						http.StatusInternalServerError,
						"INTERNAL_SERVER_ERROR",
						"Kesalahan internal server",
						"Terjadi kesalahan tak terduga pada server.",
					))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets conservative headers for a JSON API. API responses are never cached because
// they contain personal data and tokens.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
