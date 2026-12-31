package assets

import (
	"context"
	"errors"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"gorm.io/gorm"
)

// CreateBatch15Asset runs inside the importing transaction/savepoint. It uses
// the actual Batch 3 asset model, create validator and credential binding
// helper, and the Batch 12 group relation. No remote connection is opened.
func CreateBatch15Asset(ctx context.Context, tx *gorm.DB, input batch15.ImportInsert) (int64, error) {
	port := input.Asset.Port
	provider, osName := "ssh", "linux"
	if input.Asset.Type == "rdp_server" {
		provider, osName = "rdp", "windows"
	}
	request := CreateRequest{
		Name: input.Asset.Name, Code: input.Code, Type: models.AssetType(input.Asset.Type),
		Host: input.Asset.Host, Port: &port, Provider: provider,
		Metadata: map[string]any{"os_type": osName, "protocol": provider},
		Tags:     input.Asset.Tags, CredentialID: input.CredentialID,
	}
	if err := validateCreateRequest(request); err != nil {
		return 0, err
	}
	asset := &models.Asset{
		Name: request.Name, Code: request.Code, Type: request.Type, Host: request.Host, Port: request.Port,
		Provider: request.Provider, Metadata: normalizeMetadata(request.Metadata), Tags: normalizeTags(request.Tags),
		Status: models.AssetStatusEnabled, LastHealthStatus: models.AssetHealthUnknown,
		CreatedBy: &input.UserID, UpdatedBy: &input.UserID, GroupID: input.GroupID,
	}
	if err := tx.WithContext(ctx).Create(asset).Error; err != nil {
		return 0, err
	}
	if input.CredentialID != nil {
		// ImportService already holds the credential row lock. The existing
		// binding helper preserves the platform's relationship/AAD rules.
		if err := bindCredentialTx(ctx, tx, asset.ID, input.CredentialID); err != nil {
			return 0, err
		}
	}
	return asset.ID, nil
}

// Batch15AllowedAssetIDs implements the verified Batch 3 CanAccess policy in
// bulk: active superuser, creator, or assets.read. Keep this method in sync
// with CanAccess if the actual main branch has subsequently added ACL rules.
func (s *Service) Batch15AllowedAssetIDs(ctx context.Context, userID int64, ids []int64) ([]int64, error) {
	if userID <= 0 || len(ids) == 0 {
		return []int64{}, nil
	}
	user, err := s.users.GetByID(ctx, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return []int64{}, nil
	}
	if err != nil {
		return nil, err
	}
	if user == nil || user.Status != 1 {
		return []int64{}, nil
	}
	if user.IsSuperuser {
		var rows []struct{ ID int64 }
		err = s.assets.DB().WithContext(ctx).Raw("SELECT id FROM assets WHERE id IN ? AND deleted_at IS NULL", ids).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		out := make([]int64, 0, len(rows))
		for _, row := range rows {
			out = append(out, row.ID)
		}
		return out, nil
	}
	var rows []struct{ ID int64 }
	err = s.assets.DB().WithContext(ctx).Raw(`
		SELECT id FROM assets
		WHERE id IN ? AND deleted_at IS NULL
		  AND (created_by = ? OR group_id IN (SELECT group_id FROM user_asset_groups WHERE user_id = ?))
	`, ids, userID, userID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out, nil
}
