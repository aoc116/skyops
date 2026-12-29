package bt

import (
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

	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: timeout,
			CheckRedirect: func(
				req *http.Request,
				via []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		}
	} else {
		copyClient := *client
		copyClient.Timeout = timeout
		copyClient.CheckRedirect = func(
			req *http.Request,
			via []*http.Request,
		) error {
			return http.ErrUseLastResponse
		}
		client = &copyClient
	}

	return &Client{
		baseURL: strings.TrimRight(config.BaseURL, "/"),
		apiKey:  config.APIKey,
		http:    client,
	}, nil
}

func Signature(apiKey, timestamp string) string {
	inner := md5.Sum([]byte(apiKey))
	outer := md5.Sum([]byte(timestamp + hex.EncodeToString(inner[:])))
	return hex.EncodeToString(outer[:])
}

func (c *Client) request(
	ctx context.Context,
	endpoint string,
	values url.Values,
) (json.RawMessage, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)

	if values == nil {
		values = make(url.Values)
	}

	values.Set("request_time", timestamp)
	values.Set("request_token", Signature(c.apiKey, timestamp))

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/"+strings.TrimLeft(endpoint, "/"),
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("BT panel request failed: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusUnauthorized ||
		response.StatusCode == http.StatusForbidden {
		return nil, panel.ErrUnauthorized
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, panel.ErrAPIError
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}

	if int64(len(body)) > maxResponseBytes {
		return nil, errors.New("BT response too large")
	}

	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	if status, ok := result["status"].(bool); ok && !status {
		message, _ := result["msg"].(string)
		if message == "" {
			return nil, panel.ErrAPIError
		}
		return nil, fmt.Errorf("%w: %s", panel.ErrAPIError, safeMessage(message))
	}

	return json.RawMessage(body), nil
}

func (c *Client) Info(ctx context.Context) (*panel.Info, error) {
	raw, err := c.request(ctx, "system", url.Values{
		"action": {"GetSystemTotal"},
	})
	if err != nil {
		return nil, err
	}

	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	return &panel.Info{
		Name:     "BT Panel",
		Version:  stringValue(result, "version"),
		OS:       stringValue(result, "system"),
		Hostname: stringValue(result, "hostname"),
	}, nil
}

func (c *Client) Health(ctx context.Context) (*panel.Health, error) {
	start := time.Now()
	_, err := c.Info(ctx)

	result := &panel.Health{
		Online:    err == nil,
		Latency:   time.Since(start),
		CheckedAt: time.Now().UTC(),
	}

	if err != nil {
		result.Message = "BT panel health check failed"
		return result, err
	}

	result.Message = "BT panel is reachable"
	return result, nil
}

func (c *Client) ListSites(ctx context.Context) ([]panel.Site, error) {
	raw, err := c.request(ctx, "data", url.Values{
		"action": {"getData"},
		"table":  {"sites"},
		"limit":  {"1000"},
		"p":      {"1"},
		"search": {""},
	})
	if err != nil {
		return nil, err
	}

	var result struct {
		Data []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Path       string `json:"path"`
			Status     string `json:"status"`
			PHPVersion string `json:"phpversion"`
			Domain     string `json:"domain"`
		} `json:"data"`
	}

	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	sites := make([]panel.Site, 0, len(result.Data))
	for _, item := range result.Data {
		sites = append(sites, panel.Site{
			ID:         strconv.FormatInt(item.ID, 10),
			Name:       item.Name,
			Domains:    parseDomains(item.Domain),
			RootPath:   item.Path,
			Status:     item.Status,
			PHPVersion: item.PHPVersion,
		})
	}

	return sites, nil
}

func (c *Client) CreateSite(
	ctx context.Context,
	request panel.CreateSiteRequest,
) error {
	if strings.TrimSpace(request.Name) == "" ||
		strings.TrimSpace(request.RootPath) == "" ||
		len(request.Domains) == 0 {
		return panel.ErrInvalidConfig
	}

	domains, err := json.Marshal(map[string]any{
		"domain":     request.Name,
		"domainlist": request.Domains,
		"count":      len(request.Domains),
	})
	if err != nil {
		return err
	}

	phpType := ""
	phpVersion := "00"

	if request.PHPVersion != "" {
		phpType = "PHP"
		phpVersion = request.PHPVersion
	}

	port := request.Port
	if port == 0 {
		port = 80
	}

	raw, err := c.request(ctx, "site", url.Values{
		"action":  {"AddSite"},
		"webname": {string(domains)},
		"path":    {request.RootPath},
		"type":    {phpType},
		"version": {phpVersion},
		"port":    {strconv.Itoa(port)},
		"ps":      {request.Remark},
		"ftp":     {"false"},
		"sql":     {"false"},
	})
	if err != nil {
		return err
	}

	var result struct {
		SiteStatus bool `json:"siteStatus"`
	}

	if err := json.Unmarshal(raw, &result); err != nil {
		return panel.ErrInvalidResponse
	}

	if !result.SiteStatus {
		return panel.ErrAPIError
	}

	return nil
}

