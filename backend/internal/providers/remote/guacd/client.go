package guacd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	remoteprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
)

var (
	ErrInvalidGuacdConfig = errors.New("invalid guacd configuration")
	ErrGuacdHandshake     = errors.New("guacd handshake failed")
	ErrGuacdClosed        = errors.New("guacd session closed")
	ErrUnsafeInput        = errors.New("invalid guacamole client instruction")
)

type Client struct {
	dialTimeout      time.Duration
	handshakeTimeout time.Duration
	maxInstruction   int
}

func NewClient() *Client {
	return &Client{
		dialTimeout:      5 * time.Second,
		handshakeTimeout: 15 * time.Second,
		maxInstruction:   MaxInstructionBytes,
	}
}

func (c *Client) Connect(
	ctx context.Context,
	config remoteprovider.RDPConfig,
) (remoteprovider.RDPStream, error) {
	address := strings.TrimSpace(os.Getenv("GUACD_LOCAL_ADDRESS"))

	if address == "" {
		address = "127.0.0.1:4822"
	}

	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrInvalidGuacdConfig
	}

	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, ErrInvalidGuacdConfig
	}

	node := &models.RelayNode{
		Name:         "local-guacd",
		Address:      host,
		Port:         port,
		ProtocolMode: models.RelayProtocolGUCLocal,
		Status:       models.RelayStatusEnabled,
	}

	return c.ConnectVia(ctx, config, node)
}

func (c *Client) ConnectVia(
	ctx context.Context,
	config remoteprovider.RDPConfig,
	node *models.RelayNode,
) (remoteprovider.RDPStream, error) {
	if node == nil || !node.IsEnabled() {
		return nil, ErrInvalidGuacdConfig
	}

	if err := validateRDPConfig(config); err != nil {
		return nil, err
	}

	if err := validateRelayEndpoint(node); err != nil {
		return nil, err
	}

	dialContext, cancel := context.WithTimeout(
		ctx,
		c.dialTimeout,
	)
	defer cancel()

	var (
		conn net.Conn
		err  error
	)

	switch node.ProtocolMode {
	case models.RelayProtocolGUCLocal:
		dialer := &net.Dialer{
			Timeout: c.dialTimeout,
		}

		conn, err = dialer.DialContext(
			dialContext,
			"tcp",
			node.Endpoint(),
		)

	case models.RelayProtocolGUCADTLS:
		conn, err = c.dialRemoteTLS(
			dialContext,
			node,
		)

	default:
		return nil, ErrInvalidGuacdConfig
	}

	if err != nil {
		return nil, fmt.Errorf("connect guacd: %w", err)
	}

	stream, err := c.handshake(ctx, conn, config)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	return stream, nil
}

func validateRDPConfig(
	config remoteprovider.RDPConfig,
) error {
	if config.AssetID <= 0 {
		return ErrInvalidGuacdConfig
	}

	if config.Host == "" ||
		strings.ContainsAny(config.Host, "\r\n\t /\\@") {
		return ErrInvalidGuacdConfig
	}

	if config.Port < 1 || config.Port > 65535 {
		return ErrInvalidGuacdConfig
	}

	if strings.TrimSpace(config.Username) == "" {
		return ErrInvalidGuacdConfig
	}

	if len(config.Password) == 0 ||
		len(config.Password) > 4096 {
		return ErrInvalidGuacdConfig
	}

	if config.Width < 320 ||
		config.Width > 8192 ||
		config.Height < 200 ||
		config.Height > 8192 {
		return ErrInvalidGuacdConfig
	}

	return nil
}

func validateRelayEndpoint(
	node *models.RelayNode,
) error {
	host := strings.Trim(node.Address, "[]")

	if strings.ContainsAny(host, "\r\n\t /\\@") {
		return ErrInvalidGuacdConfig
	}

	switch node.ProtocolMode {
	case models.RelayProtocolGUCLocal:
		if !isLoopback(host) {
			return ErrInvalidGuacdConfig
		}

	case models.RelayProtocolGUCADTLS:
		if node.TLSServerName == "" {
			return ErrInvalidGuacdConfig
		}

	default:
		return ErrInvalidGuacdConfig
	}

	return nil
}

