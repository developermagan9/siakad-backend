// Package me exposes the current user's account endpoints under /api/v1/me.
package me

import (
	"context"
	"net/http"

	"github.com/example/siakad-backend/internal/apidoc"
	"github.com/example/siakad-backend/internal/httpx"
	"github.com/example/siakad-backend/internal/middleware"
	authsvc "github.com/example/siakad-backend/internal/service/auth"
	"github.com/example/siakad-backend/pkg/apperror"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/principal"
)

// Service is the contract the handler needs from the auth service.
type Service interface {
	ChangePassword(ctx context.Context, p *principal.Principal, req authdto.ChangePasswordRequest) error
	ListSessions(ctx context.Context, userID, currentSessionID string) ([]authdto.SessionInfo, error)
	RevokeOwnSession(ctx context.Context, p *principal.Principal, sessionID string) error
	RevokeOtherOwnSessions(ctx context.Context, p *principal.Principal) (int64, error)
}

// Handler serves /me endpoints. Routes are registered in v1.go because they sit on both sides of
// the "must change password" gate.
type Handler struct {
	svc Service
}

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Get returns the current user with effective roles and permissions.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, authsvc.UserInfo(principal.From(r.Context())))
}

// ChangePassword changes the current user's password; other sessions are ended.
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req authdto.ChangePasswordRequest
	if err := httpx.Bind(w, r, &req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := h.svc.ChangePassword(r.Context(), principal.From(r.Context()), req); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// Sessions lists the current user's active sessions.
func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	p := principal.From(r.Context())
	sessions, err := h.svc.ListSessions(r.Context(), p.UserID, p.SessionID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sessions)
}

// RevokeSession ends one of the current user's sessions.
func (h *Handler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	id := httpx.Param(r, "sessionId")
	if !ids.Valid(id) {
		httpx.Error(w, r, apperror.NotFound("SESSION_NOT_FOUND", "Sesi tidak ditemukan atau sudah berakhir."))
		return
	}
	if err := h.svc.RevokeOwnSession(r.Context(), principal.From(r.Context()), id); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// RevokeOtherSessions ends every session except the current one.
func (h *Handler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.RevokeOtherOwnSessions(r.Context(), principal.From(r.Context()))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, authdto.RevokeResult{Revoked: n})
}

func Routes(h *Handler, extra ...func(*apidoc.Router)) func(*apidoc.Router) {
	return func(r *apidoc.Router) {
		r.Get("/", h.Get, apidoc.Op{ID: "getCurrentUser", Summary: "Pengguna saat ini beserta peran dan izin efektif", Access: apidoc.LoginOnly(), Resp: authdto.UserInfo{}})
		r.Post("/password", h.ChangePassword, apidoc.Op{ID: "changePassword", Summary: "Ganti kata sandi sendiri", Access: apidoc.LoginOnly(),
			Req: authdto.ChangePasswordRequest{}, Errors: []int{http.StatusTooManyRequests}})
		r.Group(func(r *apidoc.Router) {
			r.Use(middleware.RequirePasswordChanged)
			r.DocErrors(http.StatusForbidden)
			r.Get("/sessions", h.Sessions, apidoc.Op{ID: "listMySessions", Summary: "Sesi aktif (perangkat yang sedang masuk)", Access: apidoc.LoginOnly(), Resp: []authdto.SessionInfo{}})
			r.Post("/sessions/revoke-others", h.RevokeOtherSessions, apidoc.Op{ID: "revokeMyOtherSessions", Summary: "Keluar dari semua perangkat lain", Access: apidoc.LoginOnly(), Resp: authdto.RevokeResult{}})
			r.Delete("/sessions/{sessionId}", h.RevokeSession, apidoc.Op{ID: "revokeMySession", Summary: "Akhiri satu sesi", Access: apidoc.LoginOnly()})
			for _, register := range extra {
				register(r)
			}
		})
	}
}
