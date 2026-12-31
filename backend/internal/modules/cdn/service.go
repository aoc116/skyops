package cdn

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	provider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

var (
	ErrCDNAccessDenied = errors.New("CDN asset access denied")
	ErrCDNAssetInvalid = errors.New("invalid CDN asset")
	ErrCDNCredential   = errors.New("CDN credential unavailable")
	ErrCDNProvider     = errors.New("CDN provider unavailable")
	ErrCDNTarget       = errors.New("CDN target rejected")
)

type AssetAccess interface {
	CanAccess(context.Context, int64, int64) (bool, error)
	Get(context.Context, int64) (*assetmodule.AssetResponse, error)
}

type CredentialDecryptor interface {
	DecryptForAsset(
		context.Context,
		int64,
		int64,
	) ([]byte, error)
}

type AuditWriter interface {
	CreateAuditLog(
		context.Context,
		security.AuditRecord,
	) error
}

type Service struct {
	assets      AssetAccess
	credentials CredentialDecryptor
	registry    *provider.Registry
	audit       AuditWriter
}

func NewService(
	assets AssetAccess,
	credentials CredentialDecryptor,
	registry *provider.Registry,
	audit AuditWriter,
) *Service {
	return &Service{
		assets:      assets,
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
		return ErrCDNAccessDenied
	}

	allowed, err := s.assets.CanAccess(ctx, userID, assetID)
	if err != nil {
		return err
	}

	if !allowed {
		return ErrCDNAccessDenied
	}

	return nil
}

func (s *Service) withProvider(
	ctx context.Context,
	userID int64,
	assetID int64,
	fn func(provider.CDNProvider) error,
) error {
	if s.assets == nil ||
		s.credentials == nil ||
		s.registry == nil {
		return ErrCDNProvider
	}

	if err := s.authorize(ctx, userID, assetID); err != nil {
		return err
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return err
	}

	if asset.Type != "cdn_master" ||
		asset.Status != 1 ||
		asset.CredentialID == nil ||
		*asset.CredentialID <= 0 {
		return ErrCDNAssetInvalid
	}

	providerName := strings.ToLower(strings.TrimSpace(asset.Provider))

	if providerName != "skycdn" {
		return ErrCDNProvider
	}

	baseURL, err := cdnBaseURL(asset)
	if err != nil {
		return err
	}

	secret, err := s.credentials.DecryptForAsset(
		ctx,
		*asset.CredentialID,
		assetID,
	)
	if err != nil {
		return ErrCDNCredential
	}

	defer zeroSecret(secret)

	timeout := cdnTimeout(asset.Metadata)

	httpClient, err := newPinnedHTTPClient(
		ctx,
		baseURL,
		asset.Host,
		asset.Port,
		timeout,
	)
	if err != nil {
		return err
	}

	authMode := provider.AuthMode(
		metadataString(asset.Metadata, "auth_mode"),
	)

	if authMode == "" {
		authMode = provider.AuthBearer
	}

	parsedBaseURL, err := url.Parse(baseURL)
	if err != nil {
		return ErrCDNTarget
	}

	if authMode != provider.AuthNone &&
		parsedBaseURL.Scheme != "https" {
		return errors.New("CDN API credentials require HTTPS")
	}

	if authMode == provider.AuthQuery && strings.EqualFold(os.Getenv("APP_ENV"), "production") {
		return errors.New("SKYCDN query-string credentials are disabled in production")
	}

	authHeader := metadataString(asset.Metadata, "auth_header")
	authPrefix := metadataString(asset.Metadata, "auth_prefix")
	authQuery := metadataString(asset.Metadata, "auth_query")

	endpoints, err := parseEndpointOverrides(asset.Metadata)
	if err != nil {
		httpClient.CloseIdleConnections()
		return err
	}

	cdnProvider, err := s.registry.Get(
		providerName,
		provider.Config{
			AssetID:    assetID,
			BaseURL:    baseURL,
			APIKey:     secret,
			AuthMode:   authMode,
			AuthHeader: authHeader,
			AuthPrefix: authPrefix,
			AuthQuery:  authQuery,
			Endpoints:  endpoints,
			Timeout:    timeout,
			HTTPClient: httpClient,
		},
	)
	if err != nil {
		httpClient.CloseIdleConnections()
		return err
	}

	defer func() {
		_ = cdnProvider.Close()
		httpClient.CloseIdleConnections()
	}()

	return fn(cdnProvider)
}

