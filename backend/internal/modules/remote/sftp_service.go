package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/google/uuid"
)

const (
	DefaultMaxUploadBytes   int64 = 100 * 1024 * 1024
	DefaultMaxTextBytes     int64 = 1 * 1024 * 1024
	DefaultMaxDownloadBytes int64 = 1024 * 1024 * 1024
)

var (
	ErrSFTPPathInvalid          = errors.New("invalid remote file path")
	ErrSFTPFileTooLarge         = errors.New("remote file exceeds configured size limit")
	ErrSFTPDirectoryNotAllowed  = errors.New("operation is not allowed on a directory")
	ErrSFTPTextInvalid          = errors.New("file is not a valid UTF-8 text file")
	ErrSFTPFileExists           = errors.New("destination file already exists")
	ErrSFTPUnsupportedExtension = errors.New("file extension is not allowed for online editing")
	ErrSFTPTransferFailed       = errors.New("SFTP transfer failed")
)

type SFTPService struct {
	service *Service
	config  SFTPConfig
}

type SFTPDownload struct {
	Reader   io.ReadCloser
	Entry    remotegw.SFTPEntry
	MaxBytes int64
	Cleanup  func()
}

func NewSFTPService(
	service *Service,
	config SFTPConfig,
) *SFTPService {
	if config.MaxUploadBytes <= 0 {
		config.MaxUploadBytes = DefaultMaxUploadBytes
	}

	if config.MaxTextBytes <= 0 {
		config.MaxTextBytes = DefaultMaxTextBytes
	}

	if config.MaxDownloadBytes <= 0 {
		config.MaxDownloadBytes = DefaultMaxDownloadBytes
	}

	if config.MaxUploadBytes > 1024*1024*1024 {
		config.MaxUploadBytes = 1024 * 1024 * 1024
	}

	if config.MaxTextBytes > 10*1024*1024 {
		config.MaxTextBytes = 10 * 1024 * 1024
	}

	if config.MaxDownloadBytes > 10*1024*1024*1024 {
		config.MaxDownloadBytes = 10 * 1024 * 1024 * 1024
	}

	return &SFTPService{
		service: service,
		config:  config,
	}
}

func (s *SFTPService) open(
	ctx context.Context,
	userID int64,
	assetID int64,
) (remotegw.SFTPClient, func(), error) {
	if s.service == nil {
		return nil, nil, ErrRemoteGatewayUnavailable
	}

	if err := s.service.authorize(ctx, userID, assetID); err != nil {
		return nil, nil, err
	}

	gateway, cleanupGateway, err := s.service.connect(ctx, assetID)
	if err != nil {
		return nil, nil, err
	}

	client, err := gateway.OpenSFTP(ctx)
	if err != nil {
		cleanupGateway()
		return nil, nil, err
	}

	var closeOnce sync.Once

	cleanup := func() {
		closeOnce.Do(func() {
			_ = client.Close()
			cleanupGateway()
		})
	}

	return client, cleanup, nil
}

func NormalizeRemotePath(value string) (string, error) {
	if value == "" {
		return "/", nil
	}

	if len(value) > 4096 ||
		strings.ContainsRune(value, '\x00') ||
		strings.ContainsAny(value, "\r\n\\") {
		return "", ErrSFTPPathInvalid
	}

	for _, segment := range strings.Split(value, "/") {
		if segment == ".." {
			return "", ErrSFTPPathInvalid
		}
	}

	cleaned := path.Clean(value)

	if cleaned == "." {
		cleaned = "/"
	}

	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}

	if cleaned != "/" {
		cleaned = strings.TrimSuffix(cleaned, "/")
	}

	return cleaned, nil
}

func validateSFTPFileName(name string) error {
	if name == "" ||
		name == "." ||
		name == ".." ||
		len(name) > 255 ||
		strings.ContainsAny(name, "/\\\x00\r\n") {
		return ErrSFTPPathInvalid
	}

	return nil
}

