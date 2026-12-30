package cdn

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

var (
	ErrNotSupported    = errors.New("CDN operation is not supported")
	ErrInvalidConfig   = errors.New("invalid CDN provider configuration")
	ErrUnauthorized    = errors.New("CDN authentication failed")
	ErrAPIError        = errors.New("CDN API request failed")
	ErrInvalidResponse = errors.New("invalid CDN API response")
	ErrTargetRejected  = errors.New("CDN target rejected")
	ErrNotFound        = errors.New("CDN resource not found")
)

type AuthMode string

const (
	AuthBearer AuthMode = "bearer"
	AuthHeader AuthMode = "header"
	AuthQuery  AuthMode = "query"
	AuthNone   AuthMode = "none"
)

type Endpoint struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

type Config struct {
	AssetID int64

	BaseURL string

	APIKey []byte

	AuthMode   AuthMode
	AuthHeader string
	AuthPrefix string
	AuthQuery  string

	Endpoints map[string]Endpoint

	Timeout time.Duration

	HTTPClient *http.Client
}

type Health struct {
	Online    bool      `json:"online"`
	Status    string    `json:"status"`
	Version   string    `json:"version,omitempty"`
	Message   string    `json:"message"`
	LatencyMS int64     `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

type Node struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Address     string     `json:"address"`
	IP          string     `json:"ip"`
	Region      string     `json:"region"`
	Group       string     `json:"group"`
	Status      string     `json:"status"`
	Online      bool       `json:"online"`
	Version     string     `json:"version"`
	CPUUsage    float64    `json:"cpu_usage"`
	MemoryUsage float64    `json:"memory_usage"`
	Bandwidth   float64    `json:"bandwidth"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
}

type Origin struct {
	Address  string `json:"address"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	Weight   int    `json:"weight"`
	Enabled  bool   `json:"enabled"`
}

type Domain struct {
	ID          string    `json:"id"`
	Domain      string    `json:"domain"`
	Status      string    `json:"status"`
	HTTPS       bool      `json:"https"`
	CacheStatus string    `json:"cache_status"`
	Origin      Origin    `json:"origin"`
	Origins     []Origin  `json:"origins,omitempty"`
	NodeGroup   string    `json:"node_group"`
	Remark      string    `json:"remark"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateDomainRequest struct {
	Domain      string   `json:"domain"`
	Origins     []Origin `json:"origins"`
	HTTPS       bool     `json:"https"`
	NodeGroup   string   `json:"node_group"`
	CacheStatus string   `json:"cache_status"`
	Remark      string   `json:"remark"`
}

type UpdateDomainRequest struct {
	Origins     []Origin `json:"origins,omitempty"`
	HTTPS       *bool    `json:"https,omitempty"`
	NodeGroup   string   `json:"node_group,omitempty"`
	CacheStatus string   `json:"cache_status,omitempty"`
	Remark      string   `json:"remark,omitempty"`
}

type CacheRequest struct {
	Domains []string `json:"domains,omitempty"`
	URLs    []string `json:"urls,omitempty"`
	All     bool     `json:"all"`
}

type CacheResult struct {
	Accepted int      `json:"accepted"`
	Failed   int      `json:"failed"`
	JobID    string   `json:"job_id,omitempty"`
	Message  string   `json:"message"`
	Items    []string `json:"items,omitempty"`
}

type Certificate struct {
	ID        string     `json:"id"`
	Domains   []string   `json:"domains"`
	Issuer    string     `json:"issuer"`
	Status    string     `json:"status"`
	NotBefore *time.Time `json:"not_before,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	AutoRenew bool       `json:"auto_renew"`
}

type Protection struct {
	Enabled       bool           `json:"enabled"`
	WAFEnabled    bool           `json:"waf_enabled"`
	CCEnabled     bool           `json:"cc_enabled"`
	RateLimit     int            `json:"rate_limit"`
	ChallengeMode string         `json:"challenge_mode"`
	Settings      map[string]any `json:"settings"`
}

type Capabilities struct {
	Health           bool `json:"health"`
	ListNodes        bool `json:"list_nodes"`
	ListDomains      bool `json:"list_domains"`
	CreateDomain     bool `json:"create_domain"`
	UpdateDomain     bool `json:"update_domain"`
	DeleteDomain     bool `json:"delete_domain"`
	PurgeCache       bool `json:"purge_cache"`
	PreheatCache     bool `json:"preheat_cache"`
	ListCertificates bool `json:"list_certificates"`
	GetProtection    bool `json:"get_protection"`
	UpdateProtection bool `json:"update_protection"`
}

type CDNProvider interface {
	Health(context.Context) (*Health, error)

	ListNodes(context.Context) ([]Node, error)

	ListDomains(context.Context) ([]Domain, error)

	CreateDomain(context.Context, CreateDomainRequest) error

	UpdateDomain(context.Context, string, UpdateDomainRequest) error

	DeleteDomain(context.Context, string) error

	PurgeCache(context.Context, CacheRequest) (*CacheResult, error)

	PreheatCache(context.Context, CacheRequest) (*CacheResult, error)

	ListCerts(context.Context) ([]Certificate, error)

	GetProtection(context.Context) (*Protection, error)

	UpdateProtection(context.Context, Protection) error

	Capabilities() Capabilities

	Close() error
}

type Factory func(Config) (CDNProvider, error)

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
		return ErrInvalidConfig
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.factories[name]; exists {
		return errors.New("CDN provider already registered")
	}

	r.factories[name] = factory
	return nil
}

func (r *Registry) Get(
	name string,
	config Config,
) (CDNProvider, error) {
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
