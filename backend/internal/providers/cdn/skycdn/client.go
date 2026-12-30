package skycdn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"
)

const maxResponseBytes int64 = 16 * 1024 * 1024

type Client struct {
	baseURL string
	apiKey  []byte

	authMode   cdn.AuthMode
	authHeader string
	authPrefix string
	authQuery  string

	endpoints map[string]cdn.Endpoint

	http *http.Client
}

var defaultEndpoints = map[string]cdn.Endpoint{
	"health": {
		Method: http.MethodGet,
		Path:   "/api/v1/health",
	},
	"nodes": {
		Method: http.MethodGet,
		Path:   "/api/v1/nodes",
	},
	"domains": {
		Method: http.MethodGet,
		Path:   "/api/v1/domains",
	},
	"domain_create": {
		Method: http.MethodPost,
		Path:   "/api/v1/domains",
	},
	"domain_update": {
		Method: http.MethodPut,
		Path:   "/api/v1/domains/{id}",
	},
	"domain_delete": {
		Method: http.MethodDelete,
		Path:   "/api/v1/domains/{id}",
	},
	"cache_purge": {
		Method: http.MethodPost,
		Path:   "/api/v1/cache/purge",
	},
	"cache_preheat": {
		Method: http.MethodPost,
		Path:   "/api/v1/cache/preheat",
	},
	"certificates": {
		Method: http.MethodGet,
		Path:   "/api/v1/certificates",
	},
	"protection_get": {
		Method: http.MethodGet,
		Path:   "/api/v1/protection",
	},
	"protection_update": {
		Method: http.MethodPut,
		Path:   "/api/v1/protection",
	},
}

func NewClient(config cdn.Config) (cdn.CDNProvider, error) {
	if config.AssetID <= 0 {
		return nil, cdn.ErrInvalidConfig
	}

	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, cdn.ErrInvalidConfig
	}

	parsed, err := url.Parse(config.BaseURL)
	if err != nil {
		return nil, cdn.ErrInvalidConfig
	}

	if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.Host == "" ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return nil, cdn.ErrInvalidConfig
	}

	timeout := config.Timeout

	if timeout <= 0 || timeout > 120*time.Second {
		timeout = 20 * time.Second
	}

	httpClient := config.HTTPClient

	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: timeout,
		}
	} else {
		copyClient := *httpClient
		copyClient.Timeout = timeout
		httpClient = &copyClient
	}

	httpClient.CheckRedirect = func(
		request *http.Request,
		via []*http.Request,
	) error {
		return http.ErrUseLastResponse
	}

	authMode := config.AuthMode
	if authMode == "" {
		authMode = cdn.AuthBearer
	}

	switch authMode {
	case cdn.AuthBearer, cdn.AuthHeader, cdn.AuthQuery, cdn.AuthNone:
	default:
		return nil, cdn.ErrInvalidConfig
	}

	if authMode != cdn.AuthNone && len(config.APIKey) == 0 {
		return nil, cdn.ErrInvalidConfig
	}

	authHeader := config.AuthHeader
	if authHeader == "" {
		authHeader = "Authorization"
	}

	authQuery := config.AuthQuery
	if authQuery == "" {
		authQuery = "api_key"
	}

	if !validHeaderName(authHeader) ||
		!validQueryName(authQuery) {
		return nil, cdn.ErrInvalidConfig
	}

	authPrefix := config.AuthPrefix
	if authPrefix == "" && authMode == cdn.AuthBearer {
		authPrefix = "Bearer"
	}

	endpoints := make(map[string]cdn.Endpoint, len(defaultEndpoints))

	for key, value := range defaultEndpoints {
		endpoints[key] = value
	}

	for key, value := range config.Endpoints {
		defaultEndpoint, exists := endpoints[key]
		if !exists {
			return nil, fmt.Errorf(
				"%w: unknown endpoint %s",
				cdn.ErrInvalidConfig,
				key,
			)
		}

		method := defaultEndpoint.Method
		if value.Method != "" {
			method = strings.ToUpper(value.Method)
		}

		endpointPath := defaultEndpoint.Path
		if value.Path != "" {
			endpointPath = value.Path
		}

		if err := validateEndpointPath(endpointPath); err != nil {
			return nil, err
		}

		if !validHTTPMethod(method) {
			return nil, cdn.ErrInvalidConfig
		}

		endpoints[key] = cdn.Endpoint{
			Method: method,
			Path:   endpointPath,
		}
	}

	return &Client{
		baseURL:    strings.TrimRight(config.BaseURL, "/"),
		apiKey:     append([]byte(nil), config.APIKey...),
		authMode:   authMode,
		authHeader: authHeader,
		authPrefix: authPrefix,
		authQuery:  authQuery,
		endpoints:  endpoints,
		http:       httpClient,
	}, nil
}

