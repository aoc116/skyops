package credentials

import "time"

type CreateRequest struct {
	Name           string `json:"name" binding:"required,max=128"`
	CredentialType string `json:"credential_type" binding:"required"`
	Username       string `json:"username" binding:"max=128"`
	AssetID        *int64 `json:"asset_id"`
	Secret         string `json:"secret" binding:"required"`
}

type UpdateRequest struct {
	Name           string `json:"name" binding:"required,max=128"`
	CredentialType string `json:"credential_type" binding:"required"`
	Username       string `json:"username" binding:"max=128"`
	AssetID        *int64 `json:"asset_id"`
	Secret         string `json:"secret" binding:"required"`
}

type CredentialResponse struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	CredentialType   string     `json:"credential_type"`
	Username         string     `json:"username"`
	AssetID          *int64     `json:"asset_id,omitempty"`
	Status           int16      `json:"status"`
	SecretConfigured bool       `json:"secret_configured"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	LastUsedAt       *time.Time `json:"last_used_at,omitempty"`
}

type ListResponse struct {
	Items      []CredentialResponse `json:"items"`
	Pagination Pagination           `json:"pagination"`
}

type Pagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}
