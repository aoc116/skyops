package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type SQLStore struct{ db *gorm.DB }

func NewSQLStore(db *gorm.DB) *SQLStore { return &SQLStore{db: db} }

const settingsColumns = `enabled, asset_probe_interval_sec, relay_probe_interval_sec,
max_concurrency, cpu_alert_threshold, mem_alert_threshold, disk_alert_threshold,
load_alert_multiplier, relay_latency_alert_ms, last_asset_sweep_at,
last_relay_sweep_at, updated_at`

func readSettings(db *gorm.DB) (Settings, error) {
	var s Settings
	result := db.Raw("SELECT " + settingsColumns + " FROM monitor_settings WHERE id=1").Scan(&s)
	if result.Error != nil {
		return s, result.Error
	}
	if result.RowsAffected != 1 {
		return s, errors.New("monitor settings row missing; apply migration 000011")
	}
	if err := s.SettingsInput.Validate(); err != nil {
		return s, err
	}
	return s, nil
}

func (s *SQLStore) GetSettings(ctx context.Context) (Settings, error) {
	return readSettings(s.db.WithContext(ctx))
}

func (s *SQLStore) UpdateSettings(ctx context.Context, cfg SettingsInput) (Settings, error) {
	var out Settings
	if err := cfg.Validate(); err != nil {
		return out, err
	}
	q := s.db.WithContext(ctx).Raw(`UPDATE monitor_settings SET
		enabled=?, asset_probe_interval_sec=?, relay_probe_interval_sec=?, max_concurrency=?,
		cpu_alert_threshold=?, mem_alert_threshold=?, disk_alert_threshold=?,
		load_alert_multiplier=?, relay_latency_alert_ms=?, updated_at=now()
		WHERE id=1 RETURNING `+settingsColumns,
		cfg.Enabled, cfg.AssetProbeIntervalSec, cfg.RelayProbeIntervalSec, cfg.MaxConcurrency,
		cfg.CPUAlertThreshold, cfg.MemAlertThreshold, cfg.DiskAlertThreshold,
		cfg.LoadAlertMultiplier, cfg.RelayLatencyAlertMS).Scan(&out)
	if q.Error != nil {
		return out, q.Error
	}
	if q.RowsAffected != 1 {
		return out, errors.New("monitor settings row missing")
	}
	return out, nil
}

// Assets are soft-deleted and status=1 is enabled under the Batch 1-12 schema.
// Never probe a disabled target, including between inventory reads.
const assetEnabled = "a.deleted_at IS NULL AND a.status = 1"

// Batch 9 installations use enabled plus status/health_state, or a status
// field that carries enablement. The explicit enable flag wins; an offline
// node must remain eligible for recovery probes.
const relayEnabled = `(to_jsonb(r)->>'deleted_at') IS NULL AND (
	CASE WHEN (to_jsonb(r)->>'enabled') IS NOT NULL
	THEN lower(to_jsonb(r)->>'enabled') IN ('true','t','1')
	WHEN (to_jsonb(r)->>'is_enabled') IS NOT NULL
	THEN lower(to_jsonb(r)->>'is_enabled') IN ('true','t','1')
	ELSE lower(coalesce(to_jsonb(r)->>'status','')) IN
	('1','true','enabled','active','online','offline','healthy','unhealthy','unknown','up','down','pending')
	END
)`

type IdentityRow struct {
	ID        int64
	AssetType string
	Provider  string
	OS        string
	Protocol  string
}

const assetIdentity = `a.id, a.type::text AS asset_type,
coalesce(a.provider,'') AS provider,
coalesce(a.metadata->>'os_type', a.metadata->>'os', '') AS os,
coalesce(a.metadata->>'protocol', a.metadata->>'remote_protocol', '') AS protocol`

