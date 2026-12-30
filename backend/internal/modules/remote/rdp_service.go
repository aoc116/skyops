package remote

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
	credentialmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/credentials"
	remoteprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

var (
	ErrRDPAssetDenied = errors.New("RDP asset access denied")
	ErrRDPTicket      = errors.New("invalid RDP ticket")
	ErrRDPExpired     = errors.New("RDP ticket expired")
	ErrRDPConsumed    = errors.New("RDP ticket already consumed")
	ErrRDPProvider    = errors.New("RDP provider unavailable")
	ErrRDPCredential  = errors.New("RDP credential unavailable")
	ErrRDPRelay       = errors.New("RDP relay unavailable")
)

type rdpTicketEntry struct {
	Ticket RDPConnectionTicket
}

type RDPTicketManager struct {
	mu sync.Mutex

	tickets map[string]rdpTicketEntry

	ttl      time.Duration
	maxItems int

	now func() time.Time
}

func NewRDPTicketManager(
	ttl time.Duration,
	maxItems int,
) *RDPTicketManager {
	if ttl <= 0 || ttl > 2*time.Minute {
		ttl = 30 * time.Second
	}

	if maxItems <= 0 {
		maxItems = 10000
	}

	return &RDPTicketManager{
		tickets:  make(map[string]rdpTicketEntry),
		ttl:      ttl,
		maxItems: maxItems,
		now:      time.Now,
	}
}

func hashRDPTicket(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (m *RDPTicketManager) Issue(
	userID int64,
	assetID int64,
	relayID int64,
	width int,
	height int,
) (string, RDPConnectionTicket, error) {
	if userID <= 0 || assetID <= 0 || relayID <= 0 {
		return "", RDPConnectionTicket{}, ErrRDPTicket
	}

	if width < 320 || width > 8192 ||
		height < 200 || height > 8192 {
		return "", RDPConnectionTicket{}, ErrRDPTicket
	}

	random := make([]byte, 32)

	if _, err := rand.Read(random); err != nil {
		return "", RDPConnectionTicket{}, err
	}

	raw := base64.RawURLEncoding.EncodeToString(random)

	now := m.now()

	ticket := RDPConnectionTicket{
		UserID:    userID,
		AssetID:   assetID,
		RelayID:   relayID,
		Width:     width,
		Height:    height,
		ExpiresAt: now.Add(m.ttl),
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked(now)

	if len(m.tickets) >= m.maxItems {
		return "", RDPConnectionTicket{}, errors.New("RDP ticket capacity reached")
	}

	m.tickets[hashRDPTicket(raw)] = rdpTicketEntry{
		Ticket: ticket,
	}

	return raw, ticket, nil
}

func (m *RDPTicketManager) Consume(
	raw string,
) (RDPConnectionTicket, error) {
	if raw == "" || len(raw) > 128 {
		return RDPConnectionTicket{}, ErrRDPTicket
	}

	hash := hashRDPTicket(raw)

	m.mu.Lock()
	defer m.mu.Unlock()

	entry, exists := m.tickets[hash]

	if !exists {
		return RDPConnectionTicket{}, ErrRDPTicket
	}

	delete(m.tickets, hash)

	if !entry.Ticket.ExpiresAt.After(m.now()) {
		return RDPConnectionTicket{}, ErrRDPExpired
	}

	return entry.Ticket, nil
}

func (m *RDPTicketManager) Cleanup() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked(m.now())
}

func (m *RDPTicketManager) cleanupLocked(now time.Time) {
	for hash, entry := range m.tickets {
		if !entry.Ticket.ExpiresAt.After(now) {
			delete(m.tickets, hash)
		}
	}
}

func (m *RDPTicketManager) RunCleanup(
	stop <-chan struct{},
	interval time.Duration,
) {
	if interval <= 0 {
		interval = 10 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.Cleanup()
		}
	}
}

type RelayNodeGetter interface {
	GetNode(
		ctx context.Context,
		id int64,
	) (*models.RelayNode, error)

	SelectNode(
		ctx context.Context,
		mode string,
		requestedID int64,
		defaultID int64,
	) (*models.RelayNode, error)

	IncrementConnections(
		ctx context.Context,
		id int64,
	) error

	DecrementConnections(
		ctx context.Context,
		id int64,
	) error
}

type RDPConnector interface {
	ConnectVia(
		ctx context.Context,
		config remoteprovider.RDPConfig,
		node *models.RelayNode,
	) (remoteprovider.RDPStream, error)
}

type RDPService struct {
	assets      *assetmodule.Service
	credentials *credentialmodule.Service
	relays      RelayNodeGetter
	provider    remoteprovider.RDPProvider
	tickets     *RDPTicketManager
	audit       security.AuditWriter
}

func NewRDPService(
	assets *assetmodule.Service,
	credentials *credentialmodule.Service,
	relays RelayNodeGetter,
	provider remoteprovider.RDPProvider,
	tickets *RDPTicketManager,
	audit security.AuditWriter,
) *RDPService {
	return &RDPService{
		assets:      assets,
		credentials: credentials,
		relays:      relays,
		provider:    provider,
		tickets:     tickets,
		audit:       audit,
	}
}

