package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	hardeningmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/hardening"
	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	sshprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote/ssh"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

type hardeningAssetAdapter struct {
	assets *assetmodule.Service
	repo   *repository.AssetRepository
}

func (a hardeningAssetAdapter) CanAccess(ctx context.Context, userID int64, assetID int64) (bool, error) {
	return a.assets.CanAccess(ctx, userID, assetID)
}

func (a hardeningAssetAdapter) GetHardeningAsset(ctx context.Context, assetID int64) (*hardeningmodule.HardeningAsset, error) {
	asset, err := a.assets.Get(ctx, assetID)
	if errors.Is(err, assetmodule.ErrAssetNotFound) {
		return nil, hardeningmodule.ErrHardeningAssetInvalid
	}
	if err != nil {
		return nil, err
	}

	port := 0
	if asset.Port != nil {
		port = *asset.Port
	}

	credentialID := int64(0)
	if asset.CredentialID != nil {
		credentialID = *asset.CredentialID
	}

	osType := models.HardeningOSLinux
	if asset.Type == models.AssetTypeRDPServer ||
		strings.EqualFold(metadataText(asset.Metadata, "os"), "windows") ||
		strings.EqualFold(metadataText(asset.Metadata, "os_type"), "windows") {
		osType = models.HardeningOSWindows
	}

	sshPort := 22
	if raw := metadataText(asset.Metadata, "windows_ssh_port"); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 && parsed <= 65535 {
			sshPort = parsed
		}
	} else if value, ok := asset.Metadata["windows_ssh_port"].(float64); ok && value > 0 && value <= 65535 {
		sshPort = int(value)
	}

	username := metadataText(asset.Metadata, "ssh_username")
	if osType == models.HardeningOSWindows {
		if rdpUser := metadataText(asset.Metadata, "rdp_username"); rdpUser != "" {
			username = rdpUser
		}
	}
	if username == "" {
		username = "root"
	}

	groupName := metadataText(asset.Metadata, "group")
	if groupName == "" && len(asset.Tags) > 0 {
		groupName = asset.Tags[0]
	}

	return &hardeningmodule.HardeningAsset{
		ID:           asset.ID,
		Name:         asset.Name,
		Type:         string(asset.Type),
		OSType:       osType,
		Host:         asset.Host,
		Port:         port,
		CredentialID: credentialID,
		GroupName:    groupName,
		Username:     username,
		SSHPort:      sshPort,
	}, nil
}

func (a hardeningAssetAdapter) UpdateHardeningPort(ctx context.Context, assetID int64, port int) error {
	return a.repo.DB().WithContext(ctx).
		Model(&models.Asset{}).
		Where("id = ?", assetID).
		Updates(map[string]any{
			"port":       port,
			"updated_at": time.Now().UTC(),
		}).Error
}

type hardeningCredentialAdapter struct {
	credentials interface {
		DecryptForAsset(context.Context, int64, int64) ([]byte, error)
	}
	repo      *repository.CredentialRepository
	encryptor *security.AESGCM
}

func (a hardeningCredentialAdapter) DecryptForAsset(ctx context.Context, credentialID int64, assetID int64) ([]byte, error) {
	return a.credentials.DecryptForAsset(ctx, credentialID, assetID)
}

func (a hardeningCredentialAdapter) UpdatePasswordForAsset(
	ctx context.Context,
	credentialID int64,
	assetID int64,
	password []byte,
) error {
	credential, err := a.repo.GetByID(ctx, credentialID)
	if err != nil {
		return err
	}

	if credential.AssetID == nil || *credential.AssetID != assetID {
		return errors.New("credential is not bound to asset")
	}

	return a.repo.UpdateEncrypted(ctx, credential, func(id int64) ([]byte, []byte, error) {
		return a.encryptor.Encrypt(password, security.EncryptionContext{
			CredentialID:   id,
			AssetID:        assetID,
			CredentialType: credential.CredentialType,
			KeyVersion:     credential.KeyVersion,
		})
	})
}

type hardeningRemoteAdapter struct {
	assets      hardeningAssetAdapter
	credentials hardeningCredentialAdapter
	repo        *repository.CredentialRepository
}

