package remote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	credentialmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

var (
	ErrRemoteAccessDenied       = errors.New("remote access denied")
	ErrRemoteAssetInvalid       = errors.New("invalid remote asset")
	ErrRemoteCredentialMissing  = errors.New("remote credential not configured")
	ErrRemoteGatewayUnavailable = errors.New("remote gateway unavailable")
)

type AssetAccess interface {
	CanAccess(
		ctx context.Context,
		userID int64,
		assetID int64,
	) (bool, error)

	Get(
		ctx context.Context,
		assetID int64,
	) (*assetmodule.AssetResponse, error)
}

type CredentialDecryptor interface {
	DecryptForAsset(
		ctx context.Context,
		credentialID int64,
		assetID int64,
	) ([]byte, error)

	DecryptByAssetType(
		ctx context.Context,
		assetID int64,
		credentialType string,
	) ([]byte, error)

	GetCredentialType(
		ctx context.Context,
		credentialID int64,
		assetID int64,
	) (string, error)
}

type AuditWriter interface {
	CreateAuditLog(
		ctx context.Context,
		record security.AuditRecord,
	) error
}

type Service struct {
	assets      AssetAccess
	credentials CredentialDecryptor
	registry    *remotegw.Registry
	audit       AuditWriter
	tickets     *TicketManager
}

func NewService(
	assets AssetAccess,
	credentials CredentialDecryptor,
	registry *remotegw.Registry,
	audit AuditWriter,
	tickets *TicketManager,
) *Service {
	return &Service{
		assets:      assets,
		credentials: credentials,
		registry:    registry,
		audit:       audit,
		tickets:     tickets,
	}
}

func (s *Service) IssueTerminalTicket(
	ctx context.Context,
	userID int64,
	assetID int64,
	rows int,
	cols int,
) (string, TerminalTicket, error) {
	if err := s.authorize(ctx, userID, assetID); err != nil {
		return "", TerminalTicket{}, err
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return "", TerminalTicket{}, err
	}

	if asset.Type != "server" &&
		asset.Type != "cloud" {
		return "", TerminalTicket{}, ErrRemoteAssetInvalid
	}

	if asset.Status != 1 {
		return "", TerminalTicket{}, ErrRemoteAssetInvalid
	}

	if asset.CredentialID == nil ||
		*asset.CredentialID <= 0 {
		return "", TerminalTicket{}, ErrRemoteCredentialMissing
	}

	credentialType, err := s.credentials.GetCredentialType(
		ctx,
		*asset.CredentialID,
		assetID,
	)
	if err != nil {
		return "", TerminalTicket{}, ErrRemoteCredentialMissing
	}

	if credentialType != "ssh_password" &&
		credentialType != "ssh_private_key" {
		return "", TerminalTicket{}, ErrRemoteCredentialMissing
	}

	return s.tickets.Issue(
		userID,
		assetID,
		rows,
		cols,
	)
}

func (s *Service) Exec(
	ctx context.Context,
	userID int64,
	assetID int64,
	command string,
	timeout time.Duration,
) (*ExecResponse, error) {
	if strings.TrimSpace(command) == "" ||
		len(command) > 32768 {
		return nil, errors.New("invalid command")
	}

	if err := s.authorize(ctx, userID, assetID); err != nil {
		return nil, err
	}

	if timeout <= 0 || timeout > 5*time.Minute {
		timeout = 30 * time.Second
	}

	execContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	gateway, cleanup, err := s.connect(
		execContext,
		assetID,
	)
	if err != nil {
		return nil, err
	}

	defer cleanup()

	result, execErr := gateway.Exec(
		execContext,
		command,
	)

	auditResult := "success"
	if execErr != nil {
		auditResult = "failed"
	}

	auditErr := s.writeAuditDetail(
		ctx,
		userID,
		"remote.exec",
		assetID,
		auditResult,
		map[string]any{
			"asset_id":        assetID,
			"command_sha256":  commandDigest(command),
			"command_preview": safeCommandPreview(command),
		},
	)

	if auditErr != nil {
		if execErr != nil {
			return nil, fmt.Errorf(
				"remote execution failed and audit persistence failed",
			)
		}

		return nil, errors.New(
			"remote execution completed but audit persistence failed",
		)
	}

	if execErr != nil {
		return nil, execErr
	}

	return &ExecResponse{
		AssetID:  assetID,
		ExitCode: result.ExitCode,
		Stdout:   result.Stdout,
		Stderr:   result.Stderr,
		Duration: result.Duration,
	}, nil
}

func (s *Service) OpenTerminal(
	ctx context.Context,
	ticket TerminalTicket,
) (remotegw.TerminalSession, func(), error) {
	if err := s.authorize(
		ctx,
		ticket.UserID,
		ticket.AssetID,
	); err != nil {
		return nil, nil, err
	}

	gateway, cleanup, err := s.connect(
		ctx,
		ticket.AssetID,
	)
	if err != nil {
		return nil, nil, err
	}

	session, err := gateway.OpenTerminal(
		ctx,
		remotegw.TerminalSize{
			Rows: ticket.Rows,
			Cols: ticket.Cols,
		},
	)
	if err != nil {
		cleanup()
		return nil, nil, err
	}

	if err := s.writeAudit(
		ctx,
		ticket.UserID,
		"remote.terminal.connect",
		ticket.AssetID,
		"success",
	); err != nil {
		_ = session.Close()
		cleanup()
		return nil, nil, errors.New(
			"terminal connection audit failed",
		)
	}

	var closeOnce sync.Once

	closeSession := func() {
		closeOnce.Do(func() {
			_ = session.Close()
			cleanup()

			_ = s.writeAudit(
				context.Background(),
				ticket.UserID,
				"remote.terminal.close",
				ticket.AssetID,
				"success",
			)
		})
	}

	return session, closeSession, nil
}

