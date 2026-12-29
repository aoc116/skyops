package relays

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"gorm.io/gorm"
)

var (
	ErrInvalidRelay       = errors.New("invalid relay node")
	ErrRelayNotAvailable  = errors.New("no healthy relay node available")
	ErrRelayUnsafeAddress = errors.New("unsafe relay address")
	ErrRelayTLSRequired   = errors.New("remote guacd requires TLS")
)

type Service struct {
	repository *repository.RelayNodeRepository

	dialTimeout time.Duration
}

func NewService(
	repo *repository.RelayNodeRepository,
) *Service {
	return &Service{
		repository:  repo,
		dialTimeout: 5 * time.Second,
	}
}

func (s *Service) Create(
	ctx context.Context,
	userID int64,
	request CreateRelayRequest,
) (*RelayResponse, error) {
	node := &models.RelayNode{
		Name:           request.Name,
		Region:         request.Region,
		LineTag:        request.LineTag,
		Address:        request.Address,
		Port:           request.Port,
		ProtocolMode:   request.ProtocolMode,
		TLSServerName:  request.TLSServerName,
		TLSCAPEM:       request.TLSCAPEM,
		Status:         models.RelayStatusEnabled,
		HealthStatus:   models.RelayHealthUnknown,
		LatencyMS:      -1,
		Weight:         request.Weight,
		Priority:       request.Priority,
		MaxConnections: request.MaxConnections,
		Description:    request.Description,
		CreatedBy:      &userID,
		UpdatedBy:      &userID,
	}

	node.Normalize()

	if err := validateRelay(node); err != nil {
		return nil, err
	}

	if err := s.repository.Create(ctx, node); err != nil {
		return nil, fmt.Errorf("create relay node: %w", err)
	}

	response := toRelayResponse(node)

	return &response, nil
}

func (s *Service) Update(
	ctx context.Context,
	userID int64,
	id int64,
	request UpdateRelayRequest,
) (*RelayResponse, error) {
	node, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	node.Name = request.Name
	node.Region = request.Region
	node.LineTag = request.LineTag
	node.Address = request.Address
	node.Port = request.Port
	node.ProtocolMode = request.ProtocolMode
	node.TLSServerName = request.TLSServerName
	if request.TLSCAPEM != nil {
		node.TLSCAPEM = *request.TLSCAPEM
	}
	node.Weight = request.Weight
	node.Priority = request.Priority
	node.MaxConnections = request.MaxConnections
	node.Description = request.Description
	node.Status = request.Status
	node.UpdatedBy = &userID

	node.Normalize()

	if err := validateRelay(node); err != nil {
		return nil, err
	}

	if err := s.repository.Update(ctx, node); err != nil {
		return nil, err
	}

	response := toRelayResponse(node)

	return &response, nil
}

func (s *Service) Delete(
	ctx context.Context,
	id int64,
) error {
	return s.repository.Delete(ctx, id)
}

func (s *Service) Get(
	ctx context.Context,
	id int64,
) (*RelayResponse, error) {
	node, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	response := toRelayResponse(node)

	return &response, nil
}