func (a hardeningRemoteAdapter) Execute(
	ctx context.Context,
	assetID int64,
	port int,
	command string,
	stdin []byte,
) (string, error) {
	return a.ExecuteWithPasswordOverride(ctx, assetID, port, command, stdin, nil)
}

var _ hardeningmodule.HardeningPasswordOverrideExecutor = hardeningRemoteAdapter{}

func (a hardeningRemoteAdapter) ExecuteWithPasswordOverride(ctx context.Context, assetID int64, port int, command string, stdin, passwordOverride []byte) (string, error) {
	client, cleanup, err := a.connect(ctx, assetID, port, passwordOverride)
	if err != nil {
		return "", err
	}
	defer cleanup()

	result, err := client.ExecInput(ctx, command, stdin)
	if err != nil {
		return "", err
	}

	output := result.Stdout
	if result.Stderr != "" {
		output += "\n" + result.Stderr
	}

	if result.ExitCode != 0 {
		return output, fmt.Errorf("remote command exited with status %d", result.ExitCode)
	}

	return output, nil
}

func (a hardeningRemoteAdapter) VerifySSH(
	ctx context.Context,
	asset *hardeningmodule.HardeningAsset,
	port int,
	password []byte,
) error {
	client, cleanup, err := a.connect(ctx, asset.ID, port, password)
	if err != nil {
		return err
	}
	defer cleanup()

	result, err := client.Exec(ctx, "printf HARDENING_SSH_OK")
	if err != nil {
		return err
	}
	if result.ExitCode != 0 || !strings.Contains(result.Stdout, "HARDENING_SSH_OK") {
		return errors.New("SSH verification command failed")
	}
	return nil
}

func (a hardeningRemoteAdapter) VerifySSHWithExistingCredential(
	ctx context.Context,
	asset *hardeningmodule.HardeningAsset,
	port int,
) error {
	return a.VerifySSH(ctx, asset, port, nil)
}

func (a hardeningRemoteAdapter) VerifyRDP(
	ctx context.Context,
	host string,
	port int,
	timeout time.Duration,
) error {
	if err := hardeningmodule.ValidateWindowsProbeAddress(host, port); err != nil {
		return err
	}

	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return err
	}
	return conn.Close()
}

func (a hardeningRemoteAdapter) GetPlatformSourceIP(
	ctx context.Context,
	asset *hardeningmodule.HardeningAsset,
) (string, error) {
	port := asset.Port
	if asset.OSType == models.HardeningOSWindows {
		port = 22
		if asset.SSHPort > 0 {
			port = asset.SSHPort
		}
	}

	output, err := a.Execute(ctx, asset.ID, port, "printf '%s\\n' \"$SSH_CONNECTION\"", nil)
	if err != nil {
		return "", err
	}

	return hardeningmodule.ParseSSHConnectionSource(strings.TrimSpace(output))
}

func (a hardeningRemoteAdapter) connect(
	ctx context.Context,
	assetID int64,
	port int,
	passwordOverride []byte,
) (*sshprovider.Client, func(), error) {
	asset, err := a.assets.GetHardeningAsset(ctx, assetID)
	if err != nil {
		return nil, nil, err
	}

	credential, err := a.repo.GetByID(ctx, asset.CredentialID)
	if err != nil {
		return nil, nil, err
	}

	config := remotegw.ConnectionConfig{
		AssetID:        assetID,
		Host:           asset.Host,
		Port:           port,
		Username:       asset.Username,
		ConnectTimeout: 10 * time.Second,
	}

	if passwordOverride != nil {
		config.AuthType = "password"
		config.Password = append([]byte(nil), passwordOverride...)
	} else {
		secret, decryptErr := a.credentials.DecryptForAsset(ctx, asset.CredentialID, assetID)
		if decryptErr != nil {
			return nil, nil, decryptErr
		}

		switch credential.CredentialType {
		case "ssh_private_key":
			config.AuthType = "private_key"
			config.PrivateKey = secret
		default:
			config.AuthType = "password"
			config.Password = secret
		}
	}

	defer clear(config.Password)
	defer clear(config.PrivateKey)
	client := sshprovider.NewClient()
	if err := client.Connect(ctx, config); err != nil {
		_ = client.Close()
		return nil, nil, err
	}

	return client, func() { _ = client.Close() }, nil
}

