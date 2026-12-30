package bootstrap

import (
	"context"
	"errors"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/gorm"
)

type AssetGroupAuditAdapter struct {
	Write func(
		ctx context.Context,
		tx *gorm.DB,
		operatorID int64,
		action string,
		groupID int64,
		details map[string]any,
	) error
}

func (a *AssetGroupAuditAdapter) RecordAssetGroupEvent(
	ctx context.Context,
	tx *gorm.DB,
	operatorID int64,
	action string,
	groupID int64,
	details map[string]any,
) error {
	if a == nil || a.Write == nil {
		return errors.New("asset group audit adapter unavailable")
	}

	return a.Write(ctx, tx, operatorID, action, groupID, details)
}

func newAssetGroupAuditAdapter() *AssetGroupAuditAdapter {
	return &AssetGroupAuditAdapter{
		Write: func(
			ctx context.Context,
			tx *gorm.DB,
			operatorID int64,
			action string,
			groupID int64,
			details map[string]any,
		) error {
			if tx == nil {
				return errors.New("asset group audit transaction unavailable")
			}

			var userID *int64
			if operatorID > 0 {
				userID = &operatorID
			}

			if details == nil {
				details = map[string]any{}
			}

			log := models.AuditLog{
				UserID:       userID,
				Action:       action,
				ResourceType: "asset_group",
				ResourceID:   strconv.FormatInt(groupID, 10),
				RequestData:  details,
				Result:       "success",
			}

			return tx.WithContext(ctx).Create(&log).Error
		},
	}
}
