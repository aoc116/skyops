package credentials

import (
	"context"
	"errors"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

type Service struct {
	repository *repository.CredentialRepository
	encryptor  *security.AESGCM
}

func NewService(
	repository *repository.CredentialRepository,
	encryptor *security.AESGCM,
) *Service {
	return &Service{
		repository: repository,
		encryptor:  encryptor,
	}
}

func (s *Service) Create(
	ctx context.Context,
	userID int64,
	request CreateRequest,
) (*CredentialResponse, error) {
	if err := validateCredential(request.CredentialType, request.Secret); err != nil {
		return nil, err
	}

	credential := &models.Credential{
		Name:                strings.TrimSpace(request.Name),
		CredentialType:      request.CredentialType,
		Username:            request.Username,
		AssetID:             request.AssetID,
		CreatedBy:           &userID,
		UpdatedBy:           &userID,
		Status:              1,
		KeyVersion:          1,
		EncryptionAlgorithm: "AES-256-GCM",
	}

	err := s.repository.CreateEncrypted(
		ctx,
		credential,
		func(id int64) ([]byte, []byte, error) {
			return s.encryptor.Encrypt(
				[]byte(request.Secret),
				security.EncryptionContext{
					CredentialID:   id,
					AssetID:        assetIDValue(request.AssetID),
					CredentialType: request.CredentialType,
					KeyVersion:     credential.KeyVersion,
				},
			)
		},
	)

	if err != nil {
		return nil, err
	}

	return toResponse(credential), nil
}

func (s *Service) List(
	ctx context.Context,
	page int,
	pageSize int,
	assetID *int64,
) (*ListResponse, error) {
	return s.ListForUser(ctx, 0, page, pageSize, assetID)
}

func (s *Service) ListForUser(
	ctx context.Context,
	userID int64,
	page int,
	pageSize int,
	assetID *int64,
) (*ListResponse, error) {
	page, pageSize = normalizePagination(page, pageSize)

	items, total, err := s.repository.List(
		ctx,
		page,
		pageSize,
		assetID,
	)
	if err == nil && userID > 0 {
		items, total, err = s.filterVisibleCredentials(ctx, userID, items)
	}
	if err != nil {
		return nil, err
	}

	result := make([]CredentialResponse, 0, len(items))

	for i := range items {
		result = append(result, *toResponse(&items[i]))
	}

	return &ListResponse{
		Items: result,
		Pagination: Pagination{
			Page:     page,
			PageSize: pageSize,
			Total:    total,
		},
	}, nil
}

func (s *Service) Get(
	ctx context.Context,
	id int64,
) (*CredentialResponse, error) {
	return s.GetForUser(ctx, 0, id)
}

func (s *Service) GetForUser(
	ctx context.Context,
	userID int64,
	id int64,
) (*CredentialResponse, error) {
	credential, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if userID > 0 {
		visible, visErr := s.credentialVisible(ctx, userID, credential)
		if visErr != nil {
			return nil, visErr
		}
		if !visible {
			return nil, gorm.ErrRecordNotFound
		}
	}

	return toResponse(credential), nil
}

func (s *Service) filterVisibleCredentials(ctx context.Context, userID int64, items []models.Credential) ([]models.Credential, int64, error) {
	visible := make([]models.Credential, 0, len(items))
	for i := range items {
		ok, err := s.credentialVisible(ctx, userID, &items[i])
		if err != nil {
			return nil, 0, err
		}
		if ok {
			visible = append(visible, items[i])
		}
	}
	return visible, int64(len(visible)), nil
}

func (s *Service) credentialVisible(ctx context.Context, userID int64, credential *models.Credential) (bool, error) {
	var user models.User
	if err := s.repository.DB().WithContext(ctx).First(&user, userID).Error; err != nil {
		return false, err
	}
	if user.Status != 1 {
		return false, nil
	}
	if user.IsSuperuser {
		return true, nil
	}
	if credential.AssetID == nil {
		return false, nil
	}
	var asset models.Asset
	if err := s.repository.DB().WithContext(ctx).First(&asset, *credential.AssetID).Error; err != nil {
		return false, nil
	}
	if asset.CreatedBy != nil && *asset.CreatedBy == userID {
		return true, nil
	}
	if asset.GroupID != nil {
		var count int64
		if err := s.repository.DB().WithContext(ctx).Table("user_asset_groups").
			Where("user_id = ? AND group_id = ?", userID, *asset.GroupID).
			Count(&count).Error; err != nil {
			return false, err
		}
		return count > 0, nil
	}
	return false, nil
}

func (s *Service) Update(
	ctx context.Context,
	userID int64,
	id int64,
	request UpdateRequest,
) (*CredentialResponse, error) {
	if err := validateCredential(request.CredentialType, request.Secret); err != nil {
		return nil, err
	}

	current, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if current.AssetID != nil && request.AssetID != nil &&
		*current.AssetID != *request.AssetID {
		return nil, errors.New("changing credential asset requires explicit migration")
	}

	if (current.AssetID == nil) != (request.AssetID == nil) {
		return nil, errors.New("changing credential asset requires explicit migration")
	}

	updated := *current
	updated.Name = strings.TrimSpace(request.Name)
	updated.CredentialType = request.CredentialType
	updated.Username = request.Username
	updated.AssetID = request.AssetID
	updated.UpdatedBy = &userID

	err = s.repository.UpdateEncrypted(
		ctx,
		&updated,
		func(credentialID int64) ([]byte, []byte, error) {
			return s.encryptor.Encrypt(
				[]byte(request.Secret),
				security.EncryptionContext{
					CredentialID:   credentialID,
					AssetID:        assetIDValue(request.AssetID),
					CredentialType: request.CredentialType,
					KeyVersion:     updated.KeyVersion,
				},
			)
		},
	)

	if err != nil {
		return nil, err
	}

	return toResponse(&updated), nil
}

func (s *Service) Delete(
	ctx context.Context,
	id int64,
) error {
	return s.repository.Delete(ctx, id)
}

func validateCredential(credentialType string, secret string) error {
	allowed := map[string]bool{
		"ssh_password":    true,
		"ssh_private_key": true,
		"ssh_passphrase":  true,
		"panel_api_key":   true,
		"panel_password":  true,
		"cdn_api_key":     true,
		"rdp_password":    true,
	}

	if !allowed[credentialType] {
		return errors.New("unsupported credential type")
	}

	if secret == "" || len(secret) > 65536 {
		return errors.New("invalid credential secret")
	}

	return nil
}

func assetIDValue(value *int64) int64 {
	if value == nil {
		return 0
	}

	return *value
}

func toResponse(item *models.Credential) *CredentialResponse {
	return &CredentialResponse{
		ID:               item.ID,
		Name:             item.Name,
		CredentialType:   item.CredentialType,
		Username:         item.Username,
		AssetID:          item.AssetID,
		Status:           item.Status,
		SecretConfigured: len(item.Ciphertext) > 16,
		CreatedAt:        item.CreatedAt,
		UpdatedAt:        item.UpdatedAt,
		LastUsedAt:       item.LastUsedAt,
	}
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}

	if pageSize < 1 {
		pageSize = 20
	}

	if pageSize > 100 {
		pageSize = 100
	}

	return page, pageSize
}
