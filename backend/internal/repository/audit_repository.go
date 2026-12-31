package repository

import (
	"context"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

type AuditRepository struct {
	db *gorm.DB
}

func NewAuditRepository(db *gorm.DB) *AuditRepository {
	return &AuditRepository{db: db}
}

func (r *AuditRepository) CreateAuditLog(
	ctx context.Context,
	record security.AuditRecord,
) error {
	var sourceIP *string

	if record.SourceIP != "" {
		sourceIP = &record.SourceIP
	}

	detail := record.Detail
	if detail == nil {
		detail = map[string]any{}
	}

	log := models.AuditLog{
		UserID:        record.UserID,
		Username:      record.Username,
		Action:        record.Action,
		ResourceType:  record.ResourceType,
		ResourceID:    record.ResourceID,
		RequestMethod: record.RequestMethod,
		RequestPath:   record.RequestPath,
		SourceIP:      sourceIP,
		UserAgent:     record.UserAgent,
		RequestData:   detail,
		Result:        record.Result,
		DurationMS:    &record.DurationMS,
	}

	return r.db.WithContext(ctx).Create(&log).Error
}

func (r *AuditRepository) Create(
	ctx context.Context,
	log *models.AuditLog,
) error {
	return r.db.WithContext(ctx).Create(log).Error
}

func (r *AuditRepository) List(
	ctx context.Context,
	page int,
	pageSize int,
	action string,
	username string,
) ([]models.AuditLog, int64, error) {
	var items []models.AuditLog
	var total int64

	query := r.db.WithContext(ctx).Model(&models.AuditLog{})

	if action != "" {
		query = query.Where("action = ?", action)
	}

	if username != "" {
		query = query.Where("username = ?", username)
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
