// Package audit writes append-only audit_log entries for security-relevant actions.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	auditstorage "github.com/example/siakad-backend/internal/storage/audit"
	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
	"github.com/example/siakad-backend/pkg/ids"
	"github.com/example/siakad-backend/pkg/mysqldb"
	"github.com/example/siakad-backend/pkg/reqctx"
)

const Module = "Audit"

// Service records audit entries.
type Service struct {
	storage storage
}

// NewService constructs the audit Service backed by MySQL.
func NewService(storageDB *mysqldb.Storage) *Service {
	return NewServiceWithStorage(auditstorage.NewStorage(storageDB))
}

// NewServiceWithStorage constructs the audit Service with an injected storage (tests).
func NewServiceWithStorage(store storage) *Service {
	return &Service{storage: store}
}

// Record writes e, adding the trace ID and client IP from the request context. Called inside a
// transaction it is committed or rolled back together with the change it describes.
func (svc *Service) Record(ctx context.Context, e auditdto.Entry) error {
	before, err := marshal(e.Before)
	if err != nil {
		return fmt.Errorf("marshal audit before: %w", err)
	}
	after, err := marshal(e.After)
	if err != nil {
		return fmt.Errorf("marshal audit after: %w", err)
	}
	rec := auditdto.Record{
		ID:         ids.New(),
		ActorID:    e.ActorID,
		Action:     e.Action,
		Entity:     e.Entity,
		EntityID:   optional(e.EntityID),
		BeforeJSON: before,
		AfterJSON:  after,
		IPAddress:  optional(reqctx.ClientIP(ctx)),
		TraceID:    optional(reqctx.TraceID(ctx)),
	}
	return svc.storage.Insert(ctx, rec)
}

func marshal(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	s := string(raw)
	return &s, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