// Windows overrides an inconsistent SSH label. A generic server without any
// affirmative Linux/SSH identity is Other, never assumed Linux here.
func classifyAsset(kind, provider, osName, protocol string) Platform {
	values := []string{kind, provider, osName, protocol}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "rdp" || v == "rdp_server" || strings.HasPrefix(v, "windows") ||
			strings.HasPrefix(v, "win_server") {
			return Windows
		}
	}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		switch v {
		case "linux", "ssh", "linux_server", "ubuntu", "debian", "centos", "rocky", "alpine", "rhel", "fedora", "alma", "almalinux":
			return Linux
		}
	}
	return Other
}

func (s *SQLStore) ListTargets(ctx context.Context, kind Kind) ([]Target, error) {
	out := make([]Target, 0)
	switch kind {
	case AssetKind:
		var rows []IdentityRow
		if err := s.db.WithContext(ctx).Raw("SELECT " + assetIdentity +
			" FROM assets a WHERE " + assetEnabled + " ORDER BY a.id").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, Target{ID: r.ID, Kind: kind, Platform: classifyAsset(r.AssetType, r.Provider, r.OS, r.Protocol)})
		}
	case RelayKind:
		var rows []struct{ ID int64 }
		if err := s.db.WithContext(ctx).Raw("SELECT r.id FROM relay_nodes r WHERE " + relayEnabled + " ORDER BY r.id").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, Target{ID: r.ID, Kind: kind, Platform: Other})
		}
	default:
		return nil, errors.New("invalid monitor target kind")
	}
	return out, nil
}

func (s *SQLStore) SaveProbe(ctx context.Context, t Target, o Outcome) error {
	if t.ID <= 0 || o.CheckedAt.IsZero() {
		return errors.New("invalid monitor outcome")
	}
	var table, key, source, eligible string
	switch t.Kind {
	case AssetKind:
		table, key, source, eligible = "monitor_asset_results", "asset_id", "assets a", "a.id=? AND "+assetEnabled
	case RelayKind:
		table, key, source, eligible = "monitor_relay_results", "relay_node_id", "relay_nodes r", "r.id=? AND "+relayEnabled
	default:
		return errors.New("invalid monitor target kind")
	}
	// All SQL identifiers and predicates above are static constants. Parameters
	// alone contain target values. A deleted/disabled target is skipped.
	query := fmt.Sprintf(`INSERT INTO %s (%s,state,latency_ms,checked_at,probe_error)
		SELECT ?,?,?,?,? WHERE EXISTS (SELECT 1 FROM %s WHERE %s)
		ON CONFLICT (%s) DO UPDATE SET state=EXCLUDED.state,
		latency_ms=EXCLUDED.latency_ms, checked_at=EXCLUDED.checked_at,
		probe_error=EXCLUDED.probe_error
		WHERE %s.checked_at <= EXCLUDED.checked_at`, table, key, source, eligible, key, table)
	o = NormalizeOutcome(o, o.CheckedAt)
	return s.db.WithContext(ctx).Exec(query, t.ID, o.State, o.LatencyMS, o.CheckedAt, o.ProbeError, t.ID).Error
}

func (s *SQLStore) MarkSweep(ctx context.Context, kind Kind, at time.Time) error {
	var col string
	switch kind {
	case AssetKind:
		col = "last_asset_sweep_at"
	case RelayKind:
		col = "last_relay_sweep_at"
	default:
		return errors.New("invalid monitor sweep kind")
	}
	result := s.db.WithContext(ctx).Exec("UPDATE monitor_settings SET "+col+
		"=GREATEST("+col+", ?) WHERE id=1", at.UTC())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("monitor settings row missing")
	}
	return nil
}

type ResultRow struct {
	MonitorState     string
	MonitorLatency   *int64
	MonitorCheckedAt *time.Time
	MonitorError     bool
}

type assetRow struct {
	IdentityRow     IdentityRow `gorm:"embedded"`
	Name            string
	GroupID         *int64
	GroupName       string
	NativeState     string
	NativeLatency   string
	NativeCheckedAt *time.Time
	MetricsJSON     string
	MetricsAt       *time.Time
	ResultRow       ResultRow `gorm:"embedded"`
}

