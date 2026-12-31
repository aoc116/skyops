package batch15

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

type PolicyDefaultResult struct {
	ID        int64  `json:"id"`
	IsDefault bool   `json:"is_default"`
	ScopeKey  string `json:"scope_key"`
}

// SetDefaultPolicy serializes operators in a scope with a transaction advisory
// lock and lets the partial unique index protect against other write paths.
func SetDefaultPolicy(ctx context.Context, db *gorm.DB, id int64, base security.AuditRecord, audit AuditWriter) (PolicyDefaultResult, error) {
	if id <= 0 || db == nil || audit == nil {
		return PolicyDefaultResult{}, ErrInvalid
	}
	var out PolicyDefaultResult
	start := time.Now()
	err := quiet(db, ctx).Transaction(func(tx *gorm.DB) error {
		if err := limitTransaction(tx); err != nil {
			return err
		}
		var scope string
		result := tx.Raw(`SELECT batch15_scope_key FROM hardening_policies
			WHERE id=? AND (to_jsonb(hardening_policies)->>'deleted_at') IS NULL`, id).Scan(&scope)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || scope == "" {
			return ErrNotFound
		}
		// Do not hold a policy row lock before acquiring the per-scope lock.
		// That lock order prevents two concurrent set-default calls deadlocking.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 150012))", scope).Error; err != nil {
			return ErrConflict
		}
		var current string
		result = tx.Raw(`SELECT batch15_scope_key FROM hardening_policies
			WHERE id=? AND (to_jsonb(hardening_policies)->>'deleted_at') IS NULL FOR UPDATE`, id).Scan(&current)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		if current != scope {
			return ErrConflict
		}
		if err := tx.Exec(`UPDATE hardening_policies SET is_default=FALSE,updated_at=now()
			WHERE batch15_scope_key=? AND is_default=TRUE AND id<>?`, scope, id).Error; err != nil {
			return err
		}
		result = tx.Exec(`UPDATE hardening_policies SET is_default=TRUE,updated_at=now() WHERE id=?`, id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		if err := audit(ctx, tx, auditRecord(base, "hardening.policy.set_default", "hardening_policy", strconv.FormatInt(id, 10), start)); err != nil {
			return fmt.Errorf("audit persistence failed")
		}
		out = PolicyDefaultResult{ID: id, IsDefault: true, ScopeKey: scope}
		return nil
	})
	if err != nil {
		return PolicyDefaultResult{}, dbConflict(err)
	}
	return out, nil
}
