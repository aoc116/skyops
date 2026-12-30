package remote

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

var (
	ErrNotSupported  = errors.New("operation not supported")
	ErrGatewayClosed = errors.New("remote gateway is closed")
	ErrInvalidConfig = errors.New("invalid remote connection configuration")
)

type ConnectionConfig struct {
	AssetID int64

	Host     string
	Port     int
	Username string

	AuthType string

	Password   []byte
	PrivateKey []byte
	Passphrase []byte

	ConnectTimeout time.Duration
}

type CommandResult struct {
	ExitCode int           `json:"exit_code"`
	Stdout   string        `json:"stdout"`
	Stderr   string        `json:"stderr"`
	Duration time.Duration `json:"duration"`
}

type TerminalSize struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

type TerminalSession interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(size TerminalSize) error
	Close() error
}

type SFTPEntry struct {
	Name    string
	Path    string
	Size    int64
	IsDir   bool
	Mode    string
	ModTime time.Time
}

type SFTPClient interface {
	List(ctx context.Context, path string) ([]SFTPEntry, error)
	Stat(ctx context.Context, path string) (*SFTPEntry, error)
	Mkdir(ctx context.Context, path string) error
	Rename(ctx context.Context, oldPath, newPath string) error
	Remove(ctx context.Context, path string) error
	Open(ctx context.Context, path string) (io.ReadCloser, error)
	Create(ctx context.Context, path string) (io.WriteCloser, error)
	Close() error
}

type RemoteGateway interface {
	Connect(
		ctx context.Context,
		config ConnectionConfig,
	) error

	Exec(
		ctx context.Context,
		command string,
	) (*CommandResult, error)

	OpenTerminal(
		ctx context.Context,
		size TerminalSize,
	) (TerminalSession, error)

	OpenSFTP(
		ctx context.Context,
	) (SFTPClient, error)

	Close() error
}

type Factory func() RemoteGateway

type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]Factory),
	}
}

func (r *Registry) Register(
	name string,
	factory Factory,
) error {
	if name == "" || factory == nil {
		return errors.New("invalid remote gateway registration")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.factories[name]; exists {
		return errors.New("remote gateway already registered")
	}

	r.factories[name] = factory

	return nil
}

func (r *Registry) Get(name string) (RemoteGateway, error) {
	r.mu.RLock()
	factory, exists := r.factories[name]
	r.mu.RUnlock()

	if !exists {
		return nil, errors.New("remote gateway not registered")
	}

	return factory(), nil
}

func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, exists := r.factories[name]

	return exists
}