func (s *SFTPService) List(
	ctx context.Context,
	userID int64,
	assetID int64,
	directory string,
) (*SFTPListResponse, error) {
	cleaned, err := NormalizeRemotePath(directory)
	if err != nil {
		return nil, err
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	entries, err := client.List(ctx, cleaned)
	if err != nil {
		return nil, fmt.Errorf("list remote directory: %w", err)
	}

	items := make([]SFTPFileResponse, 0, len(entries))

	for _, entry := range entries {
		items = append(items, SFTPFileResponse{
			Name:    entry.Name,
			Path:    entry.Path,
			Size:    entry.Size,
			IsDir:   entry.IsDir,
			Mode:    entry.Mode,
			ModTime: entry.ModTime,
		})
	}

	if err := s.service.writeAudit(
		ctx,
		userID,
		"remote.files.list",
		assetID,
		"success",
	); err != nil {
		return nil, errors.New("file listing completed but audit persistence failed")
	}

	return &SFTPListResponse{
		Path:  cleaned,
		Items: items,
		Total: len(items),
	}, nil
}

func (s *SFTPService) OpenDownload(
	ctx context.Context,
	userID int64,
	assetID int64,
	filePath string,
) (*SFTPDownload, error) {
	cleaned, err := NormalizeRemotePath(filePath)
	if err != nil || cleaned == "/" {
		return nil, ErrSFTPPathInvalid
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return nil, err
	}

	entry, err := client.Stat(ctx, cleaned)
	if err != nil {
		cleanup()
		return nil, err
	}

	if entry.IsDir {
		cleanup()
		return nil, ErrSFTPDirectoryNotAllowed
	}

	if entry.Size < 0 || entry.Size > s.config.MaxDownloadBytes {
		cleanup()
		return nil, ErrSFTPFileTooLarge
	}

	reader, err := client.Open(ctx, cleaned)
	if err != nil {
		cleanup()
		return nil, err
	}

	var closeOnce sync.Once

	return &SFTPDownload{
		Reader:   reader,
		Entry:    *entry,
		MaxBytes: s.config.MaxDownloadBytes,
		Cleanup: func() {
			closeOnce.Do(func() {
				_ = reader.Close()
				cleanup()
			})
		},
	}, nil
}

func (s *SFTPService) Upload(
	ctx context.Context,
	userID int64,
	assetID int64,
	directory string,
	filename string,
	reader io.Reader,
	expectedSize int64,
) (*SFTPUploadResponse, error) {
	if reader == nil {
		return nil, ErrSFTPTransferFailed
	}

	if err := validateSFTPFileName(filename); err != nil {
		return nil, err
	}

	if expectedSize < -1 ||
		(expectedSize >= 0 && expectedSize > s.config.MaxUploadBytes) {
		return nil, ErrSFTPFileTooLarge
	}

	cleanDirectory, err := NormalizeRemotePath(directory)
	if err != nil {
		return nil, err
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	target := path.Join(cleanDirectory, filename)

	if _, err := client.Stat(ctx, target); err == nil {
		return nil, ErrSFTPFileExists
	}

	tempName := "." + filename + "." + uuid.NewString() + ".upload"
	tempPath := path.Join(cleanDirectory, tempName)

	writer, err := client.Create(ctx, tempPath)
	if err != nil {
		return nil, fmt.Errorf("create temporary remote file: %w", err)
	}

	committed := false

	defer func() {
		if !committed {
			_ = client.Remove(context.Background(), tempPath)
		}
	}()

	written, copyErr := io.Copy(
		writer,
		io.LimitReader(reader, s.config.MaxUploadBytes+1),
	)

	closeErr := writer.Close()

	if copyErr != nil {
		return nil, fmt.Errorf("upload remote file: %w", copyErr)
	}

	if closeErr != nil {
		return nil, fmt.Errorf("close uploaded file: %w", closeErr)
	}

	if written > s.config.MaxUploadBytes {
		return nil, ErrSFTPFileTooLarge
	}

	if expectedSize >= 0 && expectedSize != written {
		return nil, errors.New("uploaded file size mismatch")
	}

	if _, err := client.Stat(ctx, target); err == nil {
		return nil, ErrSFTPFileExists
	}

	if err := client.Rename(ctx, tempPath, target); err != nil {
		return nil, fmt.Errorf("commit uploaded file: %w", err)
	}

	committed = true

	if err := s.service.writeAudit(
		ctx,
		userID,
		"remote.files.upload",
		assetID,
		"success",
	); err != nil {
		return nil, errors.New("upload completed but audit persistence failed")
	}

	return &SFTPUploadResponse{
		Path:     target,
		Name:     filename,
		Size:     written,
		Uploaded: true,
	}, nil
}

func (s *SFTPService) ReadText(
	ctx context.Context,
	userID int64,
	assetID int64,
	filePath string,
) (*SFTPTextResponse, error) {
	cleaned, err := NormalizeRemotePath(filePath)
	if err != nil || cleaned == "/" {
		return nil, ErrSFTPPathInvalid
	}

	if !allowedTextExtension(cleaned) {
		return nil, ErrSFTPUnsupportedExtension
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	entry, err := client.Stat(ctx, cleaned)
	if err != nil {
		return nil, err
	}

	if entry.IsDir {
		return nil, ErrSFTPDirectoryNotAllowed
	}

	if entry.Size < 0 || entry.Size > s.config.MaxTextBytes {
		return nil, ErrSFTPFileTooLarge
	}

	reader, err := client.Open(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	content, err := io.ReadAll(
		io.LimitReader(reader, s.config.MaxTextBytes+1),
	)
	if err != nil {
		return nil, err
	}

	if int64(len(content)) > s.config.MaxTextBytes {
		return nil, ErrSFTPFileTooLarge
	}

	if !utf8.Valid(content) {
		return nil, ErrSFTPTextInvalid
	}

	for _, value := range content {
		if value == 0 {
			return nil, ErrSFTPTextInvalid
		}
	}

	if err := s.service.writeAudit(
		ctx,
		userID,
		"remote.files.read",
		assetID,
		"success",
	); err != nil {
		return nil, errors.New("text file read completed but audit persistence failed")
	}

	return &SFTPTextResponse{
		Path:      cleaned,
		Content:   string(content),
		Size:      int64(len(content)),
		UpdatedAt: entry.ModTime,
	}, nil
}

func (s *SFTPService) WriteText(
	ctx context.Context,
	userID int64,
	assetID int64,
	filePath string,
	content string,
) error {
	cleaned, err := NormalizeRemotePath(filePath)
	if err != nil || cleaned == "/" {
		return ErrSFTPPathInvalid
	}

	if !allowedTextExtension(cleaned) {
		return ErrSFTPUnsupportedExtension
	}

	if int64(len(content)) > s.config.MaxTextBytes {
		return ErrSFTPFileTooLarge
	}

	if !utf8.ValidString(content) || strings.ContainsRune(content, '\x00') {
		return ErrSFTPTextInvalid
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return err
	}
	defer cleanup()

	info, err := client.Stat(ctx, cleaned)
	if err != nil {
		return err
	}

	if info.IsDir {
		return ErrSFTPDirectoryNotAllowed
	}

	if info.Size > s.config.MaxTextBytes {
		return ErrSFTPFileTooLarge
	}

	directory := path.Dir(cleaned)
	filename := path.Base(cleaned)

	tempName := "." + filename + "." + uuid.NewString() + ".edit"
	tempPath := path.Join(directory, tempName)

	writer, err := client.Create(ctx, tempPath)
	if err != nil {
		return err
	}

	committed := false

	defer func() {
		if !committed {
			_ = client.Remove(context.Background(), tempPath)
		}
	}()

	written, err := io.Copy(writer, strings.NewReader(content))
	closeErr := writer.Close()

	if err != nil {
		return err
	}

	if closeErr != nil {
		return closeErr
	}

	if written != int64(len(content)) {
		return ErrSFTPTransferFailed
	}

	if err := client.Rename(ctx, tempPath, cleaned); err != nil {
		return err
	}

	committed = true

	return s.service.writeAudit(
		ctx,
		userID,
		"remote.files.write",
		assetID,
		"success",
	)
}

func (s *SFTPService) Mkdir(
	ctx context.Context,
	userID int64,
	assetID int64,
	directory string,
) error {
	cleaned, err := NormalizeRemotePath(directory)
	if err != nil || cleaned == "/" {
		return ErrSFTPPathInvalid
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return err
	}
	defer cleanup()

	if err := client.Mkdir(ctx, cleaned); err != nil {
		return err
	}

	return s.service.writeAudit(
		ctx,
		userID,
		"remote.files.mkdir",
		assetID,
		"success",
	)
}

func (s *SFTPService) Rename(
	ctx context.Context,
	userID int64,
	assetID int64,
	oldPath string,
	newPath string,
) error {
	oldClean, err := NormalizeRemotePath(oldPath)
	if err != nil || oldClean == "/" {
		return ErrSFTPPathInvalid
	}

	newClean, err := NormalizeRemotePath(newPath)
	if err != nil || newClean == "/" {
		return ErrSFTPPathInvalid
	}

	if oldClean == newClean {
		return errors.New("source and destination are identical")
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return err
	}
	defer cleanup()

	if _, err := client.Stat(ctx, oldClean); err != nil {
		return err
	}

	if _, err := client.Stat(ctx, newClean); err == nil {
		return ErrSFTPFileExists
	}

	if err := client.Rename(ctx, oldClean, newClean); err != nil {
		return err
	}

	return s.service.writeAudit(
		ctx,
		userID,
		"remote.files.rename",
		assetID,
		"success",
	)
}

func (s *SFTPService) Delete(
	ctx context.Context,
	userID int64,
	assetID int64,
	filePath string,
) error {
	cleaned, err := NormalizeRemotePath(filePath)
	if err != nil || cleaned == "/" {
		return ErrSFTPPathInvalid
	}

	client, cleanup, err := s.open(ctx, userID, assetID)
	if err != nil {
		return err
	}
	defer cleanup()

	entry, err := client.Stat(ctx, cleaned)
	if err != nil {
		return err
	}

	if entry.IsDir {
		return ErrSFTPDirectoryNotAllowed
	}

	if err := client.Remove(ctx, cleaned); err != nil {
		return err
	}

	return s.service.writeAudit(
		ctx,
		userID,
		"remote.files.delete",
		assetID,
		"success",
	)
}

func allowedTextExtension(filePath string) bool {
	if strings.EqualFold(path.Base(filePath), "sshd_config") {
		return true
	}

	switch strings.ToLower(path.Ext(filePath)) {
	case ".conf",
		".ini",
		".yaml",
		".yml",
		".json",
		".toml",
		".xml",
		".txt",
		".log",
		".sh",
		".service",
		".env",
		".properties",
		".md",
		".html",
		".css",
		".js",
		".ts",
		".lua",
		".go",
		".php":
		return true
	default:
		return false
	}
}

func validateUploadSize(
	size int64,
	maximum int64,
) error {
	if size < 0 || maximum <= 0 || size > maximum {
		return ErrSFTPFileTooLarge
	}

	return nil
}