func (s *Service) Health(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*HealthResponse, error) {
	var result *provider.Health

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			var healthErr error
			result, healthErr = client.Health(ctx)
			return healthErr
		},
	)

	if result == nil && err != nil {
		_ = s.writeAudit(
			userID,
			"cdn.health",
			assetID,
			"failed",
		)
		return nil, err
	}

	asset, assetErr := s.assets.Get(ctx, assetID)
	if assetErr != nil {
		return nil, assetErr
	}

	auditErr := s.writeAudit(
		userID,
		"cdn.health",
		assetID,
		auditResult(err),
	)

	if auditErr != nil {
		return nil, errors.New("CDN health check audit failed")
	}

	return &HealthResponse{
		AssetID:  assetID,
		Provider: asset.Provider,
		Health:   result,
	}, err
}

func (s *Service) Nodes(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*NodeListResponse, error) {
	var items []provider.Node

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			var err error
			items, err = client.ListNodes(ctx)
			return err
		},
	)

	if err != nil {
		_ = s.writeAudit(userID, "cdn.nodes.list", assetID, "failed")
		return nil, err
	}

	if err := s.writeAudit(userID, "cdn.nodes.list", assetID, "success"); err != nil {
		return nil, err
	}

	if items == nil {
		items = []provider.Node{}
	}

	return &NodeListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) Domains(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*DomainListResponse, error) {
	var items []provider.Domain

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			var err error
			items, err = client.ListDomains(ctx)
			return err
		},
	)

	if err != nil {
		_ = s.writeAudit(userID, "cdn.domains.list", assetID, "failed")
		return nil, err
	}

	if err := s.writeAudit(userID, "cdn.domains.list", assetID, "success"); err != nil {
		return nil, err
	}

	if items == nil {
		items = []provider.Domain{}
	}

	return &DomainListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) CreateDomain(
	ctx context.Context,
	userID int64,
	assetID int64,
	request CreateDomainRequest,
) error {
	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().CreateDomain {
				return provider.ErrNotSupported
			}

			return client.CreateDomain(
				ctx,
				provider.CreateDomainRequest{
					Domain:      request.Domain,
					Origins:     request.Origins,
					HTTPS:       request.HTTPS,
					NodeGroup:   request.NodeGroup,
					CacheStatus: request.CacheStatus,
					Remark:      request.Remark,
				},
			)
		},
	)

	return s.finishMutation(
		userID,
		assetID,
		"cdn.domains.create",
		err,
	)
}

func (s *Service) UpdateDomain(
	ctx context.Context,
	userID int64,
	assetID int64,
	domainID string,
	request UpdateDomainRequest,
) error {
	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().UpdateDomain {
				return provider.ErrNotSupported
			}

			return client.UpdateDomain(
				ctx,
				domainID,
				provider.UpdateDomainRequest{
					Origins:     request.Origins,
					HTTPS:       request.HTTPS,
					NodeGroup:   request.NodeGroup,
					CacheStatus: request.CacheStatus,
					Remark:      request.Remark,
				},
			)
		},
	)

	return s.finishMutation(
		userID,
		assetID,
		"cdn.domains.update",
		err,
	)
}

func (s *Service) DeleteDomain(
	ctx context.Context,
	userID int64,
	assetID int64,
	domainID string,
) error {
	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().DeleteDomain {
				return provider.ErrNotSupported
			}

			return client.DeleteDomain(ctx, domainID)
		},
	)

	return s.finishMutation(
		userID,
		assetID,
		"cdn.domains.delete",
		err,
	)
}

func (s *Service) PurgeCache(
	ctx context.Context,
	userID int64,
	assetID int64,
	request CacheRequest,
) (*CacheResponse, error) {
	var result *provider.CacheResult

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().PurgeCache {
				return provider.ErrNotSupported
			}

			var err error
			result, err = client.PurgeCache(
				ctx,
				provider.CacheRequest{
					Domains: request.Domains,
					URLs:    request.URLs,
					All:     request.All,
				},
			)
			return err
		},
	)

	if err := s.finishMutation(
		userID,
		assetID,
		"cdn.cache.purge",
		err,
	); err != nil {
		return nil, err
	}

	return &CacheResponse{Result: result}, nil
}

func (s *Service) PreheatCache(
	ctx context.Context,
	userID int64,
	assetID int64,
	request CacheRequest,
) (*CacheResponse, error) {
	var result *provider.CacheResult

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().PreheatCache {
				return provider.ErrNotSupported
			}

			var err error
			result, err = client.PreheatCache(
				ctx,
				provider.CacheRequest{
					Domains: request.Domains,
					URLs:    request.URLs,
					All:     request.All,
				},
			)
			return err
		},
	)

	if err := s.finishMutation(
		userID,
		assetID,
		"cdn.cache.preheat",
		err,
	); err != nil {
		return nil, err
	}

	return &CacheResponse{Result: result}, nil
}

