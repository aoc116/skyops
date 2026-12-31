package assets

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"gorm.io/gorm"
)

var (
	ErrAssetNotFound       = errors.New("asset not found")
	ErrInvalidAsset        = errors.New("invalid asset")
	ErrAssetAccessDenied   = errors.New("asset access denied")
	ErrInvalidCredential   = errors.New("invalid credential")
	ErrUnsafeTarget        = errors.New("unsafe connection target")
	ErrUnsupportedTestMode = errors.New("unsupported connection test mode")
)

type Service struct {
	assets       *repository.AssetRepository
	credentials  *repository.CredentialRepository
	users        *repository.UserRepository
	roles        *repository.RoleRepository
	linuxMetrics *LinuxMetricsCoordinator
	metricsStore interface {
		ClearLinuxMetrics(ctx context.Context, assetID int64) error
	}
	groups *repository.AssetGroupRepository
}

func (s *Service) SetAssetGroups(groups *repository.AssetGroupRepository) {
	s.groups = groups
}

func (s *Service) SetLinuxMetricsCoordinator(coordinator *LinuxMetricsCoordinator) {
	s.linuxMetrics = coordinator
}

func (s *Service) SetLinuxMetricsStore(store interface {
	ClearLinuxMetrics(ctx context.Context, assetID int64) error
}) {
	s.metricsStore = store
}

func (s *Service) CollectHealthMetrics(
	ctx context.Context,
	assetID int64,
	osType string,
	port int,
	credentialBound bool,
) LinuxMetricsProbeResult {
	if s == nil || s.linuxMetrics == nil {
		if osType != "linux" {
			return LinuxMetricsProbeResult{}
		}

		return LinuxMetricsProbeResult{
			MetricsError: "Linux 指标采集服务未初始化",
		}
	}

	return s.linuxMetrics.Probe(ctx, LinuxMetricsProbeRequest{
		AssetID:         assetID,
		OSType:          osType,
		Port:            port,
		CredentialBound: credentialBound,
	})
}

func NewService(
	assets *repository.AssetRepository,
	credentials *repository.CredentialRepository,
	users *repository.UserRepository,
	roles *repository.RoleRepository,
) *Service {
	return &Service{
		assets:      assets,
		credentials: credentials,
		users:       users,
		roles:       roles,
	}
}

func (s *Service) Create(
	ctx context.Context,
	userID int64,
	request CreateRequest,
) (*AssetResponse, error) {
	if err := validateCreateRequest(request); err != nil {
		return nil, err
	}

	exists, err := s.assets.ExistsCode(ctx, request.Code, 0)
	if err != nil {
		return nil, fmt.Errorf("check asset code: %w", err)
	}

	if exists {
		return nil, errors.New("asset code already exists")
	}

	status := models.AssetStatusEnabled
	if request.Status != nil {
		status = models.AssetStatus(*request.Status)
	}

	if request.GroupID != nil {
		if err := s.requireAssetGroup(ctx, *request.GroupID); err != nil {
			return nil, err
		}
	}

	asset := &models.Asset{
		Name:             strings.TrimSpace(request.Name),
		GroupID:          request.GroupID,
		Code:             strings.TrimSpace(request.Code),
		Type:             request.Type,
		Host:             strings.TrimSpace(request.Host),
		Port:             request.Port,
		Description:      request.Description,
		Provider:         strings.TrimSpace(request.Provider),
		Metadata:         normalizeMetadata(request.Metadata),
		Tags:             normalizeTags(request.Tags),
		Status:           status,
		LastHealthStatus: models.AssetHealthUnknown,
		CreatedBy:        &userID,
		UpdatedBy:        &userID,
	}

	err = s.assets.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(asset).Error; err != nil {
			return err
		}

		if request.CredentialID != nil {
			return bindCredentialTx(
				ctx,
				tx,
				asset.ID,
				request.CredentialID,
			)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("create asset: %w", err)
	}

	return toAssetResponse(asset, request.CredentialID != nil), nil
}

