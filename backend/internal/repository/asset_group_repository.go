package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAssetGroupNotFound       = errors.New("asset group not found")
	ErrAssetGroupDuplicate      = errors.New("asset group name already exists")
	ErrAssetGroupInvalid        = errors.New("invalid asset group")
	ErrAssetGroupAssetsNotFound = errors.New("one or more assets not found")
)

type AssetGroupRepository struct {
	db *gorm.DB
}

func NewAssetGroupRepository(db *gorm.DB) *AssetGroupRepository {
	return &AssetGroupRepository{db: db}
}

type assetGroupAggregateRow struct {
	Groups         json.RawMessage `gorm:"column:groups"`
	TotalCount     int64           `gorm:"column:total_count"`
	UngroupedCount int64           `gorm:"column:ungrouped_count"`
}

func (r *AssetGroupRepository) DB() *gorm.DB {
	return r.db
}

func (r *AssetGroupRepository) ListWithStatistics(
	ctx context.Context,
) (*models.AssetGroupStatistics, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("asset group database unavailable")
	}

	const query = `
WITH group_counts AS (
    SELECT
        g.id,
        g.name,
        g.description,
        g.color,
        g.sort_order,
        g.created_at,
        g.updated_at,
        COUNT(a.id)::BIGINT AS asset_count
    FROM asset_groups g
    LEFT JOIN assets a ON a.group_id = g.id AND a.deleted_at IS NULL
    GROUP BY
        g.id,
        g.name,
        g.description,
        g.color,
        g.sort_order,
        g.created_at,
        g.updated_at
),
asset_statistics AS (
    SELECT
        COUNT(*)::BIGINT AS total_count,
        COUNT(*) FILTER (
            WHERE group_id IS NULL
        )::BIGINT AS ungrouped_count
    FROM assets
    WHERE deleted_at IS NULL
)
SELECT
    COALESCE(
        (
            SELECT jsonb_agg(
                to_jsonb(gc)
                ORDER BY gc.sort_order ASC, gc.id ASC
            )
            FROM group_counts gc
        ),
        '[]'::jsonb
    ) AS groups,
    asset_statistics.total_count,
    asset_statistics.ungrouped_count
FROM asset_statistics
`

	var row assetGroupAggregateRow

	if err := r.db.WithContext(ctx).Raw(query).Scan(&row).Error; err != nil {
		return nil, err
	}

	result := &models.AssetGroupStatistics{
		Groups:         make([]models.AssetGroupSummary, 0),
		TotalCount:     row.TotalCount,
		UngroupedCount: row.UngroupedCount,
	}

	if len(row.Groups) == 0 {
		return result, nil
	}

	if err := json.Unmarshal(row.Groups, &result.Groups); err != nil {
		return nil, err
	}

	if result.Groups == nil {
		result.Groups = make([]models.AssetGroupSummary, 0)
	}

	return result, nil
}

func (r *AssetGroupRepository) GetByID(
	ctx context.Context,
	id int64,
) (*models.AssetGroup, error) {
	if id <= 0 {
		return nil, ErrAssetGroupInvalid
	}

	var group models.AssetGroup

	err := r.db.WithContext(ctx).First(&group, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAssetGroupNotFound
	}
	if err != nil {
		return nil, err
	}

	return &group, nil
}

func (r *AssetGroupRepository) Create(
	ctx context.Context,
	group *models.AssetGroup,
) error {
	if group == nil {
		return ErrAssetGroupInvalid
	}

	group.CreatedAt = time.Now().UTC()
	group.UpdatedAt = group.CreatedAt

	err := r.db.WithContext(ctx).Create(group).Error
	if err != nil {
		if isUniqueViolation(err) {
			return ErrAssetGroupDuplicate
		}
		return err
	}

	return nil
}

func (r *AssetGroupRepository) Update(
	ctx context.Context,
	group *models.AssetGroup,
) error {
	if group == nil || group.ID <= 0 {
		return ErrAssetGroupInvalid
	}

	group.UpdatedAt = time.Now().UTC()

	result := r.db.WithContext(ctx).
		Model(&models.AssetGroup{}).
		Where("id = ?", group.ID).
		Select("name", "description", "color", "sort_order", "updated_at").
		Updates(group)

	if result.Error != nil {
		if isUniqueViolation(result.Error) {
			return ErrAssetGroupDuplicate
		}
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrAssetGroupNotFound
	}

	return nil
}

