package assets

import (
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

type CreateAssetGroupRequest struct {
	Name        string `json:"name" binding:"required,max=100"`
	Description string `json:"description"`
	Color       string `json:"color"`
	SortOrder   int    `json:"sort_order"`
}

type UpdateAssetGroupRequest struct {
	Name        string `json:"name" binding:"required,max=100"`
	Description string `json:"description"`
	Color       string `json:"color"`
	SortOrder   int    `json:"sort_order"`
}

type AssetGroupResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	SortOrder   int    `json:"sort_order"`
	AssetCount  int64  `json:"asset_count"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type AssetGroupListResponse struct {
	Groups         []AssetGroupResponse `json:"groups"`
	TotalCount     int64                `json:"total_count"`
	UngroupedCount int64                `json:"ungrouped_count"`
}

type BatchGroupRequest struct {
	AssetIDs []int64 `json:"asset_ids" binding:"required,min=1,max=1000"`
	GroupID  *int64  `json:"group_id"`
}

type BatchGroupResponse struct {
	UpdatedCount int64  `json:"updated_count"`
	GroupID      *int64 `json:"group_id"`
}

func normalizeAssetGroupName(value string) string {
	return strings.TrimSpace(value)
}

func normalizeAssetGroupColor(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "#3478f6"
	}
	return strings.ToLower(value)
}

func validateAssetGroupRequest(name string, color string) error {
	name = normalizeAssetGroupName(name)
	color = normalizeAssetGroupColor(color)

	if name == "" || len([]rune(name)) > 100 {
		return ErrAssetGroupInvalid
	}

	if !validAssetGroupColor(color) {
		return ErrAssetGroupInvalid
	}

	return nil
}

func validAssetGroupColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}

	for _, char := range value[1:] {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}

	return true
}

func toAssetGroupResponse(group models.AssetGroup, count int64) AssetGroupResponse {
	return AssetGroupResponse{
		ID:          group.ID,
		Name:        group.Name,
		Description: group.Description,
		Color:       group.Color,
		SortOrder:   group.SortOrder,
		AssetCount:  count,
		CreatedAt:   group.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:   group.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}
