package onepanel

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
)

const maxResponseBytes int64 = 8 * 1024 * 1024

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

type apiResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func NewClient(config panel.Config) (panel.PanelProvider, error) {
	if config.AssetID <= 0 ||
		strings.TrimSpace(config.BaseURL) == "" ||
		strings.TrimSpace(config.APIKey) == "" {
		return nil, panel.ErrInvalidConfig
	}

	parsed, err := url.Parse(config.BaseURL)
	if err != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return nil, panel.ErrInvalidConfig
	}

	timeout := config.Timeout
	if timeout <= 0 || timeout > 120*time.Second {
		timeout = 15 * time.Second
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

	return &Client{
		baseURL: strings.TrimRight(config.BaseURL, "/"),
		apiKey:  config.APIKey,
		http:    httpClient,
	}, nil
}

func Signature(apiKey, timestamp string) string {
	sum := md5.Sum([]byte("1panel" + apiKey + timestamp))
	return hex.EncodeToString(sum[:])
}

func (c *Client) request(
	ctx context.Context,
	method string,
	endpoint string,
	body any,
) (json.RawMessage, error) {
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
		method,
		c.baseURL+"/"+strings.TrimLeft(endpoint, "/"),
		requestBody,
	)
	if err != nil {
		return nil, err
	}

	timestamp := strconv.FormatInt(time.Now().Unix(), 10)

	request.Header.Set(
		"1Panel-Token",
		Signature(c.apiKey, timestamp),
	)
	request.Header.Set("1Panel-Timestamp", timestamp)
	request.Header.Set("Accept", "application/json")

	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("1Panel request failed: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusUnauthorized ||
		response.StatusCode == http.StatusForbidden {
		return nil, panel.ErrUnauthorized
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, panel.ErrAPIError
	}

	data, err := io.ReadAll(
		io.LimitReader(response.Body, maxResponseBytes+1),
	)
	if err != nil {
		return nil, err
	}

	if int64(len(data)) > maxResponseBytes {
		return nil, errors.New("1Panel response too large")
	}

	var result apiResponse

	if err := json.Unmarshal(data, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	if result.Code != 0 && result.Code != http.StatusOK {
		return nil, fmt.Errorf(
			"%w: %s",
			panel.ErrAPIError,
			safeMessage(result.Message),
		)
	}

	if len(result.Data) == 0 || string(result.Data) == "null" {
		return json.RawMessage(`{}`), nil
	}

	return result.Data, nil
}

func (c *Client) get(
	ctx context.Context,
	endpoint string,
) (json.RawMessage, error) {
	return c.request(ctx, http.MethodGet, endpoint, nil)
}

func (c *Client) post(
	ctx context.Context,
	endpoint string,
	body any,
) (json.RawMessage, error) {
	return c.request(ctx, http.MethodPost, endpoint, body)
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
	}

	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	if wrapper.Items != nil {
		return wrapper.Items, nil
	}

	if wrapper.List != nil {
		return wrapper.List, nil
	}

	if wrapper.Rows != nil {
		return wrapper.Rows, nil
	}

	return []T{}, nil
}

func (c *Client) Info(ctx context.Context) (*panel.Info, error) {
	raw, err := c.get(ctx, "/api/v1/dashboard/base/os")
	if err != nil {
		return nil, err
	}

	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	return &panel.Info{
		Name:         "1Panel",
		Version:      stringValue(result, "version"),
		Hostname:     stringValue(result, "hostname"),
		OS:           stringValue(result, "os"),
		Architecture: stringValue(result, "arch"),
	}, nil
}

func (c *Client) Health(ctx context.Context) (*panel.Health, error) {
	start := time.Now()

	_, err := c.get(ctx, "/api/v1/dashboard/base/os")

	result := &panel.Health{
		Online:    err == nil,
		Latency:   time.Since(start),
		CheckedAt: time.Now().UTC(),
	}

	if err != nil {
		result.Message = "1Panel health check failed"
		return result, err
	}

	result.Message = "1Panel is reachable"
	return result, nil
}

func (c *Client) ListSites(ctx context.Context) ([]panel.Site, error) {
	raw, err := c.post(
		ctx,
		"/api/v2/websites/search",
		map[string]any{
			"page":     1,
			"pageSize": 1000,
		},
	)
	if err != nil {
		return nil, err
	}

	items, err := decodeList[json.RawMessage](raw)
	if err != nil {
		return nil, err
	}

	result := make([]panel.Site, 0, len(items))

	for _, item := range items {
		var value map[string]any

		if err := json.Unmarshal(item, &value); err != nil {
			return nil, panel.ErrInvalidResponse
		}

		name := stringValue(value, "primaryDomain")
		if name == "" {
			name = stringValue(value, "alias")
		}

		domains := stringSlice(value["domains"])
		if len(domains) == 0 && name != "" {
			domains = []string{name}
		}

		status := stringValue(value, "status")
		if status == "" {
			status = "unknown"
		}

		result = append(result, panel.Site{
			ID:      scalarString(value["id"]),
			Name:    name,
			Domains: domains,
			Status:  status,
		})
	}

	return result, nil
}