func (s *Service) Update(
	ctx context.Context,
	userID int64,
	id int64,
	request UpdateRequest,
) (*AssetResponse, error) {
	if id <= 0 {
		return nil, ErrInvalidAsset
	}

	if err := validateUpdateRequest(request); err != nil {
		return nil, err
	}

	asset, err := s.assets.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}

	exists, err := s.assets.ExistsCode(ctx, request.Code, id)
	if err != nil {
		return nil, err
	}

	if exists {
		return nil, errors.New("asset code already exists")
	}

	status := asset.Status
	if request.Status != nil {
		status = models.AssetStatus(*request.Status)
	}

	updated := *asset
	updated.Name = strings.TrimSpace(request.Name)
	updated.Code = strings.TrimSpace(request.Code)
	updated.Type = request.Type
	updated.Host = strings.TrimSpace(request.Host)
	updated.Port = request.Port
	updated.Description = request.Description
	updated.Provider = strings.TrimSpace(request.Provider)
	updated.Metadata = normalizeMetadata(request.Metadata)
	updated.Tags = normalizeTags(request.Tags)
	updated.Status = status
	updated.UpdatedBy = &userID

	wasLinux := asset.IsLinuxSSHAsset()

	groupPresent, groupID, err := parseAssetGroupID(request.GroupID, len(request.GroupID) > 0)
	if err != nil {
		return nil, err
	}
	if groupPresent && groupID != nil {
		if err := s.requireAssetGroup(ctx, *groupID); err != nil {
			return nil, err
		}
	}
	if groupPresent {
		updated.GroupID = groupID
	}

	err = s.assets.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"name":        updated.Name,
			"code":        updated.Code,
			"type":        updated.Type,
			"host":        updated.Host,
			"port":        updated.Port,
			"description": updated.Description,
			"provider":    updated.Provider,
			"metadata":    updated.Metadata,
			"tags":        updated.Tags,
			"status":      updated.Status,
			"updated_by":  userID,
			"updated_at":  time.Now().UTC(),
		}
		if groupPresent {
			updates["group_id"] = groupID
		}

		if err := tx.Model(&models.Asset{}).
			Where("id = ?", id).
			Updates(updates).Error; err != nil {
			return err
		}

		if request.CredentialID != nil {
			if err := bindCredentialTx(
				ctx,
				tx,
				id,
				request.CredentialID,
			); err != nil {
				return err
			}

			updated.CredentialID = request.CredentialID
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("update asset: %w", err)
	}

	if wasLinux && !updated.IsLinuxSSHAsset() && s.metricsStore != nil {
		if err := s.metricsStore.ClearLinuxMetrics(ctx, id); err != nil {
			return nil, err
		}
		updated.LastMetrics = nil
		updated.LastMetricsAt = nil
	}

	configured := updated.CredentialID != nil

	return toAssetResponse(&updated, configured), nil
}

func (s *Service) Delete(
	ctx context.Context,
	id int64,
) error {
	if id <= 0 {
		return ErrInvalidAsset
	}

	_, err := s.assets.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAssetNotFound
		}
		return err
	}

	return s.assets.Delete(ctx, id)
}

func (s *Service) Get(
	ctx context.Context,
	id int64,
) (*AssetResponse, error) {
	asset, err := s.assets.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}

	return toAssetResponse(asset, asset.CredentialID != nil), nil
}

func (s *Service) List(
	ctx context.Context,
	query QueryRequest,
) (*AssetListResponse, error) {
	return s.ListForUser(ctx, 0, query)
}

