package repository

import (
	"context"
	"errors"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CredentialRepository struct {
	db *gorm.DB
}

func NewCredentialRepository(db *gorm.DB) *CredentialRepository {
	return &CredentialRepository{db: db}
}

func (r *CredentialRepository) DB() *gorm.DB {
	return r.db
}

func (r *CredentialRepository) CreateEncrypted(
	ctx context.Context,
	credential *models.Credential,
	encrypt func(int64) ([]byte, []byte, error),
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		placeholder := *credential
		placeholder.Ciphertext = []byte{0}
		placeholder.Nonce = make([]byte, 12)

		if err := tx.Create(&placeholder).Error; err != nil {
			return err
		}

		ciphertext, nonce, err := encrypt(placeholder.ID)
		if err != nil {
			return err
		}

		if len(ciphertext) < 16 || len(nonce) != 12 {
			return errors.New("invalid encrypted credential data")
		}

		if err := tx.Model(&models.Credential{}).
			Where("id = ?", placeholder.ID).
			Updates(map[string]any{
				"ciphertext": ciphertext,
				"nonce":      nonce,
			}).Error; err != nil {
			return err
		}

		placeholder.Ciphertext = ciphertext
		placeholder.Nonce = nonce
		*credential = placeholder

		return nil
	})
}

func (r *CredentialRepository) GetByID(
	ctx context.Context,
	id int64,
) (*models.Credential, error) {
	var credential models.Credential

	err := r.db.WithContext(ctx).
		First(&credential, "id = ? AND status = ?", id, 1).Error

	if err != nil {
		return nil, err
	}

	return &credential, nil
}

func (r *CredentialRepository) List(
	ctx context.Context,
	page int,
	pageSize int,
	assetID *int64,
) ([]models.Credential, int64, error) {
	return r.ListForUser(ctx, 0, page, pageSize, assetID)
}

// ListForUser applies the same visibility rules as credentialVisible before
// counting and paging. User 0 is the existing trusted internal List path.
func (r *CredentialRepository) ListForUser(ctx context.Context, userID int64, page, pageSize int, assetID *int64) ([]models.Credential, int64, error) {
	var items []models.Credential
	var total int64

	// Delete marks status=0. Match GetByID and exclude these rows from both
	// the total and the page without changing the stored encrypted record.
	query := r.db.WithContext(ctx).Model(&models.Credential{}).Where("credentials.status = ?", 1)
	if userID != 0 {
		query = query.Where(`EXISTS (
    SELECT 1 FROM users u
    WHERE u.id = ? AND u.status = 1 AND u.deleted_at IS NULL
      AND (u.is_superuser OR EXISTS (
        SELECT 1 FROM assets a
        WHERE a.id = credentials.asset_id AND a.deleted_at IS NULL
          AND (a.created_by = u.id OR EXISTS (
            SELECT 1 FROM user_asset_groups g
            WHERE g.user_id = u.id AND g.group_id = a.group_id
          ))
      ))
  )`, userID)
	}

	if assetID != nil {
		query = query.Where("asset_id = ?", *assetID)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := query.
		Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error

	return items, total, err
}

func (r *CredentialRepository) UpdateEncrypted(
	ctx context.Context,
	credential *models.Credential,
	encrypt func(int64) ([]byte, []byte, error),
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current models.Credential

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&current, credential.ID).Error; err != nil {
			return err
		}

		ciphertext, nonce, err := encrypt(current.ID)
		if err != nil {
			return err
		}

		if len(ciphertext) < 16 || len(nonce) != 12 {
			return errors.New("invalid encrypted credential data")
		}

		credential.Ciphertext = ciphertext
		credential.Nonce = nonce

		return tx.Model(&current).
			Updates(map[string]any{
				"name":                 credential.Name,
				"credential_type":      credential.CredentialType,
				"username":             credential.Username,
				"ciphertext":           ciphertext,
				"nonce":                nonce,
				"key_version":          credential.KeyVersion,
				"encryption_algorithm": credential.EncryptionAlgorithm,
				"asset_id":             credential.AssetID,
				"updated_by":           credential.UpdatedBy,
				"updated_at":           time.Now().UTC(),
			}).Error
	})
}

func (r *CredentialRepository) Delete(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.Credential{}).
		Where("id = ?", id).
		Update("status", 0).Error
}

func (r *CredentialRepository) UpdateLastUsed(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.Credential{}).
		Where("id = ? AND status = ?", id, 1).
		Update("last_used_at", time.Now().UTC()).Error
}

func (r *CredentialRepository) GetByAssetAndType(
	ctx context.Context,
	assetID int64,
	credentialType string,
) (*models.Credential, error) {
	var credential models.Credential

	err := r.db.WithContext(ctx).
		Where(
			"asset_id = ? AND credential_type = ? AND status = ?",
			assetID,
			credentialType,
			1,
		).
		Order("id DESC").
		First(&credential).Error

	if err != nil {
		return nil, err
	}

	return &credential, nil
}