func validHeaderName(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}

	for _, r := range value {
		if !((r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			strings.ContainsRune("!#$%&'*+-.^_`|~", r)) {
			return false
		}
	}

	return true
}

func validQueryName(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}

	for _, r := range value {
		if !((r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '_' || r == '-') {
			return false
		}
	}

	return true
}

func validHTTPMethod(value string) bool {
	switch value {
	case http.MethodGet,
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete:
		return true
	default:
		return false
	}
}

func validateEndpointPath(value string) error {
	if value == "" ||
		len(value) > 512 ||
		!strings.HasPrefix(value, "/") ||
		strings.HasPrefix(value, "//") ||
		strings.ContainsAny(value, "\r\n\x00") {
		return cdn.ErrInvalidConfig
	}

	parsed, err := url.Parse(value)
	if err != nil ||
		parsed.IsAbs() ||
		parsed.Host != "" ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return cdn.ErrInvalidConfig
	}

	return nil
}

func (c *Client) endpoint(name string, values map[string]string) (cdn.Endpoint, error) {
	endpoint, exists := c.endpoints[name]
	if !exists {
		return cdn.Endpoint{}, cdn.ErrNotSupported
	}

	path := endpoint.Path

	for key, value := range values {
		path = strings.ReplaceAll(
			path,
			"{"+key+"}",
			url.PathEscape(value),
		)
	}

	if strings.Contains(path, "{") || strings.Contains(path, "}") {
		return cdn.Endpoint{}, cdn.ErrInvalidConfig
	}

	return cdn.Endpoint{
		Method: endpoint.Method,
		Path:   path,
	}, nil
}

func (c *Client) request(
	ctx context.Context,
	name string,
	pathValues map[string]string,
	query url.Values,
	body any,
) (json.RawMessage, error) {
	endpoint, err := c.endpoint(name, pathValues)
	if err != nil {
		return nil, err
	}

	target, err := url.Parse(c.baseURL + endpoint.Path)
	if err != nil {
		return nil, cdn.ErrInvalidConfig
	}

	if query == nil {
		query = make(url.Values)
	} else {
		cloned := make(url.Values, len(query))
		for key, values := range query {
			cloned[key] = append([]string(nil), values...)
		}
		query = cloned
	}

	switch c.authMode {
	case cdn.AuthQuery:
		query.Set(c.authQuery, string(c.apiKey))
	}

	target.RawQuery = query.Encode()

	var requestBody io.Reader

	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}

		requestBody = bytes.NewReader(encoded)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		endpoint.Method,
		target.String(),
		requestBody,
	)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Accept", "application/json")

	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	switch c.authMode {
	case cdn.AuthBearer:
		request.Header.Set(
			c.authHeader,
			c.authPrefix+" "+string(c.apiKey),
		)

	case cdn.AuthHeader:
		value := string(c.apiKey)
		if c.authPrefix != "" {
			value = c.authPrefix + " " + value
		}

		request.Header.Set(c.authHeader, value)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("SKYCDN request failed: %w", err)
	}

	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, cdn.ErrUnauthorized

	case http.StatusNotFound:
		return nil, cdn.ErrNotFound
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, cdn.ErrAPIError
	}

	data, err := io.ReadAll(
		io.LimitReader(response.Body, maxResponseBytes+1),
	)
	if err != nil {
		return nil, err
	}

	if int64(len(data)) > maxResponseBytes {
		return nil, errors.New("SKYCDN response exceeds maximum size")
	}

	if len(data) == 0 {
		return json.RawMessage(`{}`), nil
	}

	trimmed := bytes.TrimSpace(data)

	if len(trimmed) > 0 && trimmed[0] == '[' {
		return json.RawMessage(trimmed), nil
	}

	var envelope struct {
		Code    int             `json:"code"`
		Success *bool           `json:"success"`
		Status  any             `json:"status"`
		Message string          `json:"message"`
		Msg     string          `json:"msg"`
		Data    json.RawMessage `json:"data"`
	}

	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, cdn.ErrInvalidResponse
	}

	if envelope.Success != nil && !*envelope.Success {
		return nil, cdn.ErrAPIError
	}

	if envelope.Code != 0 && envelope.Code != 200 {
		return nil, cdn.ErrAPIError
	}

	if status, ok := envelope.Status.(bool); ok && !status {
		return nil, cdn.ErrAPIError
	}

	if len(envelope.Data) > 0 &&
		string(envelope.Data) != "null" {
		return envelope.Data, nil
	}

	return json.RawMessage(data), nil
}