func (s *Service) ListForUser(
	ctx context.Context,
	userID int64,
	query QueryRequest,
) (*AssetListResponse, error) {
	page, pageSize := normalizePagination(
		query.Page,
		query.PageSize,
	)

	filter := repository.AssetFilter{
		Type:     query.Type,
		Group:    query.Group,
		Env:      query.Env,
		Tag:      query.Tag,
		Keyword:  query.Keyword,
		Provider: query.Provider,
		Status:   query.Status,
		GroupID:  query.GroupID,
	}

	if userID > 0 {
		all, ownerID, groupIDs, scopeErr := s.visibleAssetScope(ctx, userID)
		if scopeErr != nil {
			return nil, scopeErr
		}
		if !all {
			filter.OwnerID = ownerID
			filter.AllowedGroupIDs = groupIDs
			filter.RestrictVisibility = true
		}
	}

	items, total, err := s.assets.List(
		ctx,
		page,
		pageSize,
		filter,
	)
	if err != nil {
		return nil, err
	}

	result := make([]AssetResponse, 0, len(items))

	for i := range items {
		result = append(
			result,
			*toAssetResponse(
				&items[i],
				items[i].CredentialID != nil,
			),
		)
	}

	return &AssetListResponse{
		Items: result,
		Pagination: Pagination{
			Page:     page,
			PageSize: pageSize,
			Total:    total,
		},
	}, nil
}

func (s *Service) BindCredential(
	ctx context.Context,
	assetID int64,
	credentialID *int64,
) error {
	if assetID <= 0 {
		return ErrInvalidAsset
	}

	_, err := s.assets.GetByID(ctx, assetID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAssetNotFound
		}
		return err
	}

	if credentialID != nil {
		if *credentialID <= 0 {
			return ErrInvalidCredential
		}

		credential, err := s.credentials.GetByID(ctx, *credentialID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidCredential
			}
			return err
		}

		if credential.AssetID != nil &&
			*credential.AssetID != assetID {
			return ErrInvalidCredential
		}
	}

	return s.assets.BindCredential(
		ctx,
		assetID,
		credentialID,
	)
}

func (s *Service) GetCredentialMetadata(
	ctx context.Context,
	assetID int64,
) (*CredentialMetadataResponse, error) {
	credential, err := s.assets.GetCredential(ctx, assetID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredential
		}
		return nil, err
	}

	return &CredentialMetadataResponse{
		ID:             credential.ID,
		Name:           credential.Name,
		CredentialType: credential.CredentialType,
		Username:       credential.Username,
		Status:         credential.Status,
		CreatedAt:      credential.CreatedAt,
		UpdatedAt:      credential.UpdatedAt,
		Configured:     len(credential.Ciphertext) > 16,
	}, nil
}

func (s *Service) TestConnection(
	ctx context.Context,
	id int64,
	mode string,
) (*TestResponse, error) {
	asset, err := s.assets.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}

	if asset.Status != models.AssetStatusEnabled {
		return nil, errors.New("asset is disabled or locked")
	}

	if mode == "" {
		mode = asset.MetadataString("health_check_scheme")
	}

	if mode == "" {
		mode = "tcp"
	}

	if mode != "tcp" && mode != "http" && mode != "https" {
		return nil, ErrUnsupportedTestMode
	}

	if asset.Host == "" {
		return nil, errors.New("asset host is empty")
	}

	if asset.Port == nil || *asset.Port <= 0 || *asset.Port > 65535 {
		return nil, errors.New("asset port is invalid")
	}

	address, err := validateTarget(ctx, asset.Host, *asset.Port)
	if err != nil {
		return nil, err
	}

	start := time.Now()

	var (
		success    bool
		httpStatus int
		message    string
	)

	switch mode {
	case "tcp":
		success, message = testTCP(ctx, address)

	case "http", "https":
		success, httpStatus, message = testHTTP(
			ctx,
			asset,
			address,
			mode,
		)
	}

	latency := time.Since(start)

	healthStatus := models.AssetHealthUnhealthy

	if success {
		healthStatus = models.AssetHealthHealthy
	}

	updateErr := s.assets.UpdateHealth(
		ctx,
		id,
		healthStatus,
	)

	if updateErr != nil {
		return nil, fmt.Errorf("update asset health: %w", updateErr)
	}

	response := &TestResponse{
		AssetID:    id,
		Success:    success,
		Online:     success,
		Status:     string(healthStatus),
		Mode:       mode,
		Address:    address,
		LatencyMS:  latency.Milliseconds(),
		HTTPStatus: httpStatus,
		Message:    message,
		TestedAt:   time.Now().UTC(),
	}

	if success && asset.IsLinuxSSHAsset() {
		metricsResult := s.CollectHealthMetrics(
			ctx,
			asset.ID,
			"linux",
			*asset.Port,
			asset.CredentialID != nil && *asset.CredentialID > 0,
		)
		response.LinuxMetrics = metricsResult.LinuxMetrics
		response.MetricsError = metricsResult.MetricsError
		response.MetricsCollectedAt = metricsResult.MetricsCollectedAt
	}

	return response, nil
}

