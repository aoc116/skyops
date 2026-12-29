package repository

import (
	"context"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
)

type RoleRepository struct {
	db *gorm.DB
}

func NewRoleRepository(db *gorm.DB) *RoleRepository {
	return &RoleRepository{db: db}
}

func (r *RoleRepository) GetByCodes(
	ctx context.Context,
	codes []string,
) ([]models.Role, error) {
	var roles []models.Role

	err := r.db.WithContext(ctx).
		Where("code IN ? AND status = ?", codes, 1).
		Find(&roles).Error

	return roles, err
}

func (r *RoleRepository) GetUserRoles(
	ctx context.Context,
	userID int64,
) ([]models.Role, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		Preload("Roles", "status = ?", 1).
		First(&user, userID).Error

	if err != nil {
		return nil, err
	}

	return user.Roles, nil
}

func (r *RoleRepository) ListPermissions(
	ctx context.Context,
	userID int64,
) ([]string, error) {
	var codes []string

	err := r.db.WithContext(ctx).
		Table("permissions").
		Select("DISTINCT permissions.code").
		Joins("JOIN role_permissions ON role_permissions.permission_id = permissions.id").
		Joins("JOIN user_roles ON user_roles.role_id = role_permissions.role_id").
		Joins("JOIN roles ON roles.id = user_roles.role_id").
		Where("user_roles.user_id = ?", userID).
		Where("roles.status = ?", 1).
		Order("permissions.code ASC").
		Scan(&codes).Error

	return codes, err
}

func (r *RoleRepository) HasPermission(
	ctx context.Context,
	userID int64,
	permission string,
) (bool, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Table("permissions").
		Joins("JOIN role_permissions ON role_permissions.permission_id = permissions.id").
		Joins("JOIN user_roles ON user_roles.role_id = role_permissions.role_id").
		Joins("JOIN roles ON roles.id = user_roles.role_id").
		Joins("JOIN users ON users.id = user_roles.user_id").
		Where("users.id = ?", userID).
		Where("users.status = ?", 1).
		Where("roles.status = ?", 1).
		Where("permissions.code = ?", permission).
		Count(&count).Error

	return count > 0, err
}