func (s *RDPService) IssueTicket(
	ctx context.Context,
	userID int64,
	assetID int64,
	request CreateRDPTicketRequest,
) (*RDPTicketResponse, error) {
	if s.assets == nil ||
		s.relays == nil ||
		s.tickets == nil ||
		userID <= 0 ||
		assetID <= 0 {
		return nil, ErrRDPTicket
	}

	allowed, err := s.assets.CanAccess(
		ctx,
		userID,
		assetID,
	)

	if err != nil {
		return nil, err
	}

	if !allowed {
		return nil, ErrRDPAssetDenied
	}

	asset, err := s.assets.Get(ctx, assetID)
	if err != nil {
		return nil, err
	}

	if asset.Status != models.AssetStatusEnabled {
		return nil, errors.New("RDP asset is disabled")
	}

	if asset.Port == nil ||
		*asset.Port < 1 ||
		*asset.Port > 65535 {
		return nil, errors.New("RDP asset port is invalid")
	}

	width := request.Width
	height := request.Height

	if width == 0 {
		width = 1280
	}

	if height == 0 {
		height = 800
	}

	mode := strings.TrimSpace(request.Mode)

	if mode == "" {
		if request.RelayNodeID > 0 {
			mode = "manual"
		} else {
			mode = "auto"
		}
	}

	defaultRelayID := metadataInt64(
		asset.Metadata,
		"default_relay_node_id",
	)

	relayNode, err := s.relays.SelectNode(
		ctx,
		mode,
		request.RelayNodeID,
		defaultRelayID,
	)

	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRDPRelay, err)
	}

	raw, ticket, err := s.tickets.Issue(
		userID,
		assetID,
		relayNode.ID,
		width,
		height,
	)

	if err != nil {
		return nil, err
	}

	s.writeAudit(
		ctx,
		userID,
		"remote.rdp.ticket",
		assetID,
		relayNode.ID,
		"success",
	)

	return &RDPTicketResponse{
		Ticket:      raw,
		AssetID:     assetID,
		RelayNodeID: relayNode.ID,
		RelayName:   relayNode.Name,
		Region:      relayNode.Region,
		LineTag:     relayNode.LineTag,
		LatencyMS:   relayNode.LatencyMS,
		ExpiresAt:   ticket.ExpiresAt,
	}, nil
}

func metadataInt64(
	metadata map[string]any,
	key string,
) int64 {
	if metadata == nil {
		return 0
	}

	switch value := metadata[key].(type) {
	case float64:
		return int64(value)
	case int64:
		return value
	case int:
		return int64(value)
	case string:
		var id int64
		_, _ = fmt.Sscan(value, &id)
		return id
	default:
		return 0
	}
}

func (s *RDPService) OpenSession(
	ctx context.Context,
	ticket RDPConnectionTicket,
) (remoteprovider.RDPStream, *RDPConnectionResult, error) {
	allowed, err := s.assets.CanAccess(
		ctx,
		ticket.UserID,
		ticket.AssetID,
	)

	if err != nil {
		return nil, nil, err
	}

	if !allowed {
		return nil, nil, ErrRDPAssetDenied
	}

	asset, err := s.assets.Get(ctx, ticket.AssetID)
	if err != nil {
		return nil, nil, err
	}

	if asset.Status != models.AssetStatusEnabled ||
		asset.Host == "" ||
		asset.Port == nil {
		return nil, nil, ErrRDPTicket
	}

	if asset.CredentialID == nil ||
		*asset.CredentialID <= 0 {
		return nil, nil, ErrRDPCredential
	}

	if s.credentials == nil {
		return nil, nil, ErrRDPCredential
	}

	credentialType, err := s.credentials.GetCredentialType(
		ctx,
		*asset.CredentialID,
		ticket.AssetID,
	)

	if err != nil {
		return nil, nil, ErrRDPCredential
	}

	if credentialType != "rdp_password" &&
		credentialType != "password" {
		return nil, nil, errors.New("credential type is not valid for RDP")
	}

	secret, err := s.credentials.DecryptForAsset(
		ctx,
		*asset.CredentialID,
		ticket.AssetID,
	)

	if err != nil {
		return nil, nil, ErrRDPCredential
	}

	defer zeroRDPSecret(secret)

	username := strings.TrimSpace(
		metadataString(asset.Metadata, "rdp_username"),
	)

	if username == "" {
		return nil, nil, errors.New("RDP username is not configured")
	}

	relayNode, err := s.relays.GetNode(
		ctx,
		ticket.RelayID,
	)

	if err != nil {
		return nil, nil, ErrRDPRelay
	}

	if !relayNode.IsHealthy() {
		return nil, nil, ErrRDPRelay
	}

	if err := validateRelayForRDP(relayNode); err != nil {
		return nil, nil, err
	}

	if err := validateRDPHost(asset.Host); err != nil {
		return nil, nil, err
	}

	if err := s.relays.IncrementConnections(ctx, relayNode.ID); err != nil {
		return nil, nil, err
	}

	releaseConnection := true

	defer func() {
		if releaseConnection {
			_ = s.relays.DecrementConnections(
				context.Background(),
				relayNode.ID,
			)
		}
	}()

	targetIP, err := resolveRDPHost(ctx, asset.Host)
	if err != nil {
		return nil, nil, err
	}

	config := remoteprovider.RDPConfig{
		AssetID:  ticket.AssetID,
		Host:     targetIP,
		Port:     *asset.Port,
		Username: username,
		Password: secret,
		Width:    ticket.Width,
		Height:   ticket.Height,
	}

	connector, ok := s.provider.(RDPConnector)

	if !ok {
		return nil, nil, ErrRDPProvider
	}

	stream, err := connector.ConnectVia(
		ctx,
		config,
		relayNode,
	)

	if err != nil {
		s.writeAudit(
			ctx,
			ticket.UserID,
			"remote.rdp.connect",
			ticket.AssetID,
			relayNode.ID,
			"failed",
		)

		return nil, nil, err
	}

	releaseConnection = false

	s.writeAudit(
		ctx,
		ticket.UserID,
		"remote.rdp.connect",
		ticket.AssetID,
		relayNode.ID,
		"success",
	)

	result := &RDPConnectionResult{
		AssetID:     ticket.AssetID,
		RelayNodeID: relayNode.ID,
		StartedAt:   time.Now().UTC(),
	}

	return &countedRDPStream{
		RDPStream: stream,
		onClose: func() {
			_ = s.relays.DecrementConnections(
				context.Background(),
				relayNode.ID,
			)
		},
	}, result, nil
}

