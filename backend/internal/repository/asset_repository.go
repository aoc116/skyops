package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AssetFilter struct {
	Type               string
	Group              string
	Env                string
	Tag                string
	Keyword            string
	Status             *int16
	Provider           string
	GroupID            string
	OwnerID            int64
	AllowedGroupIDs    []int64
	RestrictVisibility bool
}

type AssetRepository struct {
	db *gorm.DB
}

func NewAssetRepository(db *gorm.DB) *AssetRepository {
	return &AssetRepository{
		db: db,
	}
}

func (r *AssetRepository) DB() *gorm.DB {
	return r.db
}

func (r *AssetRepository) Create(
	ctx context.Context,
	asset *models.Asset,
) error {
	return r.db.WithContext(ctx).Create(asset).Error
}

func (r *AssetRepository) GetByID(
	ctx context.Context,
	id int64,
) (*models.Asset, error) {
	var asset models.Asset

	err := r.db.WithContext(ctx).
		Select("assets.*, asset_groups.name AS group_name").
		Joins("LEFT JOIN asset_groups ON asset_groups.id = assets.group_id").
		First(&asset, "assets.id = ?", id).Error

	if err != nil {
		return nil, err
	}

	asset.Normalize()

	return &asset, nil
}

func (r *AssetRepository) GetByCode(
	ctx context.Context,
	code string,
) (*models.Asset, error) {
	var asset models.Asset

	err := r.db.WithContext(ctx).
		Where("code = ?", code).
		First(&asset).Error

	if err != nil {
		return nil, err
	}

	asset.Normalize()

	return &asset, nil
}

func (r *AssetRepository) Update(
	ctx context.Context,
	asset *models.Asset,
) error {
	return r.UpdateFields(ctx, asset, false)
}

// UpdateFields keeps GORM's JSON serializers active. Explicit selection also
// writes zero values. Omitted group_id must not clobber a concurrent move.
func (r *AssetRepository) UpdateFields(ctx context.Context, asset *models.Asset, includeGroup bool) error {
	fields := []string{
		"name", "code", "type", "host", "port", "description", "provider",
		"metadata", "tags", "status", "updated_by", "updated_at",
	}
	if includeGroup {
		fields = append(fields, "group_id")
	}
	asset.Normalize()
	asset.UpdatedAt = time.Now().UTC()
	return r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Where("id = ?", asset.ID).
		Select(fields).
		Updates(asset).Error
}

func (r *AssetRepository) Delete(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Delete(&models.Asset{}, id).Error
}

func (r *AssetRepository) List(
	ctx context.Context,
	page int,
	pageSize int,
	filter AssetFilter,
) ([]models.Asset, int64, error) {
	var items []models.Asset
	var total int64

	query := r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Joins("LEFT JOIN asset_groups ON asset_groups.id = assets.group_id")

	if filter.RestrictVisibility {
		if len(filter.AllowedGroupIDs) == 0 {
			query = query.Where("assets.created_by = ?", filter.OwnerID)
		} else {
			query = query.Where(
				"assets.created_by = ? OR assets.group_id IN ?",
				filter.OwnerID,
				filter.AllowedGroupIDs,
			)
		}
	}

	if filter.Type != "" {
		query = query.Where("assets.type = ?", filter.Type)
	}

	if filter.Group != "" {
		query = query.Where(
			"assets.metadata ->> 'group' = ?",
			filter.Group,
		)
	}

	if filter.Env != "" {
		query = query.Where(
			"assets.metadata ->> 'env' = ?",
			filter.Env,
		)
	}

	if filter.Tag != "" {
		query = query.Where(
			"assets.tags @> jsonb_build_array(?)",
			filter.Tag,
		)
	}

	if filter.Keyword != "" {
		keyword := "%" + escapeLike(filter.Keyword) + "%"

		query = query.Where(
			"(assets.name ILIKE ? ESCAPE '\\' OR assets.code ILIKE ? ESCAPE '\\' OR assets.host ILIKE ? ESCAPE '\\' OR assets.description ILIKE ? ESCAPE '\\')",
			keyword,
			keyword,
			keyword,
			keyword,
		)
	}

	if filter.Status != nil {
		query = query.Where("assets.status = ?", *filter.Status)
	}

	if filter.Provider != "" {
		query = query.Where("assets.provider = ?", filter.Provider)
	}

	query, err := ApplyAssetGroupFilter(query, filter.GroupID)
	if err != nil {
		return nil, 0, err
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err = query.
		Select("assets.*, asset_groups.name AS group_name").
		Order("assets.id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error

	if err != nil {
		return nil, 0, err
	}

	for i := range items {
		items[i].Normalize()
	}

	return items, total, nil
}

func (r *AssetRepository) UpdateHealth(
	ctx context.Context,
	id int64,
	status models.AssetHealthStatus,
) error {
	if !status.Valid() {
		return errors.New("invalid health status")
	}

	return r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"last_health_status":   status,
			"last_health_check_at": time.Now().UTC(),
			"updated_at":           time.Now().UTC(),
		}).Error
}

