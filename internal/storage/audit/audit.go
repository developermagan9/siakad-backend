package audit

import (
	"context"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
)

// Insert appends an audit entry. Inside WithTx it joins the caller's transaction, so the audit row
// is committed (or rolled back) together with the change it describes (dokumen 05, 5.7).
func (s *Storage) Insert(ctx context.Context, rec auditdto.Record) error {
	queryCtx, cancel := s.QueryContext(ctx)
	defer cancel()

	const query = `
		INSERT INTO audit_log (id, actor_id, action, entity, entity_id, before_json, after_json, ip_address, trace_id)
		VALUES (UUID_TO_BIN(?), UUID_TO_BIN(?), ?, ?, ?, ?, ?, ?, ?)`
	_, err := s.Conn(ctx).ExecContext(queryCtx, query,
		rec.ID, rec.ActorID, rec.Action, rec.Entity, rec.EntityID,
		rec.BeforeJSON, rec.AfterJSON, rec.IPAddress, rec.TraceID)
	return err
}
