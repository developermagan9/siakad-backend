package audit

import (
	"context"

	auditdto "github.com/example/siakad-backend/pkg/dto/audit"
)

type storage interface {
	Insert(ctx context.Context, rec auditdto.Record) error
}