func (s *Service) Health(
	ctx context.Context,
	id int64,
) (*HealthResponse, error) {
	asset, err := s.assets.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}

	healthy := asset.LastHealthStatus == models.AssetHealthHealthy

	return &HealthResponse{
		AssetID:     asset.ID,
		Status:      asset.LastHealthStatus,
		LastCheckAt: asset.LastHealthCheckAt,
		Healthy:     healthy,
	}, nil
}

func (s *Service) CanAccess(
	ctx context.Context,
	userID int64,
	assetID int64,
) (bool, error) {
	if userID <= 0 || assetID <= 0 {
		return false, nil
	}

	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}

	if user.Status != 1 {
		return false, nil
	}

	if user.IsSuperuser {
		return true, nil
	}

	asset, err := s.assets.GetByID(ctx, assetID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}

	if asset.CreatedBy != nil && *asset.CreatedBy == userID {
		return true, nil
	}

	if asset.GroupID != nil {
		ok, groupErr := s.userInAssetGroup(ctx, userID, *asset.GroupID)
		if groupErr != nil {
			return false, groupErr
		}
		if ok {
			return true, nil
		}
	}

	return false, nil
}

func (s *Service) userInAssetGroup(ctx context.Context, userID, groupID int64) (bool, error) {
	var count int64
	err := s.assets.DB().WithContext(ctx).
		Table("user_asset_groups").
		Where("user_id = ? AND group_id = ?", userID, groupID).
		Count(&count).Error
	return count > 0, err
}

func (s *Service) visibleAssetScope(ctx context.Context, userID int64) (all bool, ownerID int64, groupIDs []int64, err error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return false, 0, nil, err
	}
	if user.IsSuperuser {
		return true, 0, nil, nil
	}
	if err := s.assets.DB().WithContext(ctx).
		Table("user_asset_groups").
		Where("user_id = ?", userID).
		Pluck("group_id", &groupIDs).Error; err != nil {
		return false, 0, nil, err
	}
	return false, userID, groupIDs, nil
}

func validateCreateRequest(request CreateRequest) error {
	if strings.TrimSpace(request.Name) == "" ||
		strings.TrimSpace(request.Code) == "" {
		return errors.New("asset name and code are required")
	}

	if !request.Type.Valid() {
		return errors.New("unsupported asset type")
	}

	if len(request.Name) > 128 ||
		len(request.Code) > 128 ||
		len(request.Host) > 255 {
		return ErrInvalidAsset
	}

	if request.Port != nil &&
		(*request.Port < 1 || *request.Port > 65535) {
		return errors.New("invalid asset port")
	}

	if request.Status != nil &&
		*request.Status != 0 &&
		*request.Status != 1 &&
		*request.Status != 2 {
		return errors.New("invalid asset status")
	}

	return validateMetadata(request.Metadata, request.Tags)
}

func validateUpdateRequest(request UpdateRequest) error {
	return validateCreateRequest(CreateRequest{
		Name:     request.Name,
		Code:     request.Code,
		Type:     request.Type,
		Host:     request.Host,
		Port:     request.Port,
		Metadata: request.Metadata,
		Tags:     request.Tags,
		Status:   request.Status,
	})
}