func (c *Client) get(
	ctx context.Context,
	name string,
) (json.RawMessage, error) {
	return c.request(
		ctx,
		name,
		nil,
		nil,
		nil,
	)
}

func (c *Client) send(
	ctx context.Context,
	name string,
	pathValues map[string]string,
	body any,
) (json.RawMessage, error) {
	return c.request(
		ctx,
		name,
		pathValues,
		nil,
		body,
	)
}

func decodeList[T any](raw json.RawMessage) ([]T, error) {
	var direct []T

	if err := json.Unmarshal(raw, &direct); err == nil {
		return direct, nil
	}

	var wrapper struct {
		Items []T `json:"items"`
		List  []T `json:"list"`
		Rows  []T `json:"rows"`
		Data  []T `json:"data"`
		Total int `json:"total"`
	}

	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, cdn.ErrInvalidResponse
	}

	switch {
	case wrapper.Items != nil:
		return wrapper.Items, nil
	case wrapper.List != nil:
		return wrapper.List, nil
	case wrapper.Rows != nil:
		return wrapper.Rows, nil
	case wrapper.Data != nil:
		return wrapper.Data, nil
	default:
		return []T{}, nil
	}
}

func (c *Client) Health(
	ctx context.Context,
) (*cdn.Health, error) {
	start := time.Now()

	raw, err := c.get(ctx, "health")

	result := &cdn.Health{
		Online:    err == nil,
		Status:    "unknown",
		CheckedAt: time.Now().UTC(),
		LatencyMS: time.Since(start).Milliseconds(),
	}

	if err != nil {
		result.Status = "unhealthy"
		result.Message = "SKYCDN health check failed"
		return result, err
	}

	var value map[string]any

	if err := json.Unmarshal(raw, &value); err == nil {
		result.Status = stringValue(value, "status")
		result.Version = stringValue(value, "version")

		if result.Status == "" {
			result.Status = "healthy"
		}
	}

	result.Message = "SKYCDN is reachable"

	return result, nil
}

func (c *Client) ListNodes(
	ctx context.Context,
) ([]cdn.Node, error) {
	raw, err := c.get(ctx, "nodes")
	if err != nil {
		return nil, err
	}

	return decodeList[cdn.Node](raw)
}

func (c *Client) ListDomains(
	ctx context.Context,
) ([]cdn.Domain, error) {
	raw, err := c.get(ctx, "domains")
	if err != nil {
		return nil, err
	}

	return decodeList[cdn.Domain](raw)
}

func (c *Client) CreateDomain(
	ctx context.Context,
	request cdn.CreateDomainRequest,
) error {
	if err := validateDomainRequest(request.Domain, request.Origins); err != nil {
		return err
	}

	_, err := c.send(
		ctx,
		"domain_create",
		nil,
		request,
	)

	return err
}

func (c *Client) UpdateDomain(
	ctx context.Context,
	id string,
	request cdn.UpdateDomainRequest,
) error {
	if strings.TrimSpace(id) == "" || len(id) > 128 {
		return cdn.ErrInvalidConfig
	}

	if request.Origins != nil {
		if err := validateOrigins(request.Origins); err != nil {
			return err
		}
	}

	_, err := c.send(
		ctx,
		"domain_update",
		map[string]string{"id": id},
		request,
	)

	return err
}

func (c *Client) DeleteDomain(
	ctx context.Context,
	id string,
) error {
	if strings.TrimSpace(id) == "" || len(id) > 128 {
		return cdn.ErrInvalidConfig
	}

	_, err := c.request(
		ctx,
		"domain_delete",
		map[string]string{"id": id},
		nil,
		nil,
	)

	return err
}

func (c *Client) PurgeCache(
	ctx context.Context,
	request cdn.CacheRequest,
) (*cdn.CacheResult, error) {
	if err := validateCacheRequest(request); err != nil {
		return nil, err
	}

	raw, err := c.send(
		ctx,
		"cache_purge",
		nil,
		request,
	)
	if err != nil {
		return nil, err
	}

	return decodeCacheResult(raw, request), nil
}