func (c *Client) CreateSite(
	ctx context.Context,
	request panel.CreateSiteRequest,
) error {
	if strings.TrimSpace(request.Name) == "" ||
		len(request.Domains) == 0 {
		return panel.ErrInvalidConfig
	}

	payload := map[string]any{
		"primaryDomain": request.Name,
		"domains":       request.Domains,
		"alias":         request.Name,
		"remark":        request.Remark,
		"websiteType":   request.Type,
	}

	if request.RootPath != "" {
		payload["path"] = request.RootPath
	}

	_, err := c.post(ctx, "/api/v2/websites", payload)
	return err
}

func (c *Client) DeleteSite(
	ctx context.Context,
	id string,
) error {
	if strings.TrimSpace(id) == "" {
		return panel.ErrInvalidConfig
	}

	_, err := c.post(
		ctx,
		"/api/v2/websites/del",
		map[string]any{
			"id":           id,
			"deleteApp":    false,
			"deleteBackup": false,
		},
	)

	return err
}

func (c *Client) ListCerts(
	ctx context.Context,
) ([]panel.Certificate, error) {
	raw, err := c.post(
		ctx,
		"/api/v2/websites/ssl/search",
		map[string]any{
			"page":     1,
			"pageSize": 1000,
		},
	)
	if err != nil {
		return nil, err
	}

	items, err := decodeList[json.RawMessage](raw)
	if err != nil {
		return nil, err
	}

	result := make([]panel.Certificate, 0, len(items))

	for _, item := range items {
		var value map[string]any

		if err := json.Unmarshal(item, &value); err != nil {
			return nil, panel.ErrInvalidResponse
		}

		cert := panel.Certificate{
			ID:      scalarString(value["id"]),
			Domains: stringSlice(value["domains"]),
			Issuer:  stringValue(value, "issuer"),
			Status:  stringValue(value, "status"),
		}

		if cert.Status == "" {
			cert.Status = "unknown"
		}

		expiry := stringValue(value, "expireDate")

		if expiry != "" {
			if parsed, err := time.Parse(time.RFC3339, expiry); err == nil {
				cert.ExpiresAt = &parsed
			}
		}

		result = append(result, cert)
	}

	return result, nil
}

func (c *Client) ListServices(
	ctx context.Context,
) ([]panel.Service, error) {
	return nil, panel.ErrNotSupported
}

func (c *Client) RestartService(
	ctx context.Context,
	name string,
) error {
	return panel.ErrNotSupported
}

func (c *Client) ListContainers(
	ctx context.Context,
) ([]panel.Container, error) {
	raw, err := c.post(
		ctx,
		"/api/v2/containers/search",
		map[string]any{
			"page":     1,
			"pageSize": 1000,
		},
	)
	if err != nil {
		return nil, err
	}

	items, err := decodeList[json.RawMessage](raw)
	if err != nil {
		return nil, err
	}

	result := make([]panel.Container, 0, len(items))

	for _, item := range items {
		var value map[string]any

		if err := json.Unmarshal(item, &value); err != nil {
			return nil, panel.ErrInvalidResponse
		}

		status := stringValue(value, "status")
		name := stringValue(value, "name")

		if name == "" {
			name = stringValue(value, "names")
		}

		result = append(result, panel.Container{
			ID:      scalarString(value["id"]),
			Name:    name,
			Image:   stringValue(value, "image"),
			Status:  status,
			Running: strings.Contains(strings.ToLower(status), "running"),
		})
	}

	return result, nil
}

func (c *Client) ContainerAction(
	ctx context.Context,
	id string,
	action panel.ContainerAction,
) error {
	if strings.TrimSpace(id) == "" || !action.Valid() {
		return panel.ErrInvalidConfig
	}

	_, err := c.post(
		ctx,
		"/api/v2/containers/operate",
		map[string]any{
			"names":   []string{id},
			"operate": string(action),
		},
	)

	return err
}

func (c *Client) Capabilities() panel.Capabilities {
	return panel.Capabilities{
		SystemInfo:       true,
		HealthCheck:      true,
		ListSites:        true,
		CreateSite:       true,
		DeleteSite:       true,
		ListCertificates: true,
		ListServices:     false,
		RestartService:   false,
		ListContainers:   true,
		ContainerAction:  true,
	}
}

func (c *Client) Close() error {
	c.apiKey = ""
	return nil
}

func stringValue(values map[string]any, key string) string {
	value, exists := values[key]
	if !exists {
		return ""
	}

	return scalarString(value)
}

func scalarString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func stringSlice(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}

	result := make([]string, 0, len(items))

	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result = append(result, text)
		}
	}

	return result
}

func safeMessage(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")

	if len(value) > 256 {
		return value[:256]
	}

	return value
}