type hardeningAuditAdapter struct {
	audit *repository.AuditRepository
}

func (a hardeningAuditAdapter) RecordHardeningAudit(
	ctx context.Context,
	userID int64,
	assetID int64,
	action string,
	result string,
	details map[string]any,
) error {
	id := userID
	return a.audit.CreateAuditLog(ctx, security.AuditRecord{
		UserID:        &id,
		Action:        action,
		ResourceType:  "hardening",
		ResourceID:    fmt.Sprintf("%d", assetID),
		RequestMethod: "HARDENING",
		RequestPath:   "/api/v1/hardening",
		Result:        result,
	})
}

type hardeningCommitter struct {
	db        *gorm.DB
	encryptor *security.AESGCM
}

func (c hardeningCommitter) CommitConfirmedHardening(
	ctx context.Context,
	assetID int64,
	credentialID int64,
	targetPort int,
	newPassword []byte,
	updatePassword bool,
	jobID int64,
) error {
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return c.CommitConfirmedHardeningTx(ctx, tx, assetID, credentialID, targetPort, newPassword, updatePassword, jobID)
	})
}

func (c hardeningCommitter) CommitConfirmedHardeningTx(
	ctx context.Context,
	tx *gorm.DB,
	assetID int64,
	credentialID int64,
	targetPort int,
	newPassword []byte,
	updatePassword bool,
	jobID int64,
) error {
	tx = tx.WithContext(ctx)
	assetUpdates := map[string]any{"port": targetPort, "updated_at": time.Now().UTC()}
	if updatePassword {
		var credential models.Credential
		if err := tx.Where("asset_id = ? AND status = 1", assetID).First(&credential, credentialID).Error; err != nil {
			return err
		}

		// Do not overwrite an SSH key with password bytes. Insert a new
		// asset-bound password record in this transaction to obtain its AAD ID.
		if credential.CredentialType == "ssh_private_key" {
			credential = models.Credential{
				Name:           fmt.Sprintf("SSH root · %d · %d", assetID, jobID),
				CredentialType: "ssh_password", Username: "root", AssetID: &assetID,
				Ciphertext: []byte{}, Nonce: make([]byte, 12), KeyVersion: credential.KeyVersion,
				CreatedBy: credential.CreatedBy, Status: 1,
			}
			if err := tx.Create(&credential).Error; err != nil {
				return err
			}
			assetUpdates["credential_id"] = credential.ID
		}
		ciphertext, nonce, err := c.encryptor.Encrypt(newPassword, security.EncryptionContext{
			CredentialID:   credential.ID,
			AssetID:        assetID,
			CredentialType: credential.CredentialType,
			KeyVersion:     credential.KeyVersion,
		})
		if err != nil {
			return err
		}

		if err := tx.Model(&models.Credential{}).
			Where("id = ?", credential.ID).
			Updates(map[string]any{
				"ciphertext": ciphertext,
				"nonce":      nonce,
				"updated_at": time.Now().UTC(),
			}).Error; err != nil {
			return err
		}
	}

	updated := tx.Model(&models.Asset{}).Where("id = ? AND credential_id = ?", assetID, credentialID).Updates(assetUpdates)
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return hardeningmodule.ErrHardeningCredential
	}

	now := time.Now().UTC()
	updates := map[string]any{
		"status":             models.HardeningConfirmed,
		"credential_synced":  true,
		"asset_port_synced":  true,
		"rollback_available": false,
		"confirmed_at":       now,
		"finished_at":        now,
		"updated_at":         now,
		"error_message":      "",
	}
	if updatePassword {
		updates["password_changed"] = true
	}

	result := tx.Model(&models.HardeningJob{}).
		Where("id = ?", jobID).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return repository.ErrHardeningJobNotFound
	}

	return nil
}

func metadataText(metadata map[string]any, key string) string {
	if metadata == nil {
		return ""
	}
	value, ok := metadata[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}