func validateMetadata(
	metadata map[string]any,
	tags []string,
) error {
	if len(metadata) > 64 {
		return errors.New("too many metadata fields")
	}

	if len(tags) > 100 {
		return errors.New("too many asset tags")
	}

	for key, value := range metadata {
		lowerKey := strings.ToLower(strings.TrimSpace(key))

		forbidden := []string{
			"password",
			"passwd",
			"secret",
			"token",
			"private_key",
			"privatekey",
			"api_key",
			"apikey",
			"authorization",
			"credential",
		}

		for _, keyword := range forbidden {
			if strings.Contains(lowerKey, keyword) {
				return fmt.Errorf(
					"sensitive metadata field is not allowed: %s",
					key,
				)
			}
		}

		if strings.TrimSpace(key) == "" || len(key) > 64 {
			return errors.New("invalid metadata key")
		}

		switch value.(type) {
		case nil, string, bool, float64, int, int64:
		case map[string]any, []any:
			return fmt.Errorf("nested metadata is not allowed: %s", key)
		default:
			return fmt.Errorf("unsupported metadata value: %s", key)
		}
	}

	for _, tag := range tags {
		if strings.TrimSpace(tag) == "" || len(tag) > 64 {
			return errors.New("invalid asset tag")
		}
	}

	return nil
}

func normalizeMetadata(
	metadata map[string]any,
) map[string]any {
	if metadata == nil {
		return map[string]any{}
	}

	result := make(map[string]any, len(metadata))

	for key, value := range metadata {
		result[key] = value
	}

	return result
}

func normalizeTags(tags []string) []string {
	result := make([]string, 0, len(tags))
	seen := make(map[string]struct{})

	for _, tag := range tags {
		tag = strings.TrimSpace(tag)

		if tag == "" {
			continue
		}

		if _, exists := seen[tag]; exists {
			continue
		}

		seen[tag] = struct{}{}
		result = append(result, tag)
	}

	return result
}

func normalizePagination(
	page int,
	pageSize int,
) (int, int) {
	if page < 1 {
		page = 1
	}

	if pageSize < 1 {
		pageSize = 20
	}

	if pageSize > 100 {
		pageSize = 100
	}

	return page, pageSize
}

func (s *Service) requireAssetGroup(ctx context.Context, groupID int64) error {
	if groupID <= 0 {
		return ErrAssetGroupInvalid
	}
	if s.groups == nil {
		return errors.New("asset group repository unavailable")
	}
	_, err := s.groups.GetByID(ctx, groupID)
	return err
}

func linuxMetricsForResponse(asset *models.Asset) json.RawMessage {
	if asset == nil || !asset.IsLinuxSSHAsset() || len(asset.LastMetrics) == 0 {
		return nil
	}

	return asset.LastMetrics
}

func linuxMetricsAtForResponse(asset *models.Asset) *time.Time {
	if asset == nil || !asset.IsLinuxSSHAsset() {
		return nil
	}

	return asset.LastMetricsAt
}

func toAssetResponse(
	asset *models.Asset,
	credentialConfigured bool,
) *AssetResponse {
	asset.Normalize()

	return &AssetResponse{
		ID:                   asset.ID,
		Name:                 asset.Name,
		Code:                 asset.Code,
		Type:                 asset.Type,
		Host:                 asset.Host,
		Port:                 asset.Port,
		Description:          asset.Description,
		Provider:             asset.Provider,
		Metadata:             asset.Metadata,
		Tags:                 asset.Tags,
		Status:               asset.Status,
		CredentialID:         asset.CredentialID,
		CredentialConfigured: credentialConfigured,
		LastHealthStatus:     asset.LastHealthStatus,
		LastHealthCheckAt:    asset.LastHealthCheckAt,
		LastMetrics:          linuxMetricsForResponse(asset),
		LastMetricsAt:        linuxMetricsAtForResponse(asset),
		GroupID:              asset.GroupID,
		GroupName:            asset.GroupName,
		CreatedBy:            asset.CreatedBy,
		UpdatedBy:            asset.UpdatedBy,
		CreatedAt:            asset.CreatedAt,
		UpdatedAt:            asset.UpdatedAt,
	}
}

