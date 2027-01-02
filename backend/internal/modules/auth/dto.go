package auth

import "time"

type LoginRequest struct {
	Username string `json:"username" binding:"required,max=64"`
	Password string `json:"password" binding:"required,min=1,max=1024"`
}

type MFAVerifyRequest struct {
	MFAToken string `json:"mfa_token" binding:"required"`
	Code     string `json:"code" binding:"required,len=6"`
}

type MFAConfirmRequest struct {
	Code string `json:"code" binding:"required,len=6"`
}

type MFADisableRequest struct {
	Password string `json:"password" binding:"required"`
	Code     string `json:"code" binding:"required,len=6"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type LogoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=12,max=1024"`
}

type UserResponse struct {
	SecondaryPasswordConfigured bool       `json:"secondary_password_configured"`
	ID                          int64      `json:"id"`
	Username                    string     `json:"username"`
	Email                       *string    `json:"email,omitempty"`
	DisplayName                 string     `json:"display_name"`
	Status                      int16      `json:"status"`
	IsSuperuser                 bool       `json:"is_superuser"`
	Roles                       []string   `json:"roles"`
	Permissions                 []string   `json:"permissions"`
	TOTPEnabled                 bool       `json:"totp_enabled"`
	CreatedAt                   time.Time  `json:"created_at"`
	LastLoginAt                 *time.Time `json:"last_login_at,omitempty"`
}

type AuthResponse struct {
	User        UserResponse `json:"user"`
	Tokens      any          `json:"tokens,omitempty"`
	MFARequired bool         `json:"mfa_required,omitempty"`
	MFAToken    string       `json:"mfa_token,omitempty"`
}
