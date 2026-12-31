package repository

import (
	"context"
	"errors"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AuthSessionRepository struct {
	db *gorm.DB
}

func NewAuthSessionRepository(db *gorm.DB) *AuthSessionRepository {
	return &AuthSessionRepository{db: db}
}

func (r *AuthSessionRepository) Create(
	ctx context.Context,
	session *models.AuthSession,
) error {
	return r.db.WithContext(ctx).Create(session).Error
}

func (r *AuthSessionRepository) GetActiveByHash(
	ctx context.Context,
	hash string,
) (*models.AuthSession, error) {
	var session models.AuthSession

	err := r.db.WithContext(ctx).
		Where(
			"refresh_token_hash = ? AND revoked_at IS NULL AND expires_at > NOW()",
			hash,
		).
		First(&session).Error

	if err != nil {
		return nil, err
	}

	return &session, nil
}

func (r *AuthSessionRepository) Rotate(
	ctx context.Context,
	oldID uuid.UUID,
	newSession *models.AuthSession,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old models.AuthSession

		err := tx.Clauses(
			clause.Locking{Strength: "UPDATE"},
		).First(&old, "id = ?", oldID).Error

		if err != nil {
			return err
		}

		if old.RevokedAt != nil ||
			!old.ExpiresAt.After(time.Now().UTC()) {
			return errors.New("session is no longer active")
		}

		if old.UserID != newSession.UserID {
			return errors.New("session user mismatch")
		}

		if err := tx.Create(newSession).Error; err != nil {
			return err
		}

		now := time.Now().UTC()

		result := tx.Model(&models.AuthSession{}).
			Where(
				"id = ? AND revoked_at IS NULL",
				oldID,
			).
			Updates(map[string]any{
				"revoked_at":   now,
				"replaced_by":  newSession.ID,
				"last_used_at": now,
			})

		if result.Error != nil {
			return result.Error
		}

		if result.RowsAffected != 1 {
			return errors.New("session rotation conflict")
		}

		return nil
	})
}

func (r *AuthSessionRepository) Revoke(
	ctx context.Context,
	userID int64,
	hash string,
) error {
	now := time.Now().UTC()

	return r.db.WithContext(ctx).
		Model(&models.AuthSession{}).
		Where(
			"user_id = ? AND refresh_token_hash = ? AND revoked_at IS NULL",
			userID,
			hash,
		).
		Update("revoked_at", now).Error
}

func (r *AuthSessionRepository) RevokeAll(
	ctx context.Context,
	userID int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.AuthSession{}).
		Where(
			"user_id = ? AND revoked_at IS NULL",
			userID,
		).
		Update("revoked_at", time.Now().UTC()).Error
}

func (r *AuthSessionRepository) GetActiveByID(
	ctx context.Context,
	id uuid.UUID,
) (*models.AuthSession, error) {
	var session models.AuthSession
	err := r.db.WithContext(ctx).
		Where("id = ? AND revoked_at IS NULL AND expires_at > NOW()", id).
		First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *AuthSessionRepository) GetByID(
	ctx context.Context,
	id uuid.UUID,
) (*models.AuthSession, error) {
	var session models.AuthSession

	err := r.db.WithContext(ctx).
		First(&session, "id = ?", id).Error

	if err != nil {
		return nil, err
	}

	return &session, nil
}
