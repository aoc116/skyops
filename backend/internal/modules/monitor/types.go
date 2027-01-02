package monitor

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

type Kind string
type State string
type Platform = models.AssetPlatform

const (
	AssetKind Kind = "asset"
	RelayKind Kind = "relay"

	Online  State = "online"
	Offline State = "offline"
	Unknown State = "unknown"

	Linux   Platform = models.PlatformLinux
	Windows Platform = models.PlatformWindows
	Other   Platform = models.PlatformOther
)

const ProbeTimeout = 20 * time.Second

var (
	ErrBusy            = errors.New("monitor sweep already running")
	ErrNotRunning      = errors.New("monitor scheduler is not running")
	ErrAlreadyStarted  = errors.New("monitor scheduler has already started")
	ErrInvalidSettings = errors.New("invalid monitor settings")
)

type SettingsInput struct {
	Enabled               bool    `json:"enabled" gorm:"column:enabled"`
	AssetProbeIntervalSec int     `json:"asset_probe_interval_sec" gorm:"column:asset_probe_interval_sec"`
	RelayProbeIntervalSec int     `json:"relay_probe_interval_sec" gorm:"column:relay_probe_interval_sec"`
	MaxConcurrency        int     `json:"max_concurrency" gorm:"column:max_concurrency"`
	CPUAlertThreshold     float64 `json:"cpu_alert_threshold" gorm:"column:cpu_alert_threshold"`
	MemAlertThreshold     float64 `json:"mem_alert_threshold" gorm:"column:mem_alert_threshold"`
	DiskAlertThreshold    float64 `json:"disk_alert_threshold" gorm:"column:disk_alert_threshold"`
	LoadAlertMultiplier   float64 `json:"load_alert_multiplier" gorm:"column:load_alert_multiplier"`
	RelayLatencyAlertMS   int     `json:"relay_latency_alert_ms" gorm:"column:relay_latency_alert_ms"`
}

type Settings struct {
	SettingsInput    `gorm:"embedded"`
	LastAssetSweepAt *time.Time `json:"last_asset_sweep_at" gorm:"column:last_asset_sweep_at"`
	LastRelaySweepAt *time.Time `json:"last_relay_sweep_at" gorm:"column:last_relay_sweep_at"`
	UpdatedAt        time.Time  `json:"updated_at" gorm:"column:updated_at"`
}

func DefaultSettings() SettingsInput {
	return SettingsInput{
		Enabled: true, AssetProbeIntervalSec: 120, RelayProbeIntervalSec: 60,
		MaxConcurrency: 8, CPUAlertThreshold: 85, MemAlertThreshold: 85,
		DiskAlertThreshold: 85, LoadAlertMultiplier: 1.5, RelayLatencyAlertMS: 300,
	}
}

func finiteRange(v, low, high float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= low && v <= high
}

func (s SettingsInput) Validate() error {
	if s.AssetProbeIntervalSec < 15 || s.AssetProbeIntervalSec > 86400 ||
		s.RelayProbeIntervalSec < 15 || s.RelayProbeIntervalSec > 86400 ||
		s.MaxConcurrency < 1 || s.MaxConcurrency > 32 ||
		!finiteRange(s.CPUAlertThreshold, 0.01, 100) ||
		!finiteRange(s.MemAlertThreshold, 0.01, 100) ||
		!finiteRange(s.DiskAlertThreshold, 0.01, 100) ||
		!finiteRange(s.LoadAlertMultiplier, 0.1, 64) ||
		s.RelayLatencyAlertMS < 1 || s.RelayLatencyAlertMS > 60000 {
		return ErrInvalidSettings
	}
	return nil
}

type Target struct {
	ID       int64
	Kind     Kind
	Platform Platform
}

type Outcome struct {
	State        State
	LatencyMS    *int64
	CheckedAt    time.Time
	ProbeError   bool
	MetricsError string `json:"-"` // Diagnostic only; never changes network health.
}

func normalizeState(s State) State {
	switch s {
	case Online, Offline, Unknown:
		return s
	default:
		return Unknown
	}
}

func NormalizeOutcome(o Outcome, now time.Time) Outcome {
	o.State = normalizeState(o.State)
	o.CheckedAt = now.UTC()
	if o.ProbeError {
		o.State = Unknown
	}
	if o.State != Online || (o.LatencyMS != nil && *o.LatencyMS < 0) {
		o.LatencyMS = nil
	}
	return o
}

// ProbeFunc must honor ctx, including the cancellation of SSH and TCP/TLS
// connections. It must not use HTTP request context for background work.
type ProbeFunc func(context.Context, Target) (Outcome, error)

type ScheduleStore interface {
	GetSettings(context.Context) (Settings, error)
	UpdateSettings(context.Context, SettingsInput) (Settings, error)
	ListTargets(context.Context, Kind) ([]Target, error)
	SaveProbe(context.Context, Target, Outcome) error
	MarkSweep(context.Context, Kind, time.Time) error
}

type RuntimeStatus struct {
	Running   bool       `json:"running"`
	Manual    bool       `json:"manual"`
	Assets    bool       `json:"assets"`
	Relays    bool       `json:"relays"`
	StartedAt *time.Time `json:"started_at"`
	Done      int        `json:"done"`
	Total     int        `json:"total"`
	Failed    int        `json:"failed"`
}

type LinuxMetrics struct {
	CPUCores         *float64 `json:"cpu_cores"`
	CPUUsagePercent  *float64 `json:"cpu_usage_percent"`
	Load1M           *float64 `json:"load_1m"`
	Load5M           *float64 `json:"load_5m"`
	Load15M          *float64 `json:"load_15m"`
	MemUsagePercent  *float64 `json:"mem_usage_percent"`
	DiskUsagePercent *float64 `json:"disk_usage_percent"`
	DiskTotalGB      *float64 `json:"disk_total_gb"`
	NetRXMbps        *float64 `json:"net_rx_mbps"`
	NetTXMbps        *float64 `json:"net_tx_mbps"`
}

type AssetSnapshot struct {
	ID         int64
	Name       string
	GroupID    *int64
	GroupName  string
	Platform   Platform
	State      State
	LatencyMS  *int64
	CheckedAt  *time.Time
	ProbeError bool
	Metrics    *LinuxMetrics
	MetricsAt  *time.Time
}

type RelaySnapshot struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Region     string     `json:"region"`
	State      State      `json:"state"`
	LatencyMS  *int64     `json:"latency_ms"`
	CheckedAt  *time.Time `json:"checked_at"`
	ProbeError bool       `json:"probe_error"`
}

type GroupSnapshot struct {
	ID        int64
	Name      string
	Color     string
	SortOrder int
}

type Snapshot struct {
	Settings Settings
	Assets   []AssetSnapshot
	Relays   []RelaySnapshot
	Groups   []GroupSnapshot
}

type SnapshotStore interface {
	Snapshot(context.Context) (Snapshot, error)
}