func (c *Client) DeleteSite(ctx context.Context, id string) error {
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return panel.ErrInvalidConfig
	}

	sites, err := c.ListSites(ctx)
	if err != nil {
		return err
	}

	for _, site := range sites {
		if site.ID != id {
			continue
		}

		raw, err := c.request(ctx, "site", url.Values{
			"action":  {"DeleteSite"},
			"id":      {id},
			"webname": {site.Name},
		})
		if err != nil {
			return err
		}

		var result struct {
			Status bool `json:"status"`
		}

		if err := json.Unmarshal(raw, &result); err != nil {
			return panel.ErrInvalidResponse
		}

		if !result.Status {
			return panel.ErrAPIError
		}

		return nil
	}

	return panel.ErrAPIError
}

func (c *Client) ListCerts(ctx context.Context) ([]panel.Certificate, error) {
	raw, err := c.request(ctx, "ssl", url.Values{
		"action": {"GetCertList"},
	})
	if err != nil {
		return nil, err
	}

	var result struct {
		Data []struct {
			Hash     string   `json:"hash"`
			ID       string   `json:"id"`
			Domains  []string `json:"domains"`
			Subject  string   `json:"subject"`
			NotAfter string   `json:"not_after"`
		} `json:"data"`
	}

	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, panel.ErrInvalidResponse
	}

	certificates := make([]panel.Certificate, 0, len(result.Data))

	for _, item := range result.Data {
		id := item.Hash
		if id == "" {
			id = item.ID
		}

		cert := panel.Certificate{
			ID:      id,
			Domains: item.Domains,
			Issuer:  item.Subject,
			Status:  "unknown",
		}

		if item.NotAfter != "" {
			if expiry, err := parseBTTime(item.NotAfter); err == nil {
				cert.ExpiresAt = &expiry
			}
		}

		certificates = append(certificates, cert)
	}

	return certificates, nil
}

func (c *Client) ListServices(ctx context.Context) ([]panel.Service, error) {
	return nil, panel.ErrNotSupported
}

func (c *Client) RestartService(ctx context.Context, name string) error {
	allowed := map[string]bool{
		"nginx": true, "httpd": true, "apache": true,
		"mysqld": true, "redis": true, "pure-ftpd": true,
		"tomcat": true,
	}

	name = strings.ToLower(strings.TrimSpace(name))
	if !allowed[name] {
		return panel.ErrNotSupported
	}

	raw, err := c.request(ctx, "system", url.Values{
		"action": {"ServiceAdmin"},
		"name":   {name},
		"type":   {"restart"},
	})
	if err != nil {
		return err
	}

	var result struct {
		Status bool `json:"status"`
	}

	if err := json.Unmarshal(raw, &result); err != nil {
		return panel.ErrInvalidResponse
	}

	if !result.Status {
		return panel.ErrAPIError
	}

	return nil
}

func (c *Client) ListContainers(ctx context.Context) ([]panel.Container, error) {
	return nil, panel.ErrNotSupported
}

func (c *Client) ContainerAction(
	ctx context.Context,
	id string,
	action panel.ContainerAction,
) error {
	return panel.ErrNotSupported
}

func (c *Client) Capabilities() panel.Capabilities {
	return panel.Capabilities{
		SystemInfo:       true,
		HealthCheck:      true,
		ListSites:        true,
		CreateSite:       true,
		DeleteSite:       true,
		ListCertificates: true,
		RestartService:   true,
	}
}

func (c *Client) Close() error {
	c.apiKey = ""
	return nil
}

func stringValue(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}

func parseDomains(value string) []string {
	var result []string

	for _, item := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '\n' || r == ',' || r == ';'
	}) {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}

	return result
}

func parseBTTime(value string) (time.Time, error) {
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return parsed, nil
		}
	}

	return time.Time{}, errors.New("unsupported BT time format")
}

func safeMessage(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	if len(value) > 256 {
		return value[:256]
	}
	return value
}
