package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/pkg/sftp"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

const (
	defaultConnectTimeout = 10 * time.Second
	maxCommandOutput      = 4 * 1024 * 1024
)

type Client struct {
	mu sync.RWMutex

	client *ssh.Client

	closed bool
}

func NewClient() *Client {
	return &Client{}
}

func (c *Client) Connect(
	ctx context.Context,
	config remote.ConnectionConfig,
) error {
	if config.AssetID <= 0 ||
		config.Host == "" ||
		config.Port <= 0 ||
		config.Port > 65535 ||
		config.Username == "" {
		return remote.ErrInvalidConfig
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return remote.ErrGatewayClosed
	}

	if c.client != nil {
		return errors.New("SSH client already connected")
	}

	authMethods, err := buildAuthMethods(config)
	if err != nil {
		return err
	}

	safeHost, err := security.ResolveSafeRemoteHost(ctx, config.Host)
	if err != nil {
		return fmt.Errorf("SSH target rejected: %w", err)
	}
	config.Host = safeHost

	knownHostsPath := strings.TrimSpace(os.Getenv("SSH_KNOWN_HOSTS"))

	if knownHostsPath == "" {
		return errors.New("SSH_KNOWN_HOSTS is required")
	}

	if _, err := os.Stat(knownHostsPath); err != nil {
		file, createErr := os.OpenFile(knownHostsPath, os.O_CREATE|os.O_RDWR, 0o600)
		if createErr != nil {
			return fmt.Errorf("SSH known_hosts file unavailable: %w", err)
		}
		_ = file.Close()
	}

	baseCallback, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return fmt.Errorf("load SSH known_hosts: %w", err)
	}
	hostKeyCallback := tofuHostKeyCallback(knownHostsPath, baseCallback)

	timeout := config.ConnectTimeout
	if timeout <= 0 || timeout > 60*time.Second {
		timeout = defaultConnectTimeout
	}

	address := net.JoinHostPort(
		config.Host,
		fmt.Sprintf("%d", config.Port),
	)

	dialer := net.Dialer{
		Timeout: timeout,
	}

	dialContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := dialer.DialContext(
		dialContext,
		"tcp",
		address,
	)
	if err != nil {
		return fmt.Errorf("SSH TCP connection failed: %w", err)
	}

	sshConfig := &ssh.ClientConfig{
		User:            config.Username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         timeout,
	}

	type result struct {
		conn *ssh.Client
		err  error
	}

	resultChannel := make(chan result, 1)

	go func() {
		connection, channels, requests, err := ssh.NewClientConn(
			conn,
			address,
			sshConfig,
		)

		if err != nil {
			resultChannel <- result{err: err}
			return
		}

		resultChannel <- result{
			conn: ssh.NewClient(connection, channels, requests),
		}
	}()

	select {
	case <-ctx.Done():
		_ = conn.Close()
		return ctx.Err()

	case <-dialContext.Done():
		_ = conn.Close()
		return dialContext.Err()

	case result := <-resultChannel:
		if result.err != nil {
			_ = conn.Close()
			return fmt.Errorf("SSH authentication failed: %w", result.err)
		}

		c.client = result.conn
		return nil
	}
}

func buildAuthMethods(
	config remote.ConnectionConfig,
) ([]ssh.AuthMethod, error) {
	switch config.AuthType {
	case "password":
		if len(config.Password) == 0 {
			return nil, errors.New("SSH password is empty")
		}

		return []ssh.AuthMethod{
			ssh.Password(string(config.Password)),
		}, nil

	case "private_key":
		if len(config.PrivateKey) == 0 {
			return nil, errors.New("SSH private key is empty")
		}

		var (
			signer ssh.Signer
			err    error
		)

		if len(config.Passphrase) > 0 {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(
				config.PrivateKey,
				config.Passphrase,
			)
		} else {
			signer, err = ssh.ParsePrivateKey(config.PrivateKey)
		}

		if err != nil {
			return nil, fmt.Errorf("parse SSH private key: %w", err)
		}

		return []ssh.AuthMethod{
			ssh.PublicKeys(signer),
		}, nil

	default:
		return nil, errors.New("unsupported SSH authentication type")
	}
}

func (c *Client) getClient() (*ssh.Client, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.closed || c.client == nil {
		return nil, remote.ErrGatewayClosed
	}

	return c.client, nil
}

func (c *Client) Exec(
	ctx context.Context,
	command string,
) (*remote.CommandResult, error) {
	return c.ExecInput(ctx, command, nil)
}

