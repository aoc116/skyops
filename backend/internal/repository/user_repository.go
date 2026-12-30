package repository

import (
	"context"
	"errors"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, user *models.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

func (r *UserRepository) GetByID(ctx context.Context, id int64) (*models.User, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		Preload("Roles").
		First(&user, id).Error

	if err != nil {
		return nil, err
	}

	return &user, nil
}

func (r *UserRepository) GetByUsername(ctx context.Context, username string) (*models.User, error) {
	var user models.User

	err := r.db.WithContext(ctx).
		Preload("Roles").
		Where("username = ?", username).
		First(&user).Error

	if err != nil {
		return nil, err
	}

	return &user, nil
}

func (r *UserRepository) UpdatePassword(
	ctx context.Context,
	userID int64,
	passwordHash string,
) error {
	now := gorm.Expr("NOW()")

	return r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", userID).
		Updates(map[string]any{
			"password_hash":        passwordHash,
			"password_changed_at":  now,
			"updated_at":           now,
		}).Error
}

func (r *UserRepository) UpdateLastLogin(
	ctx context.Context,
	userID int64,
	ip string,
) error {
	return r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("id = ?", userID).
		Updates(map[string]any{
			"last_login_at": gorm.Expr("NOW()"),
			"last_login_ip": ip,
		}).Error
}

func (r *UserRepository) ExistsSuperuser(ctx context.Context) (bool, error) {
	var count int64

	err := r.db.WithContext(ctx).
		Model(&models.User{}).
		Where("is_superuser = ?", true).
		Count(&count).Error

	return count > 0, err
}

func (r *UserRepository) List(
	ctx context.Context,
	page int,
	pageSize int,
) ([]models.User, int64, error) {
	var users []models.User
	var total int64

	query := r.db.WithContext(ctx).Model(&models.User{})

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize

	err := query.
		Preload("Roles").
		Order("id DESC").
		Offset(offset).
		Limit(pageSize).
		Find(&users).Error

	return users, total, err
}

func (r *UserRepository) AssignRoles(
	ctx context.Context,
	userID int64,
	roleIDs []int64,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User

		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&user, userID).Error; err != nil {
			return err
		}

		var roles []models.Role

		if len(roleIDs) > 0 {
			if err := tx.Where("id IN ? AND status = ?", roleIDs, 1).
				Find(&roles).Error; err != nil {
				return err
			}

			if len(roles) != len(roleIDs) {
				return errors.New("one or more roles are invalid")
			}
		}

		if err := tx.Model(&user).Association("Roles").Replace(roles); err != nil {
			return err
		}

		return nil
	})
}