func (c *Client) PreheatCache(
	ctx context.Context,
	request cdn.CacheRequest,
) (*cdn.CacheResult, error) {
	if err := validateCacheRequest(request); err != nil {
		return nil, err
	}

	raw, err := c.send(
		ctx,
		"cache_preheat",
		nil,
		request,
	)
	if err != nil {
		return nil, err
	}

	return decodeCacheResult(raw, request), nil
}

func (c *Client) ListCerts(
	ctx context.Context,
) ([]cdn.Certificate, error) {
	raw, err := c.get(ctx, "certificates")
	if err != nil {
		return nil, err
	}

	return decodeList[cdn.Certificate](raw)
}

func (c *Client) GetProtection(
	ctx context.Context,
) (*cdn.Protection, error) {
	raw, err := c.get(ctx, "protection_get")
	if err != nil {
		return nil, err
	}

	var result cdn.Protection

	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, cdn.ErrInvalidResponse
	}

	if result.Settings == nil {
		result.Settings = map[string]any{}
	}

	return &result, nil
}

func (c *Client) UpdateProtection(
	ctx context.Context,
	request cdn.Protection,
) error {
	_, err := c.send(
		ctx,
		"protection_update",
		nil,
		request,
	)

	return err
}

func (c *Client) Capabilities() cdn.Capabilities {
	return cdn.Capabilities{
		Health:           true,
		ListNodes:        true,
		ListDomains:      true,
		CreateDomain:     true,
		UpdateDomain:     true,
		DeleteDomain:     true,
		PurgeCache:       true,
		PreheatCache:     true,
		ListCertificates: true,
		GetProtection:    true,
		UpdateProtection: true,
	}
}

func (c *Client) Close() error {
	for i := range c.apiKey {
		c.apiKey[i] = 0
	}

	c.apiKey = nil

	if transport, ok := c.http.Transport.(interface {
		CloseIdleConnections()
	}); ok {
		transport.CloseIdleConnections()
	}

	return nil
}

func validateDomainRequest(
	domain string,
	origins []cdn.Origin,
) error {
	if !validDomain(domain) {
		return cdn.ErrInvalidConfig
	}

	return validateOrigins(origins)
}

func validDomain(value string) bool {
	value = strings.TrimSpace(value)

	if value == "" ||
		len(value) > 253 ||
		strings.ContainsAny(value, "/\\:@?# \r\n\x00") {
		return false
	}

	return strings.Contains(value, ".")
}

func validateOrigins(origins []cdn.Origin) error {
	if len(origins) == 0 || len(origins) > 32 {
		return cdn.ErrInvalidConfig
	}

	for _, origin := range origins {
		if strings.TrimSpace(origin.Address) == "" ||
			len(origin.Address) > 255 ||
			strings.ContainsAny(origin.Address, "\r\n\x00/@") {
			return cdn.ErrInvalidConfig
		}

		if origin.Protocol != "http" &&
			origin.Protocol != "https" &&
			origin.Protocol != "" {
			return cdn.ErrInvalidConfig
		}

		if origin.Port < 0 || origin.Port > 65535 ||
			origin.Weight < 0 || origin.Weight > 10000 {
			return cdn.ErrInvalidConfig
		}
	}

	return nil
}

func validateCacheRequest(request cdn.CacheRequest) error {
	if request.All {
		if len(request.Domains) != 0 || len(request.URLs) != 0 {
			return cdn.ErrInvalidConfig
		}
		return nil
	}

	if len(request.Domains) == 0 && len(request.URLs) == 0 {
		return cdn.ErrInvalidConfig
	}

	if len(request.Domains) > 1000 || len(request.URLs) > 10000 {
		return cdn.ErrInvalidConfig
	}

	for _, domain := range request.Domains {
		if !validDomain(domain) {
			return cdn.ErrInvalidConfig
		}
	}

	for _, value := range request.URLs {
		parsed, err := url.ParseRequestURI(value)
		if err != nil ||
			(parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.Host == "" ||
			parsed.User != nil {
			return cdn.ErrInvalidConfig
		}
	}

	return nil
}

func decodeCacheResult(
	raw json.RawMessage,
	request cdn.CacheRequest,
) *cdn.CacheResult {
	var result cdn.CacheResult

	_ = json.Unmarshal(raw, &result)

	if result.Accepted == 0 &&
		result.Failed == 0 &&
		result.JobID == "" {
		result.Accepted = len(request.Domains) + len(request.URLs)
		result.Message = "request accepted"
	}

	return &result
}

func stringValue(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok {
		return ""
	}

	text, ok := value.(string)
	if ok {
		return text
	}

	return fmt.Sprint(value)
}
