package panel

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

var (
	ErrNotSupported    = errors.New("panel operation is not supported")
	ErrInvalidConfig   = errors.New("invalid panel configuration")
	ErrUnauthorized    = errors.New("panel authentication failed")
	ErrAPIError        = errors.New("panel API request failed")
	ErrInvalidResponse = errors.New("invalid panel API response")
)

type Config struct {
	AssetID    int64
	BaseURL    string
	APIKey     string
	Timeout    time.Duration
	HTTPClient *http.Client
}

type Info struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type Health struct {
	Online    bool          `json:"online"`
	Latency   time.Duration `json:"latency"`
	Message   string        `json:"message"`
	CheckedAt time.Time     `json:"checked_at"`
}

type Site struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Domains    []string  `json:"domains"`
	RootPath   string    `json:"root_path"`
	Status     string    `json:"status"`
	PHPVersion string    `json:"php_version"`
	CreatedAt  time.Time `json:"created_at"`
}

type CreateSiteRequest struct {
	Name       string   `json:"name"`
	Domains    []string `json:"domains"`
	RootPath   string   `json:"root_path"`
	PHPVersion string   `json:"php_version"`
	Port       int      `json:"port"`
	Type       string   `json:"type"`
	Remark     string   `json:"remark"`
}

type Certificate struct {
	ID        string     `json:"id"`
	Domains   []string   `json:"domains"`
	Issuer    string     `json:"issuer"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type Service struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Version string `json:"version"`
}

type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	Status  string `json:"status"`
	Running bool   `json:"running"`
}

type ContainerAction string

const (
	ContainerStart   ContainerAction = "start"
	ContainerStop    ContainerAction = "stop"
	ContainerRestart ContainerAction = "restart"
)

func (a ContainerAction) Valid() bool {
	return a == ContainerStart ||
		a == ContainerStop ||
		a == ContainerRestart
}

type Capabilities struct {
	SystemInfo       bool `json:"system_info"`
	HealthCheck      bool `json:"health_check"`
	ListSites        bool `json:"list_sites"`
	CreateSite       bool `json:"create_site"`
	DeleteSite       bool `json:"delete_site"`
	ListCertificates bool `json:"list_certificates"`
	ListServices     bool `json:"list_services"`
	RestartService   bool `json:"restart_service"`
	ListContainers   bool `json:"list_containers"`
	ContainerAction  bool `json:"container_action"`
}

type PanelProvider interface {
	Info(context.Context) (*Info, error)
	Health(context.Context) (*Health, error)
	ListSites(context.Context) ([]Site, error)
	CreateSite(context.Context, CreateSiteRequest) error
	DeleteSite(context.Context, string) error
	ListCerts(context.Context) ([]Certificate, error)
	ListServices(context.Context) ([]Service, error)
	RestartService(context.Context, string) error
	ListContainers(context.Context) ([]Container, error)
	ContainerAction(context.Context, string, ContainerAction) error
	Capabilities() Capabilities
	Close() error
}

type Factory func(Config) (PanelProvider, error)

type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]Factory),
	}
}

func (r *Registry) Register(name string, factory Factory) error {
	if name == "" || factory == nil {
		return ErrInvalidConfig
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.factories[name]; exists {
		return errors.New("panel provider already registered")
	}

	r.factories[name] = factory
	return nil
}

func (r *Registry) Get(name string, config Config) (PanelProvider, error) {
	r.mu.RLock()
	factory, exists := r.factories[name]
	r.mu.RUnlock()

	if !exists {
		return nil, ErrNotSupported
	}

	return factory(config)
}

func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, exists := r.factories[name]
	return exists
}