func (s *Service) Certificates(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*CertificateListResponse, error) {
	var items []provider.Certificate

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			var err error
			items, err = client.ListCerts(ctx)
			return err
		},
	)

	if err != nil {
		_ = s.writeAudit(userID, "cdn.certs.list", assetID, "failed")
		return nil, err
	}

	if err := s.writeAudit(userID, "cdn.certs.list", assetID, "success"); err != nil {
		return nil, err
	}

	if items == nil {
		items = []provider.Certificate{}
	}

	return &CertificateListResponse{
		Items: items,
		Total: len(items),
	}, nil
}

func (s *Service) GetProtection(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*ProtectionResponse, error) {
	var result *provider.Protection

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().GetProtection {
				return provider.ErrNotSupported
			}

			var err error
			result, err = client.GetProtection(ctx)
			return err
		},
	)

	if err != nil {
		_ = s.writeAudit(userID, "cdn.protection.get", assetID, "failed")
		return nil, err
	}

	if err := s.writeAudit(userID, "cdn.protection.get", assetID, "success"); err != nil {
		return nil, err
	}

	return &ProtectionResponse{
		Protection: result,
	}, nil
}

func (s *Service) UpdateProtection(
	ctx context.Context,
	userID int64,
	assetID int64,
	request UpdateProtectionRequest,
) error {
	if request.RateLimit < 0 || request.RateLimit > 10000000 {
		return provider.ErrInvalidConfig
	}

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			if !client.Capabilities().UpdateProtection {
				return provider.ErrNotSupported
			}

			return client.UpdateProtection(
				ctx,
				provider.Protection{
					Enabled:       request.Enabled,
					WAFEnabled:    request.WAFEnabled,
					CCEnabled:     request.CCEnabled,
					RateLimit:     request.RateLimit,
					ChallengeMode: request.ChallengeMode,
					Settings:      request.Settings,
				},
			)
		},
	)

	return s.finishMutation(
		userID,
		assetID,
		"cdn.protection.update",
		err,
	)
}

