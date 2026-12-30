package remote

import "time"

type SFTPListRequest struct {
	Path string `form:"path"`
}

type SFTPFileResponse struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

type SFTPListResponse struct {
	Path  string             `json:"path"`
	Items []SFTPFileResponse `json:"items"`
	Total int                `json:"total"`
}

type SFTPUploadResponse struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Uploaded bool   `json:"uploaded"`
}

type SFTPMkdirRequest struct {
	Path string `json:"path" binding:"required,max=4096"`
}

type SFTPRenameRequest struct {
	OldPath string `json:"old_path" binding:"required,max=4096"`
	NewPath string `json:"new_path" binding:"required,max=4096"`
}

type SFTPDeleteRequest struct {
	Path string `json:"path" binding:"required,max=4096"`
}

type SFTPTextResponse struct {
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SFTPWriteTextRequest struct {
	Path    string `json:"path" binding:"required,max=4096"`
	Content string `json:"content"`
}

type SFTPConfig struct {
	MaxUploadBytes   int64
	MaxTextBytes     int64
	MaxDownloadBytes int64
}
