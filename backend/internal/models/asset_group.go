package models

import "time"

type AssetGroup struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Name        string    `gorm:"size:100;not null;uniqueIndex" json:"name"`
	Description string    `gorm:"type:text;not null;default:''" json:"description"`
	Color       string    `gorm:"size:32;not null;default:#3478f6" json:"color"`
	SortOrder   int       `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (AssetGroup) TableName() string {
	return "asset_groups"
}

type AssetGroupSummary struct {
	AssetGroup

	AssetCount int64 `gorm:"column:asset_count" json:"asset_count"`
}

type AssetGroupStatistics struct {
	Groups         []AssetGroupSummary `json:"groups"`
	TotalCount     int64               `json:"total_count"`
	UngroupedCount int64               `json:"ungrouped_count"`
}

type AssetGroupFilter struct {
	GroupID   *int64
	Ungrouped bool
}
