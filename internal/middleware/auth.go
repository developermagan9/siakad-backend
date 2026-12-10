package middleware

import (
	"context"
	"errors"
	"net/http"

	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/pkg/apperror"
	"github.com/example/siakad-backend/pkg/jwtauth"
	"github.com/example/siakad-backend/pkg/principal"
)

// PrincipalLoader loads the caller for a verified access token (implemented by the auth service).
type PrincipalLoader interface {
	LoadPrincipal(ctx context.Context, userID, sessionID string) (*principal.Principal, error)
}

// Authenticate requires a valid Bearer access token, then loads the principal from the database so a
// revoked session or disabled account is rejected immediately. Responds 401 otherwise.
func Authenticate(tokens *jwtauth.JWTAuth, loader PrincipalLoader) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := jwtauth.BearerToken(r)
			if raw == "" {
				httpx.Error(w, r, apperror.Unauthorized("UNAUTHORIZED", "Token autentikasi diperlukan."))
				return
			}
			claims, err := tokens.VerifyToken(raw)
			if err != nil {
				if errors.Is(err, jwtauth.ErrExpired) {
					httpx.Error(w, r, apperror.Unauthorized("TOKEN_EXPIRED", "Sesi Anda perlu diperbarui."))
					return
				}
				httpx.Error(w, r, apperror.Unauthorized("TOKEN_INVALID", "Token autentikasi tidak valid."))
				return
			}
			p, err := loader.LoadPrincipal(r.Context(), claims.UserID, claims.SessionID)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(principal.WithPrincipal(r.Context(), p)))
		})
	}
}

// RequirePasswordChanged blocks every endpoint except the ones registered before it (GET /me,
// POST /me/password) while the user still has to replace a temporary password.
func RequirePasswordChanged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := principal.From(r.Context()); p != nil && p.MustChangePassword {
			httpx.Error(w, r, apperror.Forbidden("PASSWORD_CHANGE_REQUIRED",
				"Anda harus mengganti kata sandi sementara sebelum melanjutkan."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePermission responds 403 unless the principal holds every permission. A super admin holds
// all permissions.
func RequirePermission(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := principal.From(r.Context())
			if p == nil {
				httpx.Error(w, r, apperror.Unauthorized("UNAUTHORIZED", "Token autentikasi diperlukan."))
				return
			}
			if !p.HasAll(perms) {
				httpx.Error(w, r, apperror.Forbidden("FORBIDDEN", "Anda tidak memiliki izin untuk tindakan ini."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAnyPermission responds 403 unless the principal holds at least one of perms (e.g. a list
// used as a dropdown by several modules).
func RequireAnyPermission(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := principal.From(r.Context())
			if p == nil {
				httpx.Error(w, r, apperror.Unauthorized("UNAUTHORIZED", "Token autentikasi diperlukan."))
				return
			}
			if !p.HasAny(perms) {
				httpx.Error(w, r, apperror.Forbidden("FORBIDDEN", "Anda tidak memiliki izin untuk tindakan ini."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
