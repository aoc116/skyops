package models

import "time"

type Role struct {
	ID          int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name        string     `gorm:"size:64;not null" json:"name"`
	Code        string     `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Description string     `json:"description"`
	IsSystem    bool       `gorm:"default:false" json:"is_system"`
	Status      int16      `gorm:"default:1" json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	DeletedAt   *time.Time `json:"-"`
}

func (Role) TableName() string {
	return "roles"
}

type Permission struct {
	ID          int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Code        string    `gorm:"size:128;uniqueIndex;not null" json:"code"`
	Resource    string    `gorm:"size:64;not null" json:"resource"`
	Action      string    `gorm:"size:64;not null" json:"action"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

func (Permission) TableName() string {
	return "permissions"
}