func (s *Service) Tickets() *TicketManager {
	return s.tickets
}

func (s *Service) authorize(
	ctx context.Context,
	userID int64,
	assetID int64,
) error {
	if s.assets == nil ||
		s.credentials == nil ||
		s.registry == nil ||
		s.tickets == nil {
		return ErrRemoteGatewayUnavailable
	}

	allowed, err := s.assets.CanAccess(
		ctx,
		userID,
		assetID,
	)
	if err != nil {
		return err
	}

	if !allowed {
		return ErrRemoteAccessDenied
	}

	return nil
}

func (s *Service) connect(
	ctx context.Context,
	assetID int64,
) (remotegw.RemoteGateway, func(), error) {
	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return nil, nil, err
	}

	if asset.Status != 1 ||
		(asset.Type != "server" && asset.Type != "cloud") ||
		asset.Host == "" ||
		asset.Port == nil ||
		*asset.Port <= 0 {
		return nil, nil, ErrRemoteAssetInvalid
	}

	if asset.CredentialID == nil {
		return nil, nil, ErrRemoteCredentialMissing
	}

	credentialType, err := s.credentials.GetCredentialType(
		ctx,
		*asset.CredentialID,
		assetID,
	)
	if err != nil {
		return nil, nil, ErrRemoteCredentialMissing
	}

	config := remotegw.ConnectionConfig{
		AssetID:        assetID,
		Host:           asset.Host,
		Port:           *asset.Port,
		Username:       metadataString(asset.Metadata, "ssh_username"),
		ConnectTimeout: 10 * time.Second,
	}

	if config.Username == "" {
		config.Username = "root"
	}

	switch credentialType {
	case "ssh_password":
		secret, err := s.credentials.DecryptForAsset(
			ctx,
			*asset.CredentialID,
			assetID,
		)
		if err != nil {
			return nil, nil, credentialmodule.ErrCredentialDecryptFailed
		}

		config.AuthType = "password"
		config.Password = secret

	case "ssh_private_key":
		privateKey, err := s.credentials.DecryptForAsset(
			ctx,
			*asset.CredentialID,
			assetID,
		)
		if err != nil {
			return nil, nil, credentialmodule.ErrCredentialDecryptFailed
		}

		config.AuthType = "private_key"
		config.PrivateKey = privateKey

		passphrase, passphraseErr := s.credentials.DecryptByAssetType(
			ctx,
			assetID,
			"ssh_passphrase",
		)

		if passphraseErr == nil {
			config.Passphrase = passphrase
		}

	default:
		return nil, nil, ErrRemoteCredentialMissing
	}

	defer zeroBytes(config.Password)
	defer zeroBytes(config.PrivateKey)
	defer zeroBytes(config.Passphrase)

	gateway, err := s.registry.Get("ssh")
	if err != nil {
		return nil, nil, err
	}

	connectContext, cancel := context.WithTimeout(
		ctx,
		config.ConnectTimeout,
	)

	err = gateway.Connect(connectContext, config)
	cancel()

	if err != nil {
		_ = gateway.Close()
		return nil, nil, err
	}

	cleanup := func() {
		_ = gateway.Close()
	}

	return gateway, cleanup, nil
}

func (s *Service) writeAudit(
	ctx context.Context,
	userID int64,
	action string,
	assetID int64,
	result string,
) error {
	if s.audit == nil {
		return errors.New("audit service unavailable")
	}

	auditContext, cancel := context.WithTimeout(
		context.Background(),
		3*time.Second,
	)
	defer cancel()

	record := security.AuditRecord{
		UserID:        &userID,
		Action:        action,
		ResourceType:  "asset",
		ResourceID:    fmt.Sprintf("%d", assetID),
		RequestMethod: "REMOTE",
		RequestPath:   "/remote",
		Result:        result,
	}

	return s.audit.CreateAuditLog(auditContext, record)
}

func (s *Service) writeAuditDetail(
	ctx context.Context,
	userID int64,
	action string,
	assetID int64,
	result string,
	detail map[string]any,
) error {
	if s.audit == nil {
		return errors.New("audit service unavailable")
	}
	auditContext, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	record := security.AuditRecord{
		UserID:        &userID,
		Action:        action,
		ResourceType:  "asset",
		ResourceID:    fmt.Sprintf("%d", assetID),
		RequestMethod: "REMOTE",
		RequestPath:   "/remote",
		Result:        result,
		Detail:        detail,
	}
	return s.audit.CreateAuditLog(auditContext, record)
}

func commandDigest(command string) string {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
}

func safeCommandPreview(command string) string {
	command = strings.TrimSpace(command)
	if len(command) > 80 {
		command = command[:80]
	}
	lower := strings.ToLower(command)
	for _, marker := range []string{"password", "secret", "token", "private"} {
		if strings.Contains(lower, marker) {
			return "[redacted]"
		}
	}
	return command
}

func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func metadataString(
	metadata map[string]any,
	key string,
) string {
	if metadata == nil {
		return ""
	}

	value, exists := metadata[key]
	if !exists {
		return ""
	}

	result, ok := value.(string)
	if !ok {
		return ""
	}

	return result
}
