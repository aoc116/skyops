package panels

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

var (
	ErrPanelAccessDenied = errors.New("panel access denied")
	ErrPanelAssetInvalid = errors.New("invalid panel asset")
	ErrPanelCredential   = errors.New("panel credential is unavailable")
	ErrPanelProvider     = errors.New("panel provider is unavailable")
	ErrPanelTarget       = errors.New("unsafe panel target")
)

type AssetAccess interface {
	CanAccess(context.Context, int64, int64) (bool, error)
	Get(context.Context, int64) (*assets.AssetResponse, error)
}

type CredentialDecryptor interface {
	DecryptForAsset(context.Context, int64, int64) ([]byte, error)
}

type AuditWriter interface {
	CreateAuditLog(context.Context, security.AuditRecord) error
}

type Service struct {
	assets      AssetAccess
	credentials CredentialDecryptor
	registry    *panel.Registry
	audit       AuditWriter
}

func NewService(
	assetAccess AssetAccess,
	credentials CredentialDecryptor,
	registry *panel.Registry,
	audit AuditWriter,
) *Service {
	return &Service{
		assets:      assetAccess,
		credentials: credentials,
		registry:    registry,
		audit:       audit,
	}
}

func (s *Service) authorize(
	ctx context.Context,
	userID int64,
	assetID int64,
) error {
	if userID <= 0 || assetID <= 0 {
		return ErrPanelAccessDenied
	}

	allowed, err := s.assets.CanAccess(ctx, userID, assetID)
	if err != nil {
		return err
	}

	if !allowed {
		return ErrPanelAccessDenied
	}

	return nil
}

func (s *Service) withProvider(
	ctx context.Context,
	userID int64,
	assetID int64,
	fn func(panel.PanelProvider) error,
) error {
	if err := s.authorize(ctx, userID, assetID); err != nil {
		return err
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return err
	}

	if asset.Type != "panel" ||
		asset.Status != 1 ||
		asset.CredentialID == nil ||
		*asset.CredentialID <= 0 ||
		asset.Host == "" ||
		asset.Port == nil ||
		*asset.Port < 1 ||
		*asset.Port > 65535 {
		return ErrPanelAssetInvalid
	}

	providerName := strings.ToLower(strings.TrimSpace(asset.Provider))

	if providerName != "bt" && providerName != "1panel" {
		return ErrPanelProvider
	}

	if s.registry == nil || s.credentials == nil {
		return ErrPanelProvider
	}

	baseURL, err := panelBaseURL(asset)
	if err != nil {
		return err
	}

	secret, err := s.credentials.DecryptForAsset(
		ctx,
		*asset.CredentialID,
		assetID,
	)
	if err != nil {
		return ErrPanelCredential
	}

	defer zeroPanelSecret(secret)

	timeout := panelTimeout(asset.Metadata)

	httpClient, err := newPinnedHTTPClient(
		ctx,
		baseURL,
		asset.Host,
		*asset.Port,
		timeout,
	)
	if err != nil {
		return err
	}

	provider, err := s.registry.Get(
		providerName,
		panel.Config{
			AssetID:    assetID,
			BaseURL:    baseURL,
			APIKey:     string(secret),
			Timeout:    timeout,
			HTTPClient: httpClient,
		},
	)
	if err != nil {
		httpClient.CloseIdleConnections()
		return err
	}

	defer func() {
		_ = provider.Close()
		httpClient.CloseIdleConnections()
	}()

	return fn(provider)
}

func (s *Service) Info(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*InfoResponse, error) {
	var result *panel.Info

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			var err error
			result, err = provider.Info(ctx)
			return err
		},
	)

	if err != nil {
		return nil, err
	}

	if err := s.writeAudit(
		ctx,
		userID,
		"panels.info",
		assetID,
		"success",
	); err != nil {
		return nil, errors.New("panel information retrieved but audit persistence failed")
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return nil, err
	}

	return &InfoResponse{
		AssetID:  assetID,
		Provider: asset.Provider,
		Info:     result,
	}, nil
}

func (s *Service) Health(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*HealthResponse, error) {
	var result *panel.Health

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			var err error
			result, err = provider.Health(ctx)
			return err
		},
	)

	if result == nil && err != nil {
		return nil, err
	}

	asset, assetErr := s.assets.Get(ctx, assetID)
	if assetErr != nil {
		return nil, assetErr
	}

	_ = s.writeAudit(
		ctx,
		userID,
		"panels.health",
		assetID,
		auditResult(err),
	)

	return &HealthResponse{
		AssetID:  assetID,
		Provider: asset.Provider,
		Health:   result,
	}, err
}

