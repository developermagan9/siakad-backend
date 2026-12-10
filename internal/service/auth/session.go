package auth

import (
	"context"
	"fmt"

	"github.com/example/siakad-backend/pkg/apperror"
	authdto "github.com/example/siakad-backend/pkg/dto/auth"
	"github.com/example/siakad-backend/pkg/principal"
)

// ListSessions returns the active sessions of userID; currentSessionID is flagged as current.
func (svc *Service) ListSessions(ctx context.Context, userID, currentSessionID string) ([]authdto.SessionInfo, error) {
	recs, err := svc.storage.ListActiveSessions(ctx, userID, svc.now())
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	out := make([]authdto.SessionInfo, 0, len(recs))
	for _, r := range recs {
		out = append(out, authdto.SessionInfo{
			ID:         r.ID,
			IPAddress:  r.IPAddress,
			UserAgent:  r.UserAgent,
			CreatedAt:  r.CreatedAt,
			LastSeenAt: r.LastSeenAt,
			ExpiresAt:  r.ExpiresAt,
			Current:    r.ID == currentSessionID,
		})
	}
	return out, nil
}

// RevokeOwnSession ends one of the caller's sessions (e.g. a lost phone).
func (svc *Service) RevokeOwnSession(ctx context.Context, p *principal.Principal, sessionID string) error {
	revoked, err := svc.storage.RevokeSession(ctx, sessionID, p.UserID, authdto.RevokeByUser, svc.now())
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if !revoked {
		return apperror.NotFound("SESSION_NOT_FOUND", "Sesi tidak ditemukan atau sudah berakhir.")
	}
	svc.record(ctx, &p.UserID, "SESSION_REVOKED", p.UserID, nil, map[string]any{"sessionId": sessionID})
	return nil
}

// RevokeOtherOwnSessions ends every session of the caller except the current one.
func (svc *Service) RevokeOtherOwnSessions(ctx context.Context, p *principal.Principal) (int64, error) {
	n, err := svc.storage.RevokeUserSessions(ctx, p.UserID, authdto.RevokeByUser, p.SessionID, svc.now())
	if err != nil {
		return 0, fmt.Errorf("revoke sessions: %w", err)
	}
	if n > 0 {
		svc.record(ctx, &p.UserID, "SESSION_REVOKED_OTHERS", p.UserID, nil, map[string]any{"revoked": n})
	}
	return n, nil
}

// RevokeAllSessions ends every session of userID (admin action, account disabled, password reset).
// The caller writes the audit entry.
func (svc *Service) RevokeAllSessions(ctx context.Context, userID, reason string) (int64, error) {
	return svc.storage.RevokeUserSessions(ctx, userID, reason, "", svc.now())
}

// Unlock clears a temporary lockout. The caller writes the audit entry.
func (svc *Service) Unlock(ctx context.Context, userID string, actorID *string) (bool, error) {
	return svc.storage.Unlock(ctx, userID, actorID)
}

func sessionExpired() *apperror.Error {
	return apperror.Unauthorized("AUTH_SESSION_EXPIRED", "Sesi Anda telah berakhir. Silakan masuk kembali.")
}