type relayRow struct {
	ID            int64
	Name          string
	Region        string
	NativeState   string
	NativeLatency string
	NativeChecked string
	ResultRow     ResultRow `gorm:"embedded"`
}

const resultSelect = `COALESCE(m.state,'') AS monitor_state,
m.latency_ms AS monitor_latency, m.checked_at AS monitor_checked_at,
COALESCE(m.probe_error,FALSE) AS monitor_error`

const relaySelect = `r.id, r.name,
COALESCE(to_jsonb(r)->>'region',to_jsonb(r)->>'region_label','') AS region,
COALESCE(NULLIF(to_jsonb(r)->>'health_status',''),
NULLIF(to_jsonb(r)->>'health_state',''),NULLIF(to_jsonb(r)->>'last_health_status',''),
NULLIF(to_jsonb(r)->>'status',''),'') AS native_state,
COALESCE(to_jsonb(r)->>'latency_ms',to_jsonb(r)->>'last_latency_ms','') AS native_latency,
COALESCE(to_jsonb(r)->>'last_probe_at',to_jsonb(r)->>'last_checked_at',
to_jsonb(r)->>'last_probed_at',to_jsonb(r)->>'last_health_check_at',
to_jsonb(r)->>'last_check_at',to_jsonb(r)->>'checked_at','') AS native_checked`

func nativeState(s string) State {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "healthy", "online", "up", "available", "success":
		return Online
	case "unhealthy", "offline", "down", "unavailable", "failed", "error":
		return Offline
	default:
		return Unknown
	}
}

func parseLatency(s string) *int64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 86400000 {
		return nil
	}
	n := int64(math.Round(v))
	return &n
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

func effective(native State, latency *int64, at *time.Time, r ResultRow) (State, *int64, *time.Time, bool) {
	if r.MonitorCheckedAt != nil && (at == nil || !at.After(*r.MonitorCheckedAt)) {
		return normalizeState(State(r.MonitorState)), r.MonitorLatency, r.MonitorCheckedAt, r.MonitorError
	}
	if native != Online {
		latency = nil
	}
	return native, latency, at, false
}

func decodeMetrics(value string) *LinuxMetrics {
	if value == "" || value == "null" {
		return nil
	}
	var metrics LinuxMetrics
	if err := json.Unmarshal([]byte(value), &metrics); err != nil {
		return nil
	}
	if metrics.CPUUsagePercent == nil && metrics.Load1M == nil && metrics.MemUsagePercent == nil &&
		metrics.DiskUsagePercent == nil && metrics.NetRXMbps == nil && metrics.NetTXMbps == nil {
		return nil
	}
	return &metrics
}

