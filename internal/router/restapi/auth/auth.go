// Package auth exposes the public authentication endpoints under /api/v1/auth.
package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	authsvc "github.com/example/siakad-backend/internal/service/auth"
	"github.com/example/siakad-backend/pkg/apperror"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/jwtauth"
)

const (
	// RefreshCookieName holds the opaque refresh token. It is HttpOnly (JavaScript cannot read it)
	// and only sent to /api/v1/auth.
	RefreshCookieName = "siakad_refresh_token"
	refreshCookiePath = "/api/v1/auth"
)

// Service is the contract the handler needs from the auth service.
type Service interface {
	Login(ctx context.Context, req authdto.LoginRequest) (*authsvc.SessionResult, error)
	Refresh(ctx context.Context, rawRefresh string) (*authsvc.SessionResult, error)
	Logout(ctx context.Context, rawRefresh string, claims *jwtauth.Claims)
	ForgotPassword(ctx context.Context, identity string) (string, error)
	ResetPassword(ctx context.Context, req authdto.ResetPasswordRequest) error
}

type handler struct {
	svc          Service
	tokens       *jwtauth.JWTAuth
	secureCookie bool
}

func Routes(svc Service, tokens *jwtauth.JWTAuth, secureCookie bool) func(*apidoc.Router) {
	h := &handler{svc: svc, tokens: tokens, secureCookie: secureCookie}
	public := apidoc.Public()
	return func(r *apidoc.Router) {
		r.Post("/login", h.login, apidoc.Op{ID: "login", Summary: "Masuk dengan username (NIM/NIP) atau email", Access: public,
			Req: authdto.LoginRequest{}, Resp: authdto.AuthResponse{}, SetCookie: true,
			Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests}})
		r.Post("/refresh", h.refresh, apidoc.Op{ID: "refreshSession", Summary: "Perbarui access token dan putar refresh token", Access: public,
			Security: []string{"refreshCookie"}, Resp: authdto.AuthResponse{},
			Errors: []int{http.StatusUnauthorized, http.StatusConflict}})
		r.Post("/logout", h.logout, apidoc.Op{ID: "logout", Summary: "Keluar (mengakhiri sesi ini)", Access: public,
			Security: []string{"refreshCookie", "bearerAuth", ""}})
		r.Post("/password/forgot", h.forgotPassword, apidoc.Op{ID: "forgotPassword", Summary: "Minta tautan reset kata sandi lewat email", Access: public,
			Req: authdto.ForgotPasswordRequest{}, Resp: authdto.MessageResponse{}, Status: http.StatusAccepted, Errors: []int{http.StatusTooManyRequests}})
		r.Post("/password/reset", h.resetPassword, apidoc.Op{ID: "resetPassword", Summary: "Atur kata sandi baru memakai token dari email", Access: public,
			Req: authdto.ResetPasswordRequest{}, Resp: authdto.MessageResponse{}, Errors: []int{http.StatusTooManyRequests}})
	}
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	var req authdto.LoginRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	res, err := h.svc.Login(r.Context(), req)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	h.setRefreshCookie(w, r, res.RefreshToken, res.RefreshExpiresAt)
	httpx.WriteJSON(w, http.StatusOK, res.Response)
}

func (h *handler) refresh(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Refresh(r.Context(), readRefreshCookie(r))
	if err != nil {
		// A stale token (another tab refreshed first) must keep the browser's newer cookie.
		if !apperror.HasCode(err, "AUTH_REFRESH_STALE") {
			h.clearRefreshCookie(w, r)
		}
		httpx.Error(w, r, err)
		return
	}
	h.setRefreshCookie(w, r, res.RefreshToken, res.RefreshExpiresAt)
	httpx.WriteJSON(w, http.StatusOK, res.Response)
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	var claims *jwtauth.Claims
	if raw := jwtauth.BearerToken(r); raw != "" && h.tokens != nil {
		if c, err := h.tokens.VerifyToken(raw); err == nil {
			claims = c
		}
	}
	h.svc.Logout(r.Context(), readRefreshCookie(r), claims)
	h.clearRefreshCookie(w, r)
	httpx.NoContent(w)
}

func (h *handler) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var req authdto.ForgotPasswordRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	msg, err := h.svc.ForgotPassword(r.Context(), req.Identity)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, authdto.MessageResponse{Message: msg})
}

func (h *handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var req authdto.ResetPasswordRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.svc.ResetPassword(r.Context(), req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	h.clearRefreshCookie(w, r)
	httpx.WriteJSON(w, http.StatusOK, authdto.MessageResponse{
		Message: "Kata sandi berhasil diubah. Silakan masuk dengan kata sandi baru.",
	})
}

func (h *handler) setRefreshCookie(w http.ResponseWriter, r *http.Request, value string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    value,
		Path:     refreshCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.isSecure(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *handler) clearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    "",
		Path:     refreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.isSecure(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *handler) isSecure(r *http.Request) bool {
	return h.secureCookie || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func readRefreshCookie(r *http.Request) string {
	c, err := r.Cookie(RefreshCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}
