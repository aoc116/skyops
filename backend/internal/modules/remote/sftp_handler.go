package remote

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	sshprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote/ssh"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

const multipartOverheadLimit int64 = 1024 * 1024

type SFTPHandler struct {
	service *SFTPService
}

func NewSFTPHandler(service *SFTPService) *SFTPHandler {
	return &SFTPHandler{
		service: service,
	}
}

func (h *SFTPHandler) List(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.List(
		c.Request.Context(),
		userID,
		assetID,
		c.DefaultQuery("path", "/"),
	)

	if err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *SFTPHandler) Download(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	filePath := c.Query("path")

	download, err := h.service.OpenDownload(
		c.Request.Context(),
		userID,
		assetID,
		filePath,
	)

	if err != nil {
		writeSFTPError(c, err)
		return
	}

	defer download.Cleanup()

	filename := path.Base(download.Entry.Path)

	disposition, err := safeContentDisposition(filename)
	if err != nil {
		response.BadRequest(c, "invalid download filename")
		return
	}

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", disposition)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Length", strconv.FormatInt(download.Entry.Size, 10))

	c.Status(http.StatusOK)

	_, copyErr := io.CopyN(
		c.Writer,
		download.Reader,
		download.Entry.Size,
	)

	if copyErr != nil && copyErr != io.EOF {
		if c.Request.Context().Err() == nil {
			if h.service.service != nil &&
				h.service.service.audit != nil {
				_ = h.service.service.writeAudit(
					c.Request.Context(),
					userID,
					"remote.files.download",
					assetID,
					"failed",
				)
			}
		}
		return
	}

	if h.service.service != nil {
		_ = h.service.service.writeAudit(
			c.Request.Context(),
			userID,
			"remote.files.download",
			assetID,
			"success",
		)
	}
}

func (h *SFTPHandler) Upload(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	maximum := h.service.config.MaxUploadBytes

	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		maximum+multipartOverheadLimit,
	)

	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.BadRequest(c, "invalid multipart request")
		return
	}

	directory := "/"
	fileUploaded := false

	for {
		part, err := reader.NextPart()

		if err == io.EOF {
			break
		}

		if err != nil {
			response.BadRequest(c, "multipart parsing failed")
			return
		}

		if part.FileName() == "" {
			fieldName := part.FormName()

			if fieldName == "path" {
				value, readErr := io.ReadAll(
					io.LimitReader(part, 4097),
				)

				if readErr != nil || len(value) > 4096 {
					_ = part.Close()
					response.BadRequest(c, "invalid upload directory")
					return
				}

				directory = string(value)

				if _, pathErr := NormalizeRemotePath(directory); pathErr != nil {
					_ = part.Close()
					response.BadRequest(c, "invalid upload directory")
					return
				}
			}

			_ = part.Close()
			continue
		}

		if fileUploaded {
			_ = part.Close()
			response.BadRequest(c, "only one file can be uploaded per request")
			return
		}

		filename := part.FileName()

		result, uploadErr := h.service.Upload(
			c.Request.Context(),
			userID,
			assetID,
			directory,
			filename,
			part,
			-1,
		)

		_ = part.Close()

		if uploadErr != nil {
			writeSFTPError(c, uploadErr)
			return
		}

		fileUploaded = true

		response.Created(c, result)
		return
	}

	if !fileUploaded {
		response.BadRequest(c, "upload file is required")
		return
	}
}

func (h *SFTPHandler) ReadText(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ReadText(
		c.Request.Context(),
		userID,
		assetID,
		c.Query("path"),
	)

	if err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *SFTPHandler) WriteText(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request SFTPWriteTextRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid text file request")
		return
	}

	if int64(len(request.Content)) > h.service.config.MaxTextBytes {
		response.BadRequest(c, "text file exceeds size limit")
		return
	}

	if err := h.service.WriteText(
		c.Request.Context(),
		userID,
		assetID,
		request.Path,
		request.Content,
	); err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, gin.H{
		"saved": true,
	})
}

func (h *SFTPHandler) Mkdir(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request SFTPMkdirRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid directory request")
		return
	}

	if err := h.service.Mkdir(
		c.Request.Context(),
		userID,
		assetID,
		request.Path,
	); err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, gin.H{
		"created": true,
	})
}

func (h *SFTPHandler) Rename(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request SFTPRenameRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid rename request")
		return
	}

	if err := h.service.Rename(
		c.Request.Context(),
		userID,
		assetID,
		request.OldPath,
		request.NewPath,
	); err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, gin.H{
		"renamed": true,
	})
}

func (h *SFTPHandler) Delete(c *gin.Context) {
	assetID, ok := parseSFTPAssetID(c)
	if !ok {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := sftpUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	filePath := c.Query("path")

	if filePath == "" {
		var request SFTPDeleteRequest

		if err := c.ShouldBindJSON(&request); err == nil {
			filePath = request.Path
		}
	}

	if err := h.service.Delete(
		c.Request.Context(),
		userID,
		assetID,
		filePath,
	); err != nil {
		writeSFTPError(c, err)
		return
	}

	response.Success(c, gin.H{
		"deleted": true,
	})
}

func safeContentDisposition(filename string) (string, error) {
	filename = strings.TrimSpace(filename)

	if filename == "" ||
		filename == "." ||
		filename == ".." ||
		strings.ContainsAny(filename, "\r\n\x00/\\") {
		return "", errors.New("invalid filename")
	}

	if len(filename) > 255 {
		return "", errors.New("filename too long")
	}

	return mime.FormatMediaType(
		"attachment",
		map[string]string{
			"filename": filename,
		},
	), nil
}

func parseSFTPAssetID(c *gin.Context) (int64, bool) {
	value, err := strconv.ParseInt(
		c.Param("asset_id"),
		10,
		64,
	)

	return value, err == nil && value > 0
}

func sftpUserID(c *gin.Context) (int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, false
	}

	id, ok := value.(int64)

	return id, ok && id > 0
}

func writeSFTPError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrRemoteAccessDenied):
		response.Forbidden(c, "remote file access denied")

	case errors.Is(err, ErrRemoteCredentialMissing):
		response.BadRequest(c, "SSH credential is not configured")

	case errors.Is(err, ErrSFTPPathInvalid):
		response.BadRequest(c, "invalid remote file path")

	case errors.Is(err, ErrSFTPFileTooLarge):
		response.BadRequest(c, "file exceeds configured size limit")

	case errors.Is(err, ErrSFTPDirectoryNotAllowed):
		response.BadRequest(c, "operation is not allowed on a directory")

	case errors.Is(err, ErrSFTPTextInvalid):
		response.BadRequest(c, "file is not valid UTF-8 text")

	case errors.Is(err, ErrSFTPUnsupportedExtension):
		response.BadRequest(c, "file extension is not allowed for online editing")

	case errors.Is(err, ErrSFTPFileExists):
		response.Conflict(c, "destination already exists")

	case errors.Is(err, sshprovider.ErrSFTPPathEscape):
		response.Forbidden(c, "path traversal rejected")

	default:
		response.InternalError(c, "remote file operation failed")
	}
}