func isLoopback(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))

	return ip != nil && ip.IsLoopback()
}

func (c *Client) dialRemoteTLS(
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
			return nil, errors.New("invalid relay CA certificate")
		}

		tlsConfig.RootCAs = pool
	}

	if node.RequireMTLS || node.TLSClientCertPEM != "" || os.Getenv("GUACD_CLIENT_CERT_FILE") != "" {
		certPEM := []byte(node.TLSClientCertPEM)
		keyPEM := []byte(node.TLSClientKeyPEM)
		if len(certPEM) == 0 || len(keyPEM) == 0 {
			var err error
			certPEM, err = os.ReadFile(strings.TrimSpace(os.Getenv("GUACD_CLIENT_CERT_FILE")))
			if err != nil {
				return nil, errors.New("relay mTLS client certificate is required")
			}
			keyPEM, err = os.ReadFile(strings.TrimSpace(os.Getenv("GUACD_CLIENT_KEY_FILE")))
			if err != nil {
				return nil, errors.New("relay mTLS client key is required")
			}
		}
		certificate, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, errors.New("invalid relay mTLS client certificate")
		}
		tlsConfig.Certificates = []tls.Certificate{certificate}
	}

	pinnedAddress := net.JoinHostPort(
		resolvedIP.String(),
		strconv.Itoa(node.Port),
	)

	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{
			Timeout: c.dialTimeout,
		},
		Config: tlsConfig,
	}

	return dialer.DialContext(
		ctx,
		"tcp",
		pinnedAddress,
	)
}

func (c *Client) handshake(
	ctx context.Context,
	conn net.Conn,
	config remoteprovider.RDPConfig,
) (*Stream, error) {
	deadline := time.Now().Add(c.handshakeTimeout)

	if ctxDeadline, ok := ctx.Deadline(); ok &&
		ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}

	reader := bufio.NewReaderSize(conn, 64*1024)

	if err := WriteInstruction(
		conn,
		"select",
		"rdp",
	); err != nil {
		return nil, err
	}

	selectInstruction, _, err := ReadInstruction(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: select response", ErrGuacdHandshake)
	}

	if selectInstruction.Elements[0] != "args" {
		return nil, ErrGuacdHandshake
	}

	if err := WriteInstruction(
		conn,
		"size",
		strconv.Itoa(config.Width),
		strconv.Itoa(config.Height),
		"96",
	); err != nil {
		return nil, err
	}

	if err := WriteInstruction(
		conn,
		"audio",
		"audio/L16",
	); err != nil {
		return nil, err
	}

	if err := WriteInstruction(
		conn,
		"video",
		"image/jpeg",
	); err != nil {
		return nil, err
	}

	if err := WriteInstruction(
		conn,
		"image",
		"image/jpeg",
		"image/png",
	); err != nil {
		return nil, err
	}

	if err := WriteInstruction(
		conn,
		"timezone",
		"Asia/Shanghai",
	); err != nil {
		return nil, err
	}

	connectElements := []string{
		"connect",
		"rdp",
		config.Host,
		strconv.Itoa(config.Port),
		config.Username,
		string(config.Password),
		"ignore-cert",
		"false",
		"width",
		strconv.Itoa(config.Width),
		"height",
		strconv.Itoa(config.Height),
		"dpi",
		"96",
		"enable-drive",
		"false",
		"enable-printing",
		"false",
	}

	if err := WriteInstruction(
		conn,
		connectElements...,
	); err != nil {
		return nil, err
	}

	ready := false

	for !ready {
		instruction, _, readErr := ReadInstruction(reader)

		if readErr != nil {
			return nil, fmt.Errorf(
				"%w: connect response",
				ErrGuacdHandshake,
			)
		}

		if len(instruction.Elements) == 0 {
			return nil, ErrGuacdHandshake
		}

		switch instruction.Elements[0] {
		case "ready":
			ready = true

		case "error":
			return nil, ErrGuacdHandshake

		case "args":
			continue

		case "sync":
			continue

		default:
			continue
		}
	}

	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}

	return &Stream{
		conn:   conn,
		reader: reader,
	}, nil
}