func (s *Service) List(
	ctx context.Context,
	query RelayListQuery,
) (*RelayListResponse, error) {
	page := query.Page
	pageSize := query.PageSize

	if page < 1 {
		page = 1
	}

	if pageSize < 1 {
		pageSize = 20
	}

	if pageSize > 100 {
		pageSize = 100
	}

	nodes, total, err := s.repository.List(
		ctx,
		page,
		pageSize,
		query.Keyword,
		query.Region,
		query.LineTag,
		query.Status,
	)

	if err != nil {
		return nil, err
	}

	result := make([]RelayResponse, 0, len(nodes))

	for i := range nodes {
		result = append(result, toRelayResponse(&nodes[i]))
	}

	return &RelayListResponse{
		Items:    result,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func validateRelay(node *models.RelayNode) error {
	if node == nil {
		return ErrInvalidRelay
	}

	node.Normalize()

	if node.Name == "" ||
		node.Address == "" ||
		len(node.Name) > 128 ||
		len(node.Address) > 255 {
		return ErrInvalidRelay
	}

	if node.Port < 1 || node.Port > 65535 {
		return ErrInvalidRelay
	}

	if node.Weight < 1 || node.Weight > 10000 ||
		node.Priority < 1 || node.Priority > 10000 {
		return ErrInvalidRelay
	}

	if node.MaxConnections < 1 ||
		node.MaxConnections > 100000 {
		return ErrInvalidRelay
	}

	if node.Status != models.RelayStatusEnabled &&
		node.Status != models.RelayStatusDisabled {
		return ErrInvalidRelay
	}

	host := strings.Trim(node.Address, "[]")

	if strings.ContainsAny(host, "\r\n\t /\\@") {
		return ErrRelayUnsafeAddress
	}

	switch node.ProtocolMode {
	case models.RelayProtocolGUCLocal:
		if !isLoopbackHost(host) {
			return ErrRelayUnsafeAddress
		}

		if node.TLSCAPEM != "" || node.TLSServerName != "" {
			return errors.New("local guacd must not define remote TLS configuration")
		}

	case models.RelayProtocolGUCADTLS:
		if node.TLSServerName == "" {
			if net.ParseIP(host) == nil {
				node.TLSServerName = host
			} else {
				return errors.New("TLS server name is required for IP endpoints")
			}
		}

		if len(node.TLSCAPEM) > 1<<20 {
			return errors.New("custom CA certificate exceeds 1 MiB")
		}

		if node.TLSCAPEM != "" {
			pool := x509.NewCertPool()

			if !pool.AppendCertsFromPEM([]byte(node.TLSCAPEM)) {
				return errors.New("invalid TLS CA certificate")
			}
		}

	default:
		return ErrInvalidRelay
	}

	return nil
}

func isLoopbackHost(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))

	return ip != nil && ip.IsLoopback()
}

func (s *Service) Probe(
	ctx context.Context,
	id int64,
) (*RelayProbeResponse, error) {
	node, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !node.IsEnabled() {
		return nil, errors.New("relay node is disabled")
	}

	if err := validateRelay(node); err != nil {
		return nil, err
	}

	start := time.Now()

	dialContext, cancel := context.WithTimeout(
		ctx,
		s.dialTimeout,
	)
	defer cancel()

	var conn net.Conn

	if node.ProtocolMode == models.RelayProtocolGUCLocal {
		dialer := &net.Dialer{
			Timeout: s.dialTimeout,
		}

		conn, err = dialer.DialContext(
			dialContext,
			"tcp",
			node.Endpoint(),
		)
	} else {
		conn, err = s.dialTLS(dialContext, node)
	}

	latency := time.Since(start).Milliseconds()

	checkedAt := time.Now().UTC()

	health := models.RelayHealthHealthy
	message := "guacd TCP/TLS probe successful"
	errorText := ""

	if err != nil {
		health = models.RelayHealthUnhealthy
		latency = -1
		message = "relay probe failed"
		errorText = sanitizeProbeError(err)
	} else {
		_ = conn.Close()
	}

	if updateErr := s.repository.UpdateProbe(
		ctx,
		node.ID,
		health,
		latency,
		errorText,
	); updateErr != nil {
		return nil, updateErr
	}

	return &RelayProbeResponse{
		RelayID:      node.ID,
		Healthy:      health == models.RelayHealthHealthy,
		LatencyMS:    latency,
		ProtocolMode: node.ProtocolMode,
		Address:      node.Endpoint(),
		CheckedAt:    checkedAt,
		Message:      message,
	}, nil
}

