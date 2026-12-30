package remote

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeRemotePath(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "root",
			input: "/",
			want:  "/",
		},
		{
			name:  "absolute path",
			input: "/etc/nginx/nginx.conf",
			want:  "/etc/nginx/nginx.conf",
		},
		{
			name:  "relative path",
			input: "etc/nginx/nginx.conf",
			want:  "/etc/nginx/nginx.conf",
		},
		{
			name:  "clean redundant separators",
			input: "/etc//nginx///conf/",
			want:  "/etc/nginx/conf",
		},
		{
			name:    "parent traversal",
			input:   "/etc/../root/.ssh",
			wantErr: true,
		},
		{
			name:    "relative traversal",
			input:   "../../etc/passwd",
			wantErr: true,
		},
		{
			name:    "null byte",
			input:   "/etc/passwd\x00",
			wantErr: true,
		},
		{
			name:    "backslash",
			input:   `C:\Windows\system.ini`,
			wantErr: true,
		},
		{
			name:    "newline",
			input:   "/etc/passwd\n",
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := NormalizeRemotePath(test.input)

			if test.wantErr {
				if err == nil {
					t.Fatal("expected path validation error")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if result != test.want {
				t.Fatalf(
					"expected %q, got %q",
					test.want,
					result,
				)
			}
		})
	}
}

func TestValidateSFTPFileName(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{
			name:  "normal filename",
			value: "nginx.conf",
		},
		{
			name:  "unicode filename",
			value: "配置文件.conf",
		},
		{
			name:    "empty",
			value:   "",
			wantErr: true,
		},
		{
			name:    "parent",
			value:   "..",
			wantErr: true,
		},
		{
			name:    "slash",
			value:   "../passwd",
			wantErr: true,
		},
		{
			name:    "backslash",
			value:   `..\passwd`,
			wantErr: true,
		},
		{
			name:    "null byte",
			value:   "test\x00.conf",
			wantErr: true,
		},
		{
			name:    "newline",
			value:   "test\r\n.conf",
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSFTPFileName(test.value)

			if test.wantErr && err == nil {
				t.Fatal("expected filename validation error")
			}

			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateUploadSize(t *testing.T) {
	const maximum int64 = 100 * 1024 * 1024

	tests := []struct {
		name    string
		size    int64
		maximum int64
		wantErr bool
	}{
		{
			name:    "empty file",
			size:    0,
			maximum: maximum,
		},
		{
			name:    "normal file",
			size:    1024,
			maximum: maximum,
		},
		{
			name:    "exact maximum",
			size:    maximum,
			maximum: maximum,
		},
		{
			name:    "exceeds maximum",
			size:    maximum + 1,
			maximum: maximum,
			wantErr: true,
		},
		{
			name:    "negative size",
			size:    -1,
			maximum: maximum,
			wantErr: true,
		},
		{
			name:    "invalid maximum",
			size:    1024,
			maximum: 0,
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateUploadSize(
				test.size,
				test.maximum,
			)

			if test.wantErr && err == nil {
				t.Fatal("expected size validation error")
			}

			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestAllowedTextExtension(t *testing.T) {
	allowed := []string{
		"/etc/nginx/nginx.conf",
		"/etc/ssh/sshd_config",
		"/etc/systemd/system/example.service",
		"/opt/app/config.yaml",
		"/opt/app/config.json",
		"/opt/app/config.toml",
		"/opt/app/config.ini",
		"/opt/app/start.sh",
		"/opt/app/app.go",
		"/opt/app/index.php",
	}

	for _, value := range allowed {
		if !allowedTextExtension(value) {
			t.Errorf("expected extension to be allowed: %s", value)
		}
	}

	rejected := []string{
		"/opt/app/archive.zip",
		"/opt/app/image.png",
		"/opt/app/database.db",
		"/opt/app/application.exe",
		"/opt/app/private.pem",
		"/opt/app/private.key",
	}

	for _, value := range rejected {
		if allowedTextExtension(value) {
			t.Errorf("expected extension to be rejected: %s", value)
		}
	}
}

func TestSafeContentDisposition(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{
			name:  "normal",
			value: "nginx.conf",
		},
		{
			name:  "unicode",
			value: "配置文件.conf",
		},
		{
			name:    "empty",
			value:   "",
			wantErr: true,
		},
		{
			name:    "path traversal",
			value:   "../passwd",
			wantErr: true,
		},
		{
			name:    "header injection",
			value:   "file.txt\r\nX-Test: injected",
			wantErr: true,
		},
		{
			name:    "slash",
			value:   "a/b.txt",
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := safeContentDisposition(test.value)

			if test.wantErr {
				if err == nil {
					t.Fatal("expected filename error")
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !strings.HasPrefix(result, "attachment;") {
				t.Fatalf("unexpected disposition: %s", result)
			}
		})
	}
}

func TestSFTPServiceConfigLimits(t *testing.T) {
	service := NewSFTPService(
		nil,
		SFTPConfig{},
	)

	if service.config.MaxUploadBytes != DefaultMaxUploadBytes {
		t.Fatal("unexpected upload default")
	}

	if service.config.MaxTextBytes != DefaultMaxTextBytes {
		t.Fatal("unexpected text default")
	}

	if service.config.MaxDownloadBytes != DefaultMaxDownloadBytes {
		t.Fatal("unexpected download default")
	}
}

func TestSFTPServiceConfigUpperBounds(t *testing.T) {
	service := NewSFTPService(
		nil,
		SFTPConfig{
			MaxUploadBytes:   2 * 1024 * 1024 * 1024,
			MaxTextBytes:     20 * 1024 * 1024,
			MaxDownloadBytes: 20 * 1024 * 1024 * 1024,
		},
	)

	if service.config.MaxUploadBytes != 1024*1024*1024 {
		t.Fatal("upload upper bound not applied")
	}

	if service.config.MaxTextBytes != 10*1024*1024 {
		t.Fatal("text upper bound not applied")
	}

	if service.config.MaxDownloadBytes != 10*1024*1024*1024 {
		t.Fatal("download upper bound not applied")
	}
}

func TestNormalizeRemotePathRejectsLongPath(t *testing.T) {
	value := "/" + strings.Repeat("a", 4096)

	_, err := NormalizeRemotePath(value)

	if !errors.Is(err, ErrSFTPPathInvalid) {
		t.Fatalf("expected invalid path error, got %v", err)
	}
}