type Stream struct {
	conn   net.Conn
	reader *bufio.Reader

	writeMu sync.Mutex
	closeMu sync.Once
	closed  bool
}

func (s *Stream) ReadFrame(
	ctx context.Context,
) (*remoteprovider.RDPFrame, error) {
	if s == nil || s.conn == nil {
		return nil, ErrGuacdClosed
	}

	if err := setReadDeadline(s.conn, ctx); err != nil {
		return nil, err
	}

	_, raw, err := ReadInstruction(s.reader)

	if err != nil {
		return nil, err
	}

	return &remoteprovider.RDPFrame{
		Format: "guac",
		Data:   raw,
	}, nil
}

func setReadDeadline(
	conn net.Conn,
	ctx context.Context,
) error {
	if deadline, ok := ctx.Deadline(); ok {
		return conn.SetReadDeadline(deadline)
	}

	return conn.SetReadDeadline(time.Time{})
}

func (s *Stream) WriteInput(
	ctx context.Context,
	data []byte,
) error {
	if s == nil || s.conn == nil {
		return ErrGuacdClosed
	}

	if len(data) == 0 ||
		len(data) > MaxInstructionBytes {
		return ErrUnsafeInput
	}

	if err := validateClientInstructions(data); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok {
		if err := s.conn.SetWriteDeadline(deadline); err != nil {
			return err
		}
	} else {
		_ = s.conn.SetWriteDeadline(time.Time{})
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if s.closed {
		return ErrGuacdClosed
	}

	written, err := s.conn.Write(data)

	if err != nil {
		return err
	}

	if written != len(data) {
		return io.ErrShortWrite
	}

	return nil
}

func validateClientInstructions(data []byte) error {
	reader := bufio.NewReader(bytes.NewReader(data))

	allowed := map[string]bool{
		"key":       true,
		"mouse":     true,
		"clipboard": true,
		"touch":     true,
		"size":      true,
		"sync":      true,
		"ack":       true,
		"blob":      true,
		"end":       true,
		"nop":       true,
	}

	count := 0

	for {
		if reader.Buffered() == 0 {
			if _, err := reader.Peek(1); err != nil {
				if err == io.EOF {
					break
				}
				return err
			}
		}

		instruction, _, err := ReadInstruction(reader)
		if err != nil {
			return ErrUnsafeInput
		}

		if len(instruction.Elements) == 0 ||
			!allowed[instruction.Elements[0]] {
			return ErrUnsafeInput
		}

		count++

		if count > 1000 {
			return ErrUnsafeInput
		}
	}

	return nil
}

func (s *Stream) Resize(
	ctx context.Context,
	width int,
	height int,
) error {
	if width < 320 || width > 8192 ||
		height < 200 || height > 8192 {
		return ErrInvalidGuacdConfig
	}

	data, err := EncodeInstruction(
		"size",
		strconv.Itoa(width),
		strconv.Itoa(height),
		"96",
	)

	if err != nil {
		return err
	}

	return s.WriteInput(ctx, data)
}

func (s *Stream) Close() error {
	if s == nil {
		return nil
	}

	var closeErr error

	s.closeMu.Do(func() {
		s.writeMu.Lock()
		s.closed = true
		s.writeMu.Unlock()

		if s.conn != nil {
			closeErr = s.conn.Close()
		}
	})

	return closeErr
}

var _ remoteprovider.RDPProvider = (*Client)(nil)
var _ remoteprovider.RDPStream = (*Stream)(nil)