func (r *AssetRepository) SetHealthChecking(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Where("id = ?", id).
		Update("last_health_status", models.AssetHealthChecking).Error
}

func (r *AssetRepository) GetCredential(
	ctx context.Context,
	assetID int64,
) (*models.Credential, error) {
	var asset models.Asset

	err := r.db.WithContext(ctx).
		Select("id", "credential_id").
		First(&asset, assetID).Error

	if err != nil {
		return nil, err
	}

	if asset.CredentialID == nil {
		return nil, gorm.ErrRecordNotFound
	}

	var credential models.Credential

	err = r.db.WithContext(ctx).
		Where(
			"id = ? AND status = ?",
			*asset.CredentialID,
			1,
		).
		First(&credential).Error

	if err != nil {
		return nil, err
	}

	return &credential, nil
}

func (r *AssetRepository) BindCredential(
	ctx context.Context,
	assetID int64,
	credentialID *int64,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var asset models.Asset

		if err := tx.Clauses(
			clause.Locking{Strength: "UPDATE"},
		).First(&asset, assetID).Error; err != nil {
			return err
		}

		if asset.CredentialID != nil &&
			(credentialID == nil ||
				*asset.CredentialID != *credentialID) {

			var oldCredential models.Credential

			err := tx.Clauses(
				clause.Locking{Strength: "UPDATE"},
			).First(&oldCredential, *asset.CredentialID).Error

			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}

			if err == nil &&
				oldCredential.AssetID != nil &&
				*oldCredential.AssetID == assetID {

				if err := tx.Model(&oldCredential).
					Update("asset_id", nil).Error; err != nil {
					return err
				}
			}
		}

		if credentialID != nil {
			var credential models.Credential

			if err := tx.Clauses(
				clause.Locking{Strength: "UPDATE"},
			).Where(
				"id = ? AND status = ?",
				*credentialID,
				1,
			).First(&credential).Error; err != nil {
				return err
			}

			if credential.AssetID != nil &&
				*credential.AssetID != assetID {
				return errors.New("credential belongs to another asset")
			}

			if credential.AssetID == nil {
				if err := tx.Model(&credential).
					Update("asset_id", assetID).Error; err != nil {
					return err
				}
			}
		}

		return tx.Model(&asset).
			Update("credential_id", credentialID).Error
	})
}

func (r *AssetRepository) ExistsCode(
	ctx context.Context,
	code string,
	excludeID int64,
) (bool, error) {
	var count int64

	query := r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Where("code = ?", code)

	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}

	err := query.Count(&count).Error

	return count > 0, err
}

func (r *AssetRepository) Exists(
	ctx context.Context,
	id int64,
) (bool, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.Asset{}).
		Where("id = ?", id).
		Count(&count).Error

	return count > 0, err
}

func (r *AssetRepository) GetByIDs(
	ctx context.Context,
	ids []int64,
) ([]models.Asset, error) {
	var assets []models.Asset

	if len(ids) == 0 {
		return []models.Asset{}, nil
	}

	err := r.db.WithContext(ctx).
		Where("id IN ?", ids).
		Order("id ASC").
		Find(&assets).Error

	if err != nil {
		return nil, err
	}

	return assets, nil
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "%", "\\%")
	value = strings.ReplaceAll(value, "_", "\\_")
	return value
}