func validateTarget(
	ctx context.Context,
	host string,
	port int,
) (string, error) {
	host = strings.TrimSpace(host)

	if host == "" ||
		strings.ContainsAny(host, "\r\n\t /\\@") {
		return "", ErrUnsafeTarget
	}

	if strings.HasPrefix(host, "[") &&
		strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}

	if port < 1 || port > 65535 {
		return "", ErrInvalidAsset
	}

	resolveContext, cancel := context.WithTimeout(
		ctx,
		3*time.Second,
	)
	defer cancel()

	var ips []net.IP

	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(
			resolveContext,
			host,
		)
		if err != nil {
			return "", errors.New("asset host DNS resolution failed")
		}

		for _, item := range resolved {
			ips = append(ips, item.IP)
		}
	}

	if len(ips) == 0 {
		return "", errors.New("asset host has no usable address")
	}

	for _, ip := range ips {
		if ip.IsLoopback() ||
			ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() ||
			ip.IsMulticast() ||
			ip.IsUnspecified() {
			return "", ErrUnsafeTarget
		}
	}

	return net.JoinHostPort(
		ips[0].String(),
		strconv.Itoa(port),
	), nil
}

func testTCP(
	ctx context.Context,
	address string,
) (bool, string) {
	dialer := net.Dialer{
		Timeout: 5 * time.Second,
	}

	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return false, "TCP connection failed"
	}

	_ = conn.Close()

	return true, "TCP connection successful"
}

func testHTTP(
	ctx context.Context,
	asset *models.Asset,
	address string,
	mode string,
) (bool, int, string) {
	path := asset.MetadataString("health_check_path")

	if path == "" {
		path = "/"
	}

	if !strings.HasPrefix(path, "/") ||
		strings.HasPrefix(path, "//") ||
		strings.ContainsAny(path, "\r\n") {
		return false, 0, "invalid health check path"
	}

	target := (&url.URL{
		Scheme: mode,
		Host:   address,
		Path:   path,
	}).String()

	requestContext, cancel := context.WithTimeout(
		ctx,
		8*time.Second,
	)
	defer cancel()

	request, err := http.NewRequestWithContext(
		requestContext,
		http.MethodGet,
		target,
		nil,
	)

	if err != nil {
		return false, 0, "create HTTP request failed"
	}

	request.Host = asset.Host
	request.Header.Set(
		"User-Agent",
		"Xiagaoxiagmu-HealthCheck/1.0",
	)

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			ServerName: asset.Host,
			MinVersion: tls.VersionTLS12,
		},
		MaxIdleConns:        2,
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     5 * time.Second,
	}

	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(
			request *http.Request,
			via []*http.Request,
		) error {
			return http.ErrUseLastResponse
		},
	}

	result, err := client.Do(request)
	if err != nil {
		return false, 0, "HTTP connection failed"
	}

	defer result.Body.Close()

	success := result.StatusCode >= 200 &&
		result.StatusCode < 400

	if success {
		return true, result.StatusCode, "HTTP connection successful"
	}

	return false, result.StatusCode, "HTTP returned unsuccessful status"
}

func bindCredentialTx(
	ctx context.Context,
	tx *gorm.DB,
	assetID int64,
	credentialID *int64,
) error {
	var asset models.Asset

	if err := tx.WithContext(ctx).
		First(&asset, assetID).Error; err != nil {
		return err
	}

	if asset.CredentialID != nil &&
		(credentialID == nil ||
			*asset.CredentialID != *credentialID) {
		var oldCredential models.Credential

		if err := tx.First(
			&oldCredential,
			*asset.CredentialID,
		).Error; err == nil {
			if oldCredential.AssetID != nil &&
				*oldCredential.AssetID == assetID {
				if err := tx.Model(&oldCredential).
					Update("asset_id", nil).Error; err != nil {
					return err
				}
			}
		}
	}

	if credentialID != nil {
		var credential models.Credential

		if err := tx.Where(
			"id = ? AND status = ?",
			*credentialID,
			1,
		).First(&credential).Error; err != nil {
			return err
		}

		if credential.AssetID != nil &&
			*credential.AssetID != assetID {
			return ErrInvalidCredential
		}

		if credential.AssetID == nil {
			if err := tx.Model(&credential).
				Update("asset_id", assetID).Error; err != nil {
				return err
			}
		}
	}

	return tx.Model(&asset).
		Update("credential_id", credentialID).Error
}