func (s *Service) dialTLS(
	ctx context.Context,
	node *models.RelayNode,
) (net.Conn, error) {
	host := strings.Trim(node.Address, "[]")

	resolveContext, cancel := context.WithTimeout(
		ctx,
		3*time.Second,
	)
	defer cancel()

	var resolvedIP net.IP

	if ip := net.ParseIP(host); ip != nil {
		resolvedIP = ip
	} else {
		records, err := net.DefaultResolver.LookupIPAddr(
			resolveContext,
			host,
		)

		if err != nil {
			return nil, errors.New("relay DNS resolution failed")
		}

		for _, record := range records {
			ip := record.IP

			if ip.IsLoopback() ||
				ip.IsUnspecified() ||
				ip.IsMulticast() ||
				ip.IsLinkLocalUnicast() ||
				ip.IsLinkLocalMulticast() {
				return nil, errors.New("unsafe relay DNS address")
			}

			if resolvedIP == nil {
				resolvedIP = ip
			}
		}
	}

	if resolvedIP == nil ||
		resolvedIP.IsLoopback() ||
		resolvedIP.IsUnspecified() ||
		resolvedIP.IsMulticast() ||
		resolvedIP.IsLinkLocalUnicast() ||
		resolvedIP.IsLinkLocalMulticast() {
		return nil, errors.New("unsafe relay address")
	}

	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: node.TLSServerName,
	}

	if node.TLSCAPEM != "" {
		pool := x509.NewCertPool()

		if !pool.AppendCertsFromPEM([]byte(node.TLSCAPEM)) {
			return nil, errors.New("invalid custom CA certificate")
		}

		tlsConfig.RootCAs = pool
	}

	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{
			Timeout: s.dialTimeout,
		},
		Config: tlsConfig,
	}

	return dialer.DialContext(
		ctx,
		"tcp",
		net.JoinHostPort(resolvedIP.String(), strconv.Itoa(node.Port)),
	)
}

func sanitizeProbeError(err error) string {
	if err == nil {
		return ""
	}

	message := err.Error()

	if len(message) > 400 {
		message = message[:400]
	}

	return message
}

func (s *Service) SelectBestNode(
	ctx context.Context,
) (*models.RelayNode, error) {
	nodes, err := s.repository.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}

	candidates := make([]models.RelayNode, 0, len(nodes))

	for _, node := range nodes {
		if !node.IsHealthy() {
			continue
		}

		if err := validateRelay(&node); err != nil {
			continue
		}

		candidates = append(candidates, node)
	}

	if len(candidates) == 0 {
		return nil, ErrRelayNotAvailable
	}

	sortRelayCandidates(candidates)

	selected := candidates[0]

	return &selected, nil
}

func sortRelayCandidates(nodes []models.RelayNode) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].LatencyMS != nodes[j].LatencyMS {
			return nodes[i].LatencyMS < nodes[j].LatencyMS
		}

		if nodes[i].Priority != nodes[j].Priority {
			return nodes[i].Priority < nodes[j].Priority
		}

		if nodes[i].Weight != nodes[j].Weight {
			return nodes[i].Weight > nodes[j].Weight
		}

		return nodes[i].ID < nodes[j].ID
	})
}

func (s *Service) SelectNode(
	ctx context.Context,
	mode string,
	requestedID int64,
	defaultID int64,
) (*models.RelayNode, error) {
	switch mode {
	case "", "auto":
		return s.SelectBestNode(ctx)

	case "default":
		if defaultID <= 0 {
			return nil, ErrRelayNotAvailable
		}

		return s.getHealthyNode(ctx, defaultID)

	case "manual":
		if requestedID <= 0 {
			return nil, ErrInvalidRelay
		}

		return s.getHealthyNode(ctx, requestedID)

	default:
		return nil, errors.New("unsupported relay selection mode")
	}
}

func (s *Service) getHealthyNode(
	ctx context.Context,
	id int64,
) (*models.RelayNode, error) {
	node, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !node.IsHealthy() {
		return nil, ErrRelayNotAvailable
	}

	if err := validateRelay(node); err != nil {
		return nil, err
	}

	return node, nil
}

func (s *Service) GetNode(
	ctx context.Context,
	id int64,
) (*models.RelayNode, error) {
	node, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return node, nil
}

func (s *Service) IncrementConnections(
	ctx context.Context,
	id int64,
) error {
	result := s.repository.DB().
		WithContext(ctx).
		Model(&models.RelayNode{}).
		Where(
			"id = ? AND status = ? AND health_status = ? AND active_connections < max_connections",
			id,
			models.RelayStatusEnabled,
			models.RelayHealthHealthy,
		).
		UpdateColumn(
			"active_connections",
			gorm.Expr("active_connections + 1"),
		)

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return ErrRelayNotAvailable
	}

	return nil
}

func (s *Service) DecrementConnections(
	ctx context.Context,
	id int64,
) error {
	result := s.repository.DB().
		WithContext(ctx).
		Model(&models.RelayNode{}).
		Where(
			"id = ? AND active_connections > 0",
			id,
		).
		UpdateColumn(
			"active_connections",
			gorm.Expr("active_connections - 1"),
		)

	return result.Error
}