func (s *Service) ListSites(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*SiteListResponse, error) {
	var items []panel.Site

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().ListSites {
				return panel.ErrNotSupported
			}

			var err error
			items, err = provider.ListSites(ctx)
			return err
		},
	)

	if err != nil {
		return nil, err
	}

	if err := s.writeAudit(
		ctx,
		userID,
		"panels.sites.list",
		assetID,
		"success",
	); err != nil {
		return nil, err
	}

	if items == nil {
		items = []panel.Site{}
	}

	return &SiteListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) CreateSite(
	ctx context.Context,
	userID int64,
	assetID int64,
	request CreateSiteRequest,
) error {
	if err := validateCreateSite(request); err != nil {
		return err
	}

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().CreateSite {
				return panel.ErrNotSupported
			}

			return provider.CreateSite(ctx, panel.CreateSiteRequest{
				Name:       request.Name,
				Domains:    request.Domains,
				RootPath:   request.RootPath,
				PHPVersion: request.PHPVersion,
				Port:       request.Port,
				Type:       request.Type,
				Remark:     request.Remark,
			})
		},
	)

	auditErr := s.writeAudit(
		ctx,
		userID,
		"panels.sites.create",
		assetID,
		auditResult(err),
	)

	if auditErr != nil {
		return errors.New("site operation audit persistence failed")
	}

	return err
}

func (s *Service) DeleteSite(
	ctx context.Context,
	userID int64,
	assetID int64,
	siteID string,
) error {
	if strings.TrimSpace(siteID) == "" ||
		len(siteID) > 128 {
		return panel.ErrInvalidConfig
	}

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().DeleteSite {
				return panel.ErrNotSupported
			}

			return provider.DeleteSite(ctx, siteID)
		},
	)

	auditErr := s.writeAudit(
		ctx,
		userID,
		"panels.sites.delete",
		assetID,
		auditResult(err),
	)

	if auditErr != nil {
		return errors.New("site deletion audit persistence failed")
	}

	return err
}

func (s *Service) ListCerts(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*CertificateListResponse, error) {
	var items []panel.Certificate

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().ListCertificates {
				return panel.ErrNotSupported
			}

			var err error
			items, err = provider.ListCerts(ctx)
			return err
		},
	)

	if err != nil {
		return nil, err
	}

	if err := s.writeAudit(
		ctx,
		userID,
		"panels.certs.list",
		assetID,
		"success",
	); err != nil {
		return nil, err
	}

	if items == nil {
		items = []panel.Certificate{}
	}

	return &CertificateListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) ListServices(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*ServiceListResponse, error) {
	var items []panel.Service

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().ListServices {
				return panel.ErrNotSupported
			}

			var err error
			items, err = provider.ListServices(ctx)
			return err
		},
	)

	if err != nil {
		return nil, err
	}

	if items == nil {
		items = []panel.Service{}
	}

	return &ServiceListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) RestartService(
	ctx context.Context,
	userID int64,
	assetID int64,
	name string,
) error {
	name = strings.TrimSpace(name)

	if name == "" || len(name) > 64 {
		return panel.ErrInvalidConfig
	}

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().RestartService {
				return panel.ErrNotSupported
			}

			return provider.RestartService(ctx, name)
		},
	)

	auditErr := s.writeAudit(
		ctx,
		userID,
		"panels.services.restart",
		assetID,
		auditResult(err),
	)

	if auditErr != nil {
		return errors.New("service restart audit persistence failed")
	}

	return err
}

func (s *Service) ListContainers(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*ContainerListResponse, error) {
	var items []panel.Container

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().ListContainers {
				return panel.ErrNotSupported
			}

			var err error
			items, err = provider.ListContainers(ctx)
			return err
		},
	)

	if err != nil {
		return nil, err
	}

	if items == nil {
		items = []panel.Container{}
	}

	return &ContainerListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) ContainerAction(
	ctx context.Context,
	userID int64,
	assetID int64,
	containerID string,
	action panel.ContainerAction,
) error {
	if strings.TrimSpace(containerID) == "" ||
		len(containerID) > 128 ||
		!action.Valid() {
		return panel.ErrInvalidConfig
	}

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			if !provider.Capabilities().ContainerAction {
				return panel.ErrNotSupported
			}

			return provider.ContainerAction(
				ctx,
				containerID,
				action,
			)
		},
	)

	auditErr := s.writeAudit(
		ctx,
		userID,
		"panels.containers."+string(action),
		assetID,
		auditResult(err),
	)

	if auditErr != nil {
		return errors.New("container action audit persistence failed")
	}

	return err
}

func (s *Service) Capabilities(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*CapabilitiesResponse, error) {
	var capabilities panel.Capabilities

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(provider panel.PanelProvider) error {
			capabilities = provider.Capabilities()
			return nil
		},
	)

	if err != nil {
		return nil, err
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return nil, err
	}

	return &CapabilitiesResponse{
		AssetID:      assetID,
		Provider:     asset.Provider,
		Capabilities: capabilities,
	}, nil
}

func (s *Service) writeAudit(
	ctx context.Context,
	userID int64,
	action string,
	assetID int64,
	result string,
) error {
	if s.audit == nil {
		return errors.New("audit repository unavailable")
	}

	auditContext, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	return s.audit.CreateAuditLog(
		auditContext,
		security.AuditRecord{
			UserID:        &userID,
			Action:        action,
			ResourceType:  "panel",
			ResourceID:    strconv.FormatInt(assetID, 10),
			RequestMethod: "PANEL",
			RequestPath:   "/api/v1/panels",
			Result:        result,
			Detail:        map[string]any{"asset_id": assetID, "action": action},
		},
	)
}

