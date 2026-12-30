package batch15

import (
	"context"
	"errors"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	ErrNotFound  = errors.New("resource not found")
	ErrForbidden = errors.New("resource access denied")
	ErrConflict  = errors.New("conflict; reload and retry")
	ErrInvalid   = errors.New("invalid batch request")
)

// AuditWriter must use the provided transaction, not a global repository
// connection. If audit persistence fails, the mutation rolls back.
type AuditWriter func(context.Context, *gorm.DB, security.AuditRecord) error

func quiet(db *gorm.DB, ctx context.Context) *gorm.DB {
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func limitTransaction(tx *gorm.DB) error {
	if err := tx.Exec("SET LOCAL lock_timeout = '5s'").Error; err != nil {
		return err
	}
	return tx.Exec("SET LOCAL statement_timeout = '20s'").Error
}

func auditRecord(base security.AuditRecord, action, resource, id string, start time.Time) security.AuditRecord {
	base.Action = action
	base.ResourceType = resource
	base.ResourceID = id
	base.Result = "success"
	base.DurationMS = time.Since(start).Milliseconds()
	return base
}

// Map concurrent transaction conflicts without exposing database detail.
func dbConflict(err error) error {
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		switch state.SQLState() {
		case "23505", "40001", "40P01", "55P03":
			return ErrConflict
		}
	}
	return err
}