func validateRDPHost(host string) error {
	host = strings.TrimSpace(host)

	if host == "" ||
		strings.ContainsAny(host, "\r\n\t /\\@") {
		return errors.New("invalid RDP host")
	}

	return nil
}

func resolveRDPHost(
	ctx context.Context,
	host string,
) (string, error) {
	host = strings.TrimSpace(host)

	if host == "" ||
		strings.ContainsAny(host, "\r\n\t /\\@") {
		return "", errors.New("invalid RDP host")
	}

	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if ip.IsLoopback() ||
			ip.IsUnspecified() ||
			ip.IsMulticast() ||
			ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() {
			return "", errors.New("unsafe RDP target address")
		}

		return ip.String(), nil
	}

	lookupContext, cancel := context.WithTimeout(
		ctx,
		5*time.Second,
	)
	defer cancel()

	records, err := net.DefaultResolver.LookupIPAddr(
		lookupContext,
		host,
	)

	if err != nil {
		return "", errors.New("RDP target DNS resolution failed")
	}

	if len(records) == 0 {
		return "", errors.New("RDP target has no resolved addresses")
	}

	var selected net.IP

	for _, record := range records {
		ip := record.IP

		if ip.IsLoopback() ||
			ip.IsUnspecified() ||
			ip.IsMulticast() ||
			ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() {
			return "", errors.New("unsafe RDP target DNS address")
		}

		if selected == nil {
			selected = ip
		}
	}

	if selected == nil {
		return "", errors.New("RDP target resolution failed")
	}

	return selected.String(), nil
}

func validateRelayForRDP(node *models.RelayNode) error {
	if node == nil || !node.IsEnabled() {
		return ErrRDPRelay
	}

	if node.ProtocolMode == models.RelayProtocolGUCLocal &&
		!node.IsLocalLoopback() {
		return errors.New("local guacd must use loopback")
	}

	if node.ProtocolMode == models.RelayProtocolGUCADTLS &&
		node.TLSServerName == "" {
		return errors.New("remote guacd TLS server name is required")
	}

	if node.ProtocolMode != models.RelayProtocolGUCLocal &&
		node.ProtocolMode != models.RelayProtocolGUCADTLS {
		return ErrRDPRelay
	}

	return nil
}

func zeroRDPSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}

func (s *RDPService) ConsumeTicket(
	raw string,
) (RDPConnectionTicket, error) {
	if s.tickets == nil {
		return RDPConnectionTicket{}, ErrRDPTicket
	}

	return s.tickets.Consume(raw)
}

func (s *RDPService) writeAudit(
	ctx context.Context,
	userID int64,
	action string,
	assetID int64,
	relayID int64,
	result string,
) {
	if s.audit == nil {
		return
	}

	id := userID

	_ = relayID

	_ = s.audit.CreateAuditLog(
		ctx,
		security.AuditRecord{
			UserID:        &id,
			Action:        action,
			ResourceType:  "remote",
			ResourceID:    strconv.FormatInt(assetID, 10),
			RequestMethod: "WEBSOCKET",
			RequestPath:   "/ws/rdp",
			Result:        result,
			DurationMS:    0,
		},
	)
}

type countedRDPStream struct {
	remoteprovider.RDPStream
	once    sync.Once
	onClose func()
}

func (s *countedRDPStream) Close() error {
	var err error

	s.once.Do(func() {
		err = s.RDPStream.Close()

		if s.onClose != nil {
			s.onClose()
		}
	})

	return err
}