func (c *Client) ExecInput(
	ctx context.Context,
	command string,
	stdin []byte,
) (*remote.CommandResult, error) {
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("command cannot be empty")
	}

	if len(command) > 512*1024 {
		return nil, errors.New("command exceeds maximum length")
	}

	client, err := c.getClient()
	if err != nil {
		return nil, err
	}

	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("create SSH session: %w", err)
	}

	defer session.Close()

	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}

	stderr, err := session.StderrPipe()
	if err != nil {
		return nil, err
	}

	if len(stdin) > 0 {
		session.Stdin = bytes.NewReader(stdin)
	}

	if err := session.Start(command); err != nil {
		return nil, fmt.Errorf("start remote command: %w", err)
	}

	start := time.Now()

	stdoutBuffer := &limitedBuffer{
		limit: maxCommandOutput,
	}

	stderrBuffer := &limitedBuffer{
		limit: maxCommandOutput,
	}

	copyErrors := make(chan error, 2)

	go func() {
		_, err := io.Copy(stdoutBuffer, stdout)
		copyErrors <- err
	}()

	go func() {
		_, err := io.Copy(stderrBuffer, stderr)
		copyErrors <- err
	}()

	waitResult := make(chan error, 1)

	go func() {
		waitResult <- session.Wait()
	}()

	var waitErr error

	select {
	case <-ctx.Done():
		_ = session.Close()
		return nil, ctx.Err()

	case waitErr = <-waitResult:
	}

	for i := 0; i < 2; i++ {
		if err := <-copyErrors; err != nil {
			return nil, fmt.Errorf("read remote command output: %w", err)
		}
	}

	result := &remote.CommandResult{
		ExitCode: 0,
		Stdout:   stdoutBuffer.String(),
		Stderr:   stderrBuffer.String(),
		Duration: time.Since(start),
	}

	if waitErr != nil {
		var exitError *ssh.ExitError

		if errors.As(waitErr, &exitError) {
			result.ExitCode = exitError.ExitStatus()
			return result, nil
		}

		return result, fmt.Errorf("remote command failed: %w", waitErr)
	}

	return result, nil
}

func (c *Client) OpenTerminal(
	ctx context.Context,
	size remote.TerminalSize,
) (remote.TerminalSession, error) {
	if size.Rows < 1 || size.Rows > 500 ||
		size.Cols < 1 || size.Cols > 1000 {
		return nil, errors.New("invalid terminal dimensions")
	}

	client, err := c.getClient()
	if err != nil {
		return nil, err
	}

	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("create terminal session: %w", err)
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		return nil, err
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		return nil, err
	}

	if err := session.RequestPty(
		"xterm-256color",
		size.Rows,
		size.Cols,
		ssh.TerminalModes{
			ssh.ECHO:          1,
			ssh.TTY_OP_ISPEED: 14400,
			ssh.TTY_OP_OSPEED: 14400,
		},
	); err != nil {
		session.Close()
		return nil, fmt.Errorf("request SSH PTY: %w", err)
	}

	if err := session.Shell(); err != nil {
		session.Close()
		return nil, fmt.Errorf("start SSH shell: %w", err)
	}

	terminal := &sshTerminalSession{
		session: session,
		stdin:   stdin,
		stdout:  stdout,
	}

	go func() {
		<-ctx.Done()
		_ = terminal.Close()
	}()

	return terminal, nil
}

func (c *Client) OpenSFTP(
	ctx context.Context,
) (remote.SFTPClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	client, err := c.getClient()
	if err != nil {
		return nil, err
	}

	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return nil, fmt.Errorf("initialize SFTP client: %w", err)
	}

	return newSFTPClient(sftpClient), nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil
	}

	c.closed = true

	if c.client == nil {
		return nil
	}

	err := c.client.Close()
	c.client = nil

	return err
}

type sshTerminalSession struct {
	session *ssh.Session

	stdin  io.WriteCloser
	stdout io.Reader

	closeOnce sync.Once
	closeErr  error

	resizeMu sync.Mutex
}

func (s *sshTerminalSession) Read(
	p []byte,
) (int, error) {
	return s.stdout.Read(p)
}

func (s *sshTerminalSession) Write(
	p []byte,
) (int, error) {
	return s.stdin.Write(p)
}

func (s *sshTerminalSession) Resize(
	size remote.TerminalSize,
) error {
	if size.Rows < 1 || size.Rows > 500 ||
		size.Cols < 1 || size.Cols > 1000 {
		return errors.New("invalid terminal dimensions")
	}

	s.resizeMu.Lock()
	defer s.resizeMu.Unlock()

	return s.session.WindowChange(
		size.Rows,
		size.Cols,
	)
}

func (s *sshTerminalSession) Close() error {
	s.closeOnce.Do(func() {
		_ = s.stdin.Close()
		s.closeErr = s.session.Close()
	})

	return s.closeErr
}

type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	remaining := b.limit - b.buf.Len()

	if remaining <= 0 {
		return len(p), nil
	}

	if len(p) > remaining {
		p = p[:remaining]
	}

	return b.buf.Write(p)
}

func tofuHostKeyCallback(path string, base ssh.HostKeyCallback) ssh.HostKeyCallback {
	policy := strings.ToLower(strings.TrimSpace(os.Getenv("SSH_HOST_KEY_POLICY")))
	if policy == "" {
		policy = "tofu"
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := base(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) || len(keyErr.Want) > 0 {
			return err
		}
		if policy != "tofu" && policy != "accept-new" {
			return err
		}
		line := knownhosts.Line([]string{hostname}, key)
		file, openErr := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
		if openErr != nil {
			return openErr
		}
		defer file.Close()
		if _, writeErr := file.WriteString(line + "\n"); writeErr != nil {
			return writeErr
		}
		return nil
	}
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}