func (s *Service) Capabilities(
	ctx context.Context,
	userID int64,
	assetID int64,
) (*CapabilitiesResponse, error) {
	var capabilities provider.Capabilities

	err := s.withProvider(
		ctx,
		userID,
		assetID,
		func(client provider.CDNProvider) error {
			capabilities = client.Capabilities()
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

func (s *Service) finishMutation(
	userID int64,
	assetID int64,
	action string,
	operationErr error,
) error {
	auditErr := s.writeAudit(
		userID,
		action,
		assetID,
		auditResult(operationErr),
	)

	if auditErr != nil {
		return errors.New("CDN operation audit persistence failed")
	}

	return operationErr
}

func (s *Service) writeAudit(
	userID int64,
	action string,
	assetID int64,
	result string,
) error {
	if s.audit == nil {
		return errors.New("audit repository unavailable")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	return s.audit.CreateAuditLog(
		ctx,
		security.AuditRecord{
			UserID:        &userID,
			Action:        action,
			ResourceType:  "cdn",
			ResourceID:    strconv.FormatInt(assetID, 10),
			RequestMethod: "CDN",
			RequestPath:   "/api/v1/cdn",
			Result:        result,
			Detail:        map[string]any{"asset_id": assetID, "action": action},
		},
	)
}

func cdnBaseURL(
	asset *assetmodule.AssetResponse,
) (string, error) {
	host := strings.TrimSpace(asset.Host)

	if host == "" ||
		strings.ContainsAny(host, "/\\@?#\r\n\x00") {
		return "", ErrCDNTarget
	}

	if strings.HasPrefix(host, "[") &&
		strings.HasSuffix(host, "]") {
		host = strings.Trim(host, "[]")
	}

	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return "", ErrCDNTarget
	}

	scheme := metadataString(asset.Metadata, "scheme")
	if scheme == "" {
		scheme = "https"
	}

	if scheme != "https" && scheme != "http" {
		return "", ErrCDNTarget
	}

	expectedPort := 443
	if scheme == "http" {
		expectedPort = 80
	}

	if asset.Port != nil {
		expectedPort = *asset.Port
	}

	if expectedPort < 1 || expectedPort > 65535 {
		return "", ErrCDNTarget
	}

	baseURL := metadataString(asset.Metadata, "base_url")

	if baseURL == "" {
		baseURL = (&url.URL{
			Scheme: scheme,
			Host: net.JoinHostPort(
				host,
				strconv.Itoa(expectedPort),
			),
		}).String()
	}

	parsed, err := url.Parse(baseURL)
	if err != nil ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return "", ErrCDNTarget
	}

	if !strings.EqualFold(parsed.Hostname(), host) {
		return "", ErrCDNTarget
	}

	actualPort := expectedPort

	if parsed.Port() != "" {
		actualPort, err = strconv.Atoi(parsed.Port())
		if err != nil {
			return "", ErrCDNTarget
		}
	}

	if actualPort != expectedPort {
		return "", ErrCDNTarget
	}

	if parsed.Scheme != scheme {
		return "", ErrCDNTarget
	}

	if strings.Contains(parsed.Path, "..") ||
		strings.ContainsAny(parsed.Path, "\r\n\x00") {
		return "", ErrCDNTarget
	}

	return strings.TrimRight(baseURL, "/"), nil
}

func parseEndpointOverrides(
	metadata map[string]any,
) (map[string]provider.Endpoint, error) {
	result := make(map[string]provider.Endpoint)

	raw, ok := metadata["api_paths"].(map[string]any)
	if !ok {
		return result, nil
	}

	for name, value := range raw {
		switch item := value.(type) {
		case string:
			result[name] = provider.Endpoint{
				Path: item,
			}

		case map[string]any:
			result[name] = provider.Endpoint{
				Path:   metadataString(item, "path"),
				Method: metadataString(item, "method"),
			}

		default:
			return nil, provider.ErrInvalidConfig
		}
	}

	if methods, ok := metadata["api_methods"].(map[string]any); ok {
		for name, value := range methods {
			method, ok := value.(string)
			if !ok {
				return nil, provider.ErrInvalidConfig
			}

			endpoint := result[name]
			endpoint.Method = strings.ToUpper(method)
			result[name] = endpoint
		}
	}

	return result, nil
}

func newPinnedHTTPClient(
	ctx context.Context,
	baseURL string,
	assetHost string,
	assetPort *int,
	timeout time.Duration,
) (*http.Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, ErrCDNTarget
	}

	host := parsed.Hostname()
	port := 443

	if parsed.Scheme == "http" {
		port = 80
	}

	if parsed.Port() != "" {
		port, err = strconv.Atoi(parsed.Port())
		if err != nil {
			return nil, ErrCDNTarget
		}
	}

	if assetPort != nil && port != *assetPort {
		return nil, ErrCDNTarget
	}

	if host != strings.Trim(assetHost, "[]") {
		return nil, ErrCDNTarget
	}

	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: host,
		},
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   5,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		DialContext: func(
			dialCtx context.Context,
			network string,
			address string,
		) (net.Conn, error) {
			targetHost, targetPort, err := net.SplitHostPort(address)
			if err != nil ||
				targetHost != host ||
				targetPort != strconv.Itoa(port) {
				return nil, ErrCDNTarget
			}

			ips, err := net.DefaultResolver.LookupIPAddr(dialCtx, host)
			if err != nil || len(ips) == 0 {
				return nil, ErrCDNTarget
			}

			var lastErr error

			for _, item := range ips {
				ip := item.IP

				if ip.IsLoopback() ||
					ip.IsLinkLocalUnicast() ||
					ip.IsLinkLocalMulticast() ||
					ip.IsMulticast() ||
					ip.IsUnspecified() {
					return nil, ErrCDNTarget
				}

				connection, err := dialer.DialContext(
					dialCtx,
					network,
					net.JoinHostPort(ip.String(), targetPort),
				)

				if err == nil {
					return connection, nil
				}

				lastErr = err
			}

			if lastErr == nil {
				return nil, ErrCDNTarget
			}

			return nil, fmt.Errorf("CDN connection failed: %w", lastErr)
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

func metadataString(
	metadata map[string]any,
	key string,
) string {
	if metadata == nil {
		return ""
	}

	value, ok := metadata[key].(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(value)
}

func cdnTimeout(metadata map[string]any) time.Duration {
	seconds := 20

	if value, ok := metadata["timeout_seconds"].(float64); ok {
		seconds = int(value)
	}

	if seconds < 1 || seconds > 120 {
		seconds = 20
	}

	return time.Duration(seconds) * time.Second
}

func zeroSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}

func auditResult(err error) string {
	if err != nil {
		return "failed"
	}
	return "success"
}