func (r *AssetGroupRepository) Delete(
	ctx context.Context,
	id int64,
) (int64, error) {
	if id <= 0 {
		return 0, ErrAssetGroupInvalid
	}

	var affected int64

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var group models.AssetGroup

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&group, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAssetGroupNotFound
			}
			return err
		}

		result := tx.Table("assets").Where("group_id = ?", id).Update("group_id", nil)
		if result.Error != nil {
			return result.Error
		}

		affected = result.RowsAffected

		return tx.Delete(&group).Error
	})

	return affected, err
}

func (r *AssetGroupRepository) DeleteWithAudit(
	ctx context.Context,
	id int64,
	auditCallback func(tx *gorm.DB, moved int64) error,
) error {
	if r == nil || r.db == nil || id <= 0 {
		return ErrAssetGroupInvalid
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var group models.AssetGroup

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&group, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAssetGroupNotFound
			}
			return err
		}

		result := tx.Table("assets").Where("group_id = ?", id).Update("group_id", nil)
		if result.Error != nil {
			return result.Error
		}

		moved := result.RowsAffected

		if err := tx.Delete(&group).Error; err != nil {
			return err
		}

		if auditCallback != nil {
			if err := auditCallback(tx, moved); err != nil {
				return err
			}
		}

		return nil
	})
}

func (r *AssetGroupRepository) MoveAssets(
	ctx context.Context,
	assetIDs []int64,
	groupID *int64,
) (int64, error) {
	return r.moveAssets(ctx, assetIDs, groupID, nil)
}

func (r *AssetGroupRepository) MoveAssetsWithAudit(
	ctx context.Context,
	assetIDs []int64,
	groupID *int64,
	auditCallback func(tx *gorm.DB, moved int64) error,
) (int64, error) {
	return r.moveAssets(ctx, assetIDs, groupID, auditCallback)
}

func (r *AssetGroupRepository) moveAssets(
	ctx context.Context,
	assetIDs []int64,
	groupID *int64,
	auditCallback func(tx *gorm.DB, moved int64) error,
) (int64, error) {
	if len(assetIDs) == 0 || len(assetIDs) > 1000 {
		return 0, ErrAssetGroupInvalid
	}

	seen := make(map[int64]struct{}, len(assetIDs))
	normalized := make([]int64, 0, len(assetIDs))

	for _, id := range assetIDs {
		if id <= 0 {
			return 0, ErrAssetGroupInvalid
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}

	if len(normalized) == 0 {
		return 0, ErrAssetGroupInvalid
	}

	if groupID != nil && *groupID <= 0 {
		return 0, ErrAssetGroupInvalid
	}

	var affected int64

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if groupID != nil {
			var group models.AssetGroup
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&group, *groupID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrAssetGroupNotFound
				}
				return err
			}
		}

		var count int64
		if err := tx.Model(&models.Asset{}).Where("id IN ?", normalized).Count(&count).Error; err != nil {
			return err
		}

		if count != int64(len(normalized)) {
			return ErrAssetGroupAssetsNotFound
		}

		result := tx.Model(&models.Asset{}).Where("id IN ?", normalized).Update("group_id", groupID)
		if result.Error != nil {
			return result.Error
		}

		affected = result.RowsAffected

		if auditCallback != nil {
			if err := auditCallback(tx, affected); err != nil {
				return err
			}
		}

		return nil
	})

	return affected, err
}

func (r *AssetGroupRepository) CountAssets(
	ctx context.Context,
	groupID *int64,
) (int64, error) {
	query := r.db.WithContext(ctx).Model(&models.Asset{})

	if groupID == nil {
		query = query.Where("group_id IS NULL")
	} else {
		query = query.Where("group_id = ?", *groupID)
	}

	var count int64
	err := query.Count(&count).Error
	return count, err
}

func ApplyAssetGroupFilter(query *gorm.DB, groupID string) (*gorm.DB, error) {
	if query == nil {
		return nil, ErrAssetGroupInvalid
	}

	switch groupID {
	case "":
		return query, nil
	case "ungrouped":
		return query.Where("assets.group_id IS NULL"), nil
	default:
		id, err := strconv.ParseInt(groupID, 10, 64)
		if err != nil || id <= 0 {
			return nil, ErrAssetGroupInvalid
		}
		return query.Where("assets.group_id = ?", id), nil
	}
}

func isUniqueViolation(err error) bool {
	type sqlStater interface {
		SQLState() string
	}

	var state sqlStater
	return errors.As(err, &state) && state.SQLState() == "23505"
}
