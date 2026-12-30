package bootstrap

import (
	"context"
	"errors"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	credentialmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	sshprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote/ssh"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
)

type sshMetricsDialer struct {
	assets      *repository.AssetRepository
	credentials *credentialmodule.Service
}

type sshMetricsConnection struct {
	client *sshprovider.Client
}

func (d sshMetricsDialer) OpenMetricsConnection(
	ctx context.Context,
	assetID int64,
	port int,
) (assetmodule.SSHMetricsConnection, error) {
	asset, err := d.assets.GetByID(ctx, assetID)
	if err != nil {
		return nil, err
	}

	if !asset.IsLinuxSSHAsset() {
		return nil, errors.New("linux metrics are only collected from Linux SSH assets")
	}

	if asset.CredentialID == nil || *asset.CredentialID <= 0 {
		return nil, errors.New("asset SSH credential is not bound")
	}

	credentialType, err := d.credentials.GetCredentialType(ctx, *asset.CredentialID, assetID)
	if err != nil {
		return nil, err
	}

	secret, err := d.credentials.DecryptForAsset(ctx, *asset.CredentialID, assetID)
	if err != nil {
		return nil, err
	}
	defer func() {
		for i := range secret {
			secret[i] = 0
		}
	}()

	username := asset.MetadataString("ssh_username")
	if username == "" {
		username = "root"
	}

	config := remotegw.ConnectionConfig{
		AssetID:        assetID,
		Host:           asset.Host,
		Port:           port,
		Username:       username,
		ConnectTimeout: 5 * time.Second,
	}

	switch credentialType {
	case "ssh_private_key":
		config.AuthType = "private_key"
		config.PrivateKey = append([]byte(nil), secret...)
	case "ssh_password":
		config.AuthType = "password"
		config.Password = append([]byte(nil), secret...)
	default:
		return nil, errors.New("asset credential is not an SSH credential")
	}

	client := sshprovider.NewClient()
	if err := client.Connect(ctx, config); err != nil {
		_ = client.Close()
		return nil, err
	}

	return &sshMetricsConnection{client: client}, nil
}

func (c *sshMetricsConnection) Exec(
	ctx context.Context,
	command string,
	timeout time.Duration,
) (string, error) {
	if c == nil || c.client == nil {
		return "", errors.New("SSH metrics connection is closed")
	}

	result, err := c.client.Exec(ctx, command)
	if err != nil {
		_ = c.client.Close()
		return "", err
	}

	if result.ExitCode != 0 {
		return result.Stdout, errors.New("linux metrics command failed")
	}

	return result.Stdout, nil
}

func (c *sshMetricsConnection) Close() error {
	if c == nil || c.client == nil {
		return nil
	}

	return c.client.Close()
}