func validateCreateSite(request CreateSiteRequest) error {
	if strings.TrimSpace(request.Name) == "" ||
		len(request.Name) > 255 ||
		len(request.Domains) == 0 ||
		len(request.Domains) > 100 {
		return panel.ErrInvalidConfig
	}

	for _, domain := range request.Domains {
		if !validDomain(domain) {
			return panel.ErrInvalidConfig
		}
	}

	if strings.ContainsAny(request.RootPath, "\x00\r\n") ||
		strings.Contains(request.RootPath, "..") ||
		!strings.HasPrefix(request.RootPath, "/") {
		return panel.ErrInvalidConfig
	}

	if request.Port < 0 || request.Port > 65535 {
		return panel.ErrInvalidConfig
	}

	return nil
}

func validDomain(value string) bool {
	if len(value) == 0 || len(value) > 253 {
		return false
	}

	if strings.ContainsAny(value, "/\\:@ \r\n") {
		return false
	}

	return strings.Contains(value, ".")
}

func panelBaseURL(asset *assets.AssetResponse) (string, error) {
	host := strings.TrimSpace(asset.Host)

	if host == "" || asset.Port == nil {
		return "", ErrPanelTarget
	}

	if strings.ContainsAny(host, "/\\@?#\r\n") {
		return "", ErrPanelTarget
	}

	if strings.HasPrefix(host, "[") &&
		strings.HasSuffix(host, "]") {
		host = strings.Trim(host, "[]")
	}

	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return "", ErrPanelTarget
	}

	baseURL := metadataValue(asset.Metadata, "base_url")

	if baseURL == "" {
		scheme := metadataValue(asset.Metadata, "panel_scheme")

		if scheme == "" {
			scheme = "https"
		}

		if scheme == "http" && metadataValue(asset.Metadata, "allow_insecure_http") != "true" {
			return "", ErrPanelTarget
		}

		if scheme != "https" && scheme != "http" {
			return "", ErrPanelTarget
		}

		baseURL = (&url.URL{
			Scheme: scheme,
			Host: net.JoinHostPort(
				host,
				strconv.Itoa(*asset.Port),
			),
		}).String()
	}

	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", ErrPanelTarget
	}

	if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return "", ErrPanelTarget
	}

	if parsed.Hostname() != host ||
		parsed.Port() != strconv.Itoa(*asset.Port) {
		return "", ErrPanelTarget
	}

	if strings.Contains(parsed.Path, "..") ||
		strings.ContainsAny(parsed.Path, "\r\n\x00") {
		return "", ErrPanelTarget
	}

	return strings.TrimRight(baseURL, "/"), nil
}

func metadataValue(metadata map[string]any, key string) string {
	if metadata == nil {
		return ""
	}

	value, ok := metadata[key].(string)
	if !ok {
		return ""
	}

	return value
}

func panelTimeout(metadata map[string]any) time.Duration {
	seconds := 15

	if value, ok := metadata["timeout_seconds"].(float64); ok {
		seconds = int(value)
	}

	if seconds < 1 || seconds > 120 {
		seconds = 15
	}

	return time.Duration(seconds) * time.Second
}

func newPinnedHTTPClient(
	ctx context.Context,
	baseURL string,
	assetHost string,
	assetPort int,
	timeout time.Duration,
) (*http.Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, ErrPanelTarget
	}

	if parsed.Hostname() != strings.Trim(assetHost, "[]") {
		return nil, ErrPanelTarget
	}

	port := parsed.Port()
	if port != strconv.Itoa(assetPort) {
		return nil, ErrPanelTarget
	}

	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: parsed.Hostname(),
		},
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   5,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		DisableCompression:    false,
		DialContext: func(
			dialCtx context.Context,
			network string,
			address string,
		) (net.Conn, error) {
			host, remotePort, err := net.SplitHostPort(address)
			if err != nil {
				return nil, ErrPanelTarget
			}

			if host != parsed.Hostname() ||
				remotePort != strconv.Itoa(assetPort) {
				return nil, ErrPanelTarget
			}

			ips, err := net.DefaultResolver.LookupIPAddr(dialCtx, host)
			if err != nil || len(ips) == 0 {
				return nil, ErrPanelTarget
			}

			var lastErr error

			for _, item := range ips {
				ip := item.IP

				if ip.IsLoopback() ||
					ip.IsLinkLocalUnicast() ||
					ip.IsLinkLocalMulticast() ||
					ip.IsMulticast() ||
					ip.IsUnspecified() {
					return nil, ErrPanelTarget
				}

				connection, err := dialer.DialContext(
					dialCtx,
					network,
					net.JoinHostPort(ip.String(), remotePort),
				)

				if err == nil {
					return connection, nil
				}

				lastErr = err
			}

			return nil, fmt.Errorf("panel connection failed: %w", lastErr)
		},
	}

	_ = ctx

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(
			request *http.Request,
			via []*http.Request,
		) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func auditResult(err error) string {
	if err != nil {
		return "failed"
	}
	return "success"
}

func zeroPanelSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}
