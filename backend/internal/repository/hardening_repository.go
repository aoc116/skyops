package repository

import (
	"context"
	"errors"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrHardeningJobNotFound    = errors.New("hardening job not found")
	ErrHardeningPolicyNotFound = errors.New("hardening policy not found")
	ErrHardeningStateConflict  = errors.New("hardening job state conflict")
)

type HardeningRepository struct {
	db *gorm.DB
}

func NewHardeningRepository(db *gorm.DB) *HardeningRepository {
	return &HardeningRepository{db: db}
}

func (r *HardeningRepository) DB() *gorm.DB {
	return r.db
}

func (r *HardeningRepository) CreatePolicy(
	ctx context.Context,
	policy *models.HardeningPolicy,
) error {
	return r.db.WithContext(ctx).Create(policy).Error
}

func (r *HardeningRepository) GetPolicy(
	ctx context.Context,
	id int64,
) (*models.HardeningPolicy, error) {
	var policy models.HardeningPolicy

	err := r.db.WithContext(ctx).
		First(&policy, id).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningPolicyNotFound
	}

	if err != nil {
		return nil, err
	}

	return &policy, nil
}

func (r *HardeningRepository) FindPolicy(
	ctx context.Context,
	scope string,
	groupName string,
) (*models.HardeningPolicy, error) {
	var policy models.HardeningPolicy

	err := r.db.WithContext(ctx).
		Where(
			"scope = ? AND group_name = ? AND enabled = TRUE",
			scope,
			groupName,
		).
		First(&policy).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningPolicyNotFound
	}

	if err != nil {
		return nil, err
	}

	return &policy, nil
}

func (r *HardeningRepository) ListPolicies(
	ctx context.Context,
) ([]models.HardeningPolicy, error) {
	var policies []models.HardeningPolicy

	err := r.db.WithContext(ctx).
		Order("scope ASC").
		Order("group_name ASC").
		Order("id ASC").
		Find(&policies).Error

	return policies, err
}

func (r *HardeningRepository) UpdatePolicy(
	ctx context.Context,
	policy *models.HardeningPolicy,
) error {
	if policy == nil || policy.ID <= 0 {
		return ErrHardeningPolicyNotFound
	}

	result := r.db.WithContext(ctx).
		Model(&models.HardeningPolicy{}).
		Where("id = ?", policy.ID).
		Select(
			"name",
			"scope",
			"group_name",
			"description",
			"enabled",
			"default_ssh_port",
			"default_rdp_port",
			"allowed_cidrs",
			"repair_ssh_login",
			"change_password",
			"password_length",
			"password_require_upper",
			"password_require_lower",
			"password_require_digit",
			"password_require_symbol",
			"watchdog_timeout_seconds",
			"updated_by",
			"updated_at",
		).
		Updates(policy)

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrHardeningPolicyNotFound
	}

	return nil
}

func (r *HardeningRepository) DeletePolicy(
	ctx context.Context,
	id int64,
) error {
	result := r.db.WithContext(ctx).
		Delete(&models.HardeningPolicy{}, id)

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrHardeningPolicyNotFound
	}

	return nil
}

func (r *HardeningRepository) CreateJob(
	ctx context.Context,
	job *models.HardeningJob,
) error {
	return r.db.WithContext(ctx).Create(job).Error
}

func (r *HardeningRepository) GetJob(
	ctx context.Context,
	id int64,
) (*models.HardeningJob, error) {
	var job models.HardeningJob

	err := r.db.WithContext(ctx).
		First(&job, id).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningJobNotFound
	}

	if err != nil {
		return nil, err
	}

	return &job, nil
}

func (r *HardeningRepository) GetJobForUpdate(
	ctx context.Context,
	id int64,
) (*models.HardeningJob, error) {
	var job models.HardeningJob

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&job, id).Error
	})

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningJobNotFound
	}

	if err != nil {
		return nil, err
	}

	return &job, nil
}

func (r *HardeningRepository) UpdateJob(
	ctx context.Context,
	job *models.HardeningJob,
) error {
	if job == nil || job.ID <= 0 {
		return ErrHardeningJobNotFound
	}

	job.UpdatedAt = time.Now().UTC()

	result := r.db.WithContext(ctx).
		Model(&models.HardeningJob{}).
		Where("id = ?", job.ID).
		Select(
			"status",
			"allowed_cidrs",
			"repair_ssh_login",
			"change_password",
			"watchdog_timeout_seconds",
			"credential_synced",
			"asset_port_synced",
			"password_changed",
			"rollback_available",
			"remote_transaction_id",
			"remote_script_hash",
			"error_message",
			"step_logs",
			"started_at",
			"confirmed_at",
			"rolled_back_at",
			"finished_at",
			"updated_at",
		).
		Updates(job)

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrHardeningJobNotFound
	}

	return nil
}

func (r *HardeningRepository) UpdateJobState(
	ctx context.Context,
	id int64,
	expectedStatus string,
	newStatus string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.HardeningJob{}).
		Where(
			"id = ? AND status = ?",
			id,
			expectedStatus,
		).
		Updates(map[string]any{
			"status":     newStatus,
			"updated_at": time.Now().UTC(),
		})

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrHardeningStateConflict
	}

	return nil
}

func (r *HardeningRepository) ListJobsByAsset(
	ctx context.Context,
	assetID int64,
	page int,
	pageSize int,
) ([]models.HardeningJob, int64, error) {
	if page < 1 {
		page = 1
	}

	if pageSize < 1 {
		pageSize = 20
	}

	if pageSize > 100 {
		pageSize = 100
	}

	query := r.db.WithContext(ctx).
		Model(&models.HardeningJob{}).
		Where("asset_id = ?", assetID)

	var total int64

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var jobs []models.HardeningJob

	err := query.
		Order("created_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&jobs).Error

	return jobs, total, err
}
