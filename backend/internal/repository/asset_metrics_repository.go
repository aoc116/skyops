package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

var ErrAssetMetricsInvalid = errors.New("invalid asset metrics")

type AssetMetricsRepository struct {
	db *gorm.DB
}

func NewAssetMetricsRepository(db *gorm.DB) *AssetMetricsRepository {
	return &AssetMetricsRepository{db: db}
}

func (r *AssetMetricsRepository) SaveLinuxMetrics(
	ctx context.Context,
	assetID int64,
	metrics json.RawMessage,
	collectedAt time.Time,
) error {
	if r == nil || r.db == nil {
		return errors.New("asset metrics database unavailable")
	}

	if assetID <= 0 || len(metrics) == 0 || !json.Valid(metrics) {
		return ErrAssetMetricsInvalid
	}

	if collectedAt.IsZero() {
		return ErrAssetMetricsInvalid
	}

	result := r.db.WithContext(ctx).
		Table("assets").
		Where("id = ?", assetID).
		Updates(map[string]any{
			"last_metrics":    metrics,
			"last_metrics_at": collectedAt.UTC(),
			"updated_at":      time.Now().UTC(),
		})

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}

	return nil
}

func (r *AssetMetricsRepository) ClearLinuxMetrics(
	ctx context.Context,
	assetID int64,
) error {
	if r == nil || r.db == nil || assetID <= 0 {
		return ErrAssetMetricsInvalid
	}

	return r.db.WithContext(ctx).
		Table("assets").
		Where("id = ?", assetID).
		Updates(map[string]any{
			"last_metrics":    nil,
			"last_metrics_at": nil,
			"updated_at":      time.Now().UTC(),
		}).Error
}
