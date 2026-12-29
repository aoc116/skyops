package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
)

var (
	ErrRelayNotFound = errors.New("relay node not found")
)

type RelayNodeRepository struct {
	db *gorm.DB
}

func NewRelayNodeRepository(db *gorm.DB) *RelayNodeRepository {
	return &RelayNodeRepository{db: db}
}

func (r *RelayNodeRepository) DB() *gorm.DB {
	return r.db
}

func (r *RelayNodeRepository) Create(
	ctx context.Context,
	node *models.RelayNode,
) error {
	if node == nil {
		return errors.New("relay node is nil")
	}

	return r.db.WithContext(ctx).Create(node).Error
}

func (r *RelayNodeRepository) GetByID(
	ctx context.Context,
	id int64,
) (*models.RelayNode, error) {
	if id <= 0 {
		return nil, ErrRelayNotFound
	}

	var node models.RelayNode

	err := r.db.WithContext(ctx).
		First(&node, id).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrRelayNotFound
	}

	if err != nil {
		return nil, err
	}

	return &node, nil
}

func (r *RelayNodeRepository) List(
	ctx context.Context,
	page int,
	pageSize int,
	keyword string,
	region string,
	lineTag string,
	status *int16,
) ([]models.RelayNode, int64, error) {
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
		Model(&models.RelayNode{})

	keyword = strings.TrimSpace(keyword)

	if keyword != "" {
		pattern := "%" + keyword + "%"

		query = query.Where(
			"name ILIKE ? OR address ILIKE ? OR region ILIKE ? OR line_tag ILIKE ?",
			pattern,
			pattern,
			pattern,
			pattern,
		)
	}

	if region != "" {
		query = query.Where("region = ?", region)
	}

	if lineTag != "" {
		query = query.Where("line_tag = ?", lineTag)
	}

	if status != nil {
		query = query.Where("status = ?", *status)
	}

	var total int64

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var nodes []models.RelayNode

	err := query.
		Order("priority ASC").
		Order("latency_ms ASC").
		Order("weight DESC").
		Order("id ASC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&nodes).Error

	if err != nil {
		return nil, 0, err
	}

	return nodes, total, nil
}

func (r *RelayNodeRepository) ListEnabled(
	ctx context.Context,
) ([]models.RelayNode, error) {
	var nodes []models.RelayNode

	err := r.db.WithContext(ctx).
		Where("status = ?", models.RelayStatusEnabled).
		Order("priority ASC").
		Order("latency_ms ASC").
		Find(&nodes).Error

	return nodes, err
}

func (r *RelayNodeRepository) Update(
	ctx context.Context,
	node *models.RelayNode,
) error {
	if node == nil || node.ID <= 0 {
		return ErrRelayNotFound
	}

	result := r.db.WithContext(ctx).
		Model(&models.RelayNode{}).
		Where("id = ?", node.ID).
		Updates(map[string]any{
			"name":            node.Name,
			"region":          node.Region,
			"line_tag":        node.LineTag,
			"address":         node.Address,
			"port":            node.Port,
			"protocol_mode":   node.ProtocolMode,
			"tls_server_name": node.TLSServerName,
			"tls_ca_pem":      node.TLSCAPEM,
			"status":          node.Status,
			"weight":          node.Weight,
			"priority":        node.Priority,
			"max_connections": node.MaxConnections,
			"description":     node.Description,
			"updated_by":      node.UpdatedBy,
			"updated_at":      time.Now().UTC(),
		})

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrRelayNotFound
	}

	return nil
}

func (r *RelayNodeRepository) Delete(
	ctx context.Context,
	id int64,
) error {
	if id <= 0 {
		return ErrRelayNotFound
	}

	result := r.db.WithContext(ctx).
		Delete(&models.RelayNode{}, id)

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrRelayNotFound
	}

	return nil
}

func (r *RelayNodeRepository) UpdateProbe(
	ctx context.Context,
	id int64,
	health string,
	latencyMS int64,
	probeError string,
) error {
	now := time.Now().UTC()

	return r.db.WithContext(ctx).
		Model(&models.RelayNode{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"health_status": health,
			"latency_ms":    latencyMS,
			"last_probe_at": now,
			"last_error":    probeError,
			"updated_at":    now,
		}).Error
}

func (r *RelayNodeRepository) IncrementConnections(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.RelayNode{}).
		Where(
			"id = ? AND status = ? AND active_connections < max_connections",
			id,
			models.RelayStatusEnabled,
		).
		UpdateColumn(
			"active_connections",
			gorm.Expr("active_connections + 1"),
		).Error
}

func (r *RelayNodeRepository) DecrementConnections(
	ctx context.Context,
	id int64,
) error {
	return r.db.WithContext(ctx).
		Model(&models.RelayNode{}).
		Where("id = ? AND active_connections > 0", id).
		UpdateColumn(
			"active_connections",
			gorm.Expr("active_connections - 1"),
		).Error
}