// Snapshot runs all reads in one consistent, read-only PostgreSQL transaction.
// It never selects hosts, decrypted credentials or full asset metadata.
func (s *SQLStore) Snapshot(ctx context.Context) (Snapshot, error) {
	out := Snapshot{Assets: make([]AssetSnapshot, 0), Relays: make([]RelaySnapshot, 0), Groups: make([]GroupSnapshot, 0)}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		cfg, err := readSettings(tx)
		if err != nil {
			return err
		}
		out.Settings = cfg
		if err := tx.Raw(`SELECT id,name,COALESCE(color,'') AS color,sort_order
			FROM asset_groups ORDER BY sort_order,id`).Scan(&out.Groups).Error; err != nil {
			return err
		}
		var assets []assetRow
		if err := tx.Raw("SELECT " + assetIdentity + `,a.name,a.group_id,
			COALESCE(g.name,'') AS group_name,
			COALESCE(a.last_health_status::text,'') AS native_state,
			COALESCE(to_jsonb(a)->>'last_latency_ms',to_jsonb(a)->>'last_health_latency_ms',
			to_jsonb(a)->>'latency_ms','') AS native_latency,
			a.last_health_check_at AS native_checked_at,
			CASE WHEN a.last_metrics IS NULL THEN '' ELSE jsonb_build_object(
				'cpu_cores',a.last_metrics->'cpu_cores',
				'cpu_usage_percent',a.last_metrics->'cpu_usage_percent',
				'load_1m',a.last_metrics->'load_1m',
				'load_5m',a.last_metrics->'load_5m',
				'load_15m',a.last_metrics->'load_15m',
				'mem_usage_percent',a.last_metrics->'mem_usage_percent',
				'disk_usage_percent',a.last_metrics->'disk_usage_percent',
				'disk_total_gb',a.last_metrics->'disk_total_gb',
				'net_rx_mbps',a.last_metrics->'net_rx_mbps',
				'net_tx_mbps',a.last_metrics->'net_tx_mbps'
			)::text END AS metrics_json,
			a.last_metrics_at AS metrics_at, ` + resultSelect +
			" FROM assets a LEFT JOIN asset_groups g ON a.group_id=g.id" +
			" LEFT JOIN monitor_asset_results m ON a.id=m.asset_id" +
			" WHERE " + assetEnabled + " ORDER BY a.id").Scan(&assets).Error; err != nil {
			return err
		}
		for _, a := range assets {
			p := classifyAsset(a.IdentityRow.AssetType, a.IdentityRow.Provider, a.IdentityRow.OS, a.IdentityRow.Protocol)
			state, lat, checked, probeErr := effective(nativeState(a.NativeState), parseLatency(a.NativeLatency), a.NativeCheckedAt, a.ResultRow)
			x := AssetSnapshot{ID: a.IdentityRow.ID, Name: a.Name, GroupID: a.GroupID, GroupName: a.GroupName,
				Platform: p, State: state, LatencyMS: lat, CheckedAt: checked, ProbeError: probeErr}
			if p == Linux {
				x.Metrics = decodeMetrics(a.MetricsJSON)
				x.MetricsAt = a.MetricsAt
			}
			out.Assets = append(out.Assets, x)
		}
		var relays []relayRow
		if err := tx.Raw("SELECT " + relaySelect + ", " + resultSelect +
			" FROM relay_nodes r LEFT JOIN monitor_relay_results m ON r.id=m.relay_node_id" +
			" WHERE " + relayEnabled + " ORDER BY r.id").Scan(&relays).Error; err != nil {
			return err
		}
		for _, r := range relays {
			state, lat, checked, probeErr := effective(nativeState(r.NativeState), parseLatency(r.NativeLatency), parseTime(r.NativeChecked), r.ResultRow)
			out.Relays = append(out.Relays, RelaySnapshot{ID: r.ID, Name: r.Name, Region: r.Region,
				State: state, LatencyMS: lat, CheckedAt: checked, ProbeError: probeErr})
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}

// ReadNativeRelay is used after the existing Batch 9 probe persists its result.
// It intentionally ignores this monitor's own previous result.
func (s *SQLStore) ReadNativeRelay(ctx context.Context, id int64) (RelaySnapshot, error) {
	var row relayRow
	r := s.db.WithContext(ctx).Raw("SELECT "+relaySelect+" FROM relay_nodes r WHERE r.id=? AND "+relayEnabled, id).Scan(&row)
	if r.Error != nil {
		return RelaySnapshot{}, r.Error
	}
	if r.RowsAffected != 1 {
		return RelaySnapshot{}, gorm.ErrRecordNotFound
	}
	state := nativeState(row.NativeState)
	lat := parseLatency(row.NativeLatency)
	if state != Online {
		lat = nil
	}
	return RelaySnapshot{ID: row.ID, Name: row.Name, Region: row.Region, State: state, LatencyMS: lat, CheckedAt: parseTime(row.NativeChecked)}, nil
}
