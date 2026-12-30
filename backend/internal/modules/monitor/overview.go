package monitor

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"
)

type Counts struct {
	Total   int `json:"total"`
	Online  int `json:"online"`
	Offline int `json:"offline"`
	Unknown int `json:"unknown"`
	Stale   int `json:"stale"`
}

type GroupHealth struct {
	ID    *int64 `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	Counts
}

type RelayHealth struct {
	Counts
	OnlineRate float64        `json:"online_rate"`
	Best       *RelaySnapshot `json:"best"`
}

type Alert struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Severity     string     `json:"severity"`
	ResourceType Kind       `json:"resource_type"`
	ResourceID   int64      `json:"resource_id"`
	ResourceName string     `json:"resource_name"`
	Platform     Platform   `json:"platform"`
	Message      string     `json:"message"`
	Value        *float64   `json:"value,omitempty"`
	Threshold    *float64   `json:"threshold,omitempty"`
	ObservedAt   *time.Time `json:"observed_at"`
	Stale        bool       `json:"stale"`
}

type ResourceRank struct {
	AssetID     int64     `json:"asset_id"`
	Name        string    `json:"name"`
	GroupID     *int64    `json:"group_id"`
	GroupName   string    `json:"group_name"`
	Value       float64   `json:"value"`
	CollectedAt time.Time `json:"collected_at"`
	CPUCores    *float64  `json:"cpu_cores,omitempty"`
	Load1M      *float64  `json:"load_1m,omitempty"`
	DiskTotalGB *float64  `json:"disk_total_gb,omitempty"`
	NetRXMbps   *float64  `json:"net_rx_mbps,omitempty"`
	NetTXMbps   *float64  `json:"net_tx_mbps,omitempty"`
}

type Rankings struct {
	CPU             []ResourceRank `json:"cpu"`
	Load            []ResourceRank `json:"load"`
	Memory          []ResourceRank `json:"memory"`
	Disk            []ResourceRank `json:"disk"`
	Bandwidth       []ResourceRank `json:"bandwidth"`
	LinuxFreshCount int            `json:"linux_fresh_count"`
	LinuxTotalCount int            `json:"linux_total_count"`
}

type Overview struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Settings    Settings      `json:"settings"`
	Runtime     RuntimeStatus `json:"runtime"`
	CanManage   bool          `json:"can_manage"`
	Assets      Counts        `json:"assets"`
	Groups      []GroupHealth `json:"groups"`
	Relays      RelayHealth   `json:"relays"`
	Alerts      []Alert       `json:"alerts"`
	AlertCount  int           `json:"alert_count"`
	Top         Rankings      `json:"top"`
}

type AssetAccess func(context.Context, int64) (bool, error)

// BuildOverview queries persisted state only. It never triggers a probe or
// decrypts a credential. Scope can restrict inventory to the current user.
func BuildOverview(ctx context.Context, store SnapshotStore, scope AssetAccess, now time.Time) (Overview, error) {
	snap, err := store.Snapshot(ctx)
	if err != nil {
		return Overview{}, err
	}
	if scope != nil {
		filtered := make([]AssetSnapshot, 0, len(snap.Assets))
		for _, asset := range snap.Assets {
			if err := ctx.Err(); err != nil {
				return Overview{}, err
			}
			allowed, err := scope(ctx, asset.ID)
			if err != nil {
				return Overview{}, err
			}
			if allowed {
				filtered = append(filtered, asset)
			}
		}
		snap.Assets = filtered
		// Do not expose names of empty/inaccessible groups to scoped callers.
		groupIDs := make(map[int64]bool)
		for _, a := range filtered {
			if a.GroupID != nil {
				groupIDs[*a.GroupID] = true
			}
		}
		groups := make([]GroupSnapshot, 0, len(snap.Groups))
		for _, g := range snap.Groups {
			if groupIDs[g.ID] {
				groups = append(groups, g)
			}
		}
		snap.Groups = groups
	}
	return Aggregate(snap, now), nil
}

func staleAt(at *time.Time, now time.Time, interval int) bool {
	if at == nil || at.IsZero() {
		return true
	}
	// Allow a full scheduling gap plus slow target sweeps, and a floor of 5 min.
	age := time.Duration(interval) * 3 * time.Second
	if age < 5*time.Minute {
		age = 5 * time.Minute
	}
	return at.After(now.Add(time.Minute)) || now.Sub(*at) > age
}

func count(c *Counts, state State, stale bool) {
	c.Total++
	switch state {
	case Online:
		c.Online++
	case Offline:
		c.Offline++
	default:
		c.Unknown++
	}
	if stale {
		c.Stale++
	}
}

func validPercent(n *float64) bool {
	return n != nil && finiteRange(*n, 0, 100)
}

func validNonnegative(n *float64) bool {
	return n != nil && *n >= 0 && !math.IsInf(*n, 0) && !math.IsNaN(*n)
}

func pointer(v float64) *float64 { return &v }

func baseRank(a AssetSnapshot, v float64) ResourceRank {
	return ResourceRank{AssetID: a.ID, Name: a.Name, GroupID: a.GroupID, GroupName: a.GroupName,
		Value: v, CollectedAt: *a.MetricsAt}
}

func assetAlert(a AssetSnapshot, kind, severity, message string, at *time.Time, stale bool, v, t *float64) Alert {
	return Alert{ID: fmt.Sprintf("asset:%d:%s", a.ID, kind), Kind: kind, Severity: severity,
		ResourceType: AssetKind, ResourceID: a.ID, ResourceName: a.Name, Platform: a.Platform,
		Message: message, ObservedAt: at, Stale: stale, Value: v, Threshold: t}
}

func relayAlert(r RelaySnapshot, kind, severity, message string, stale bool, v, t *float64) Alert {
	return Alert{ID: fmt.Sprintf("relay:%d:%s", r.ID, kind), Kind: kind, Severity: severity,
		ResourceType: RelayKind, ResourceID: r.ID, ResourceName: r.Name, Platform: Other,
		Message: message, ObservedAt: r.CheckedAt, Stale: stale, Value: v, Threshold: t}
}

func top5(items []ResourceRank) []ResourceRank {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Value == items[j].Value {
			return items[i].AssetID < items[j].AssetID
		}
		return items[i].Value > items[j].Value
	})
	if len(items) > 5 {
		return items[:5]
	}
	return items
}

func Aggregate(s Snapshot, now time.Time) Overview {
	now = now.UTC()
	out := Overview{
		GeneratedAt: now, Settings: s.Settings, Groups: make([]GroupHealth, 0),
		Alerts: make([]Alert, 0), Top: Rankings{
			CPU: make([]ResourceRank, 0), Load: make([]ResourceRank, 0),
			Memory: make([]ResourceRank, 0), Disk: make([]ResourceRank, 0),
			Bandwidth: make([]ResourceRank, 0),
		},
	}
	groups := make(map[int64]int)
	for _, g := range s.Groups {
		id := g.ID
		groups[id] = len(out.Groups)
		out.Groups = append(out.Groups, GroupHealth{ID: &id, Name: g.Name, Color: g.Color})
	}
	ungrouped := len(out.Groups)
	out.Groups = append(out.Groups, GroupHealth{Name: "未分组"})
	for _, a := range s.Assets {
		stale := staleAt(a.CheckedAt, now, s.Settings.AssetProbeIntervalSec)
		count(&out.Assets, a.State, stale)
		pos := ungrouped
		if a.GroupID != nil {
			if idx, ok := groups[*a.GroupID]; ok {
				pos = idx
			}
		}
		count(&out.Groups[pos].Counts, a.State, stale)
		if a.State == Offline {
			out.Alerts = append(out.Alerts, assetAlert(a, "asset_offline", "critical", "端口或健康探测离线", a.CheckedAt, stale, nil, nil))
		} else if a.ProbeError {
			out.Alerts = append(out.Alerts, assetAlert(a, "asset_probe_error", "warning", "探测未完成，请检查配置或连接", a.CheckedAt, stale, nil, nil))
		}
		if a.Platform != Linux {
			continue
		}
		out.Top.LinuxTotalCount++
		// Old metrics from a previously connected host aren't live readings.
		// They must not create high-resource alarms for offline/Windows assets.
		if a.State != Online || stale || a.Metrics == nil ||
			staleAt(a.MetricsAt, now, s.Settings.AssetProbeIntervalSec) {
			continue
		}
		out.Top.LinuxFreshCount++
		m := a.Metrics
		if validPercent(m.CPUUsagePercent) {
			v := *m.CPUUsagePercent
			out.Top.CPU = append(out.Top.CPU, baseRank(a, v))
			if v >= s.Settings.CPUAlertThreshold {
				out.Alerts = append(out.Alerts, assetAlert(a, "cpu_high", "warning", "CPU 使用率达到告警阈值", a.MetricsAt, false, pointer(v), pointer(s.Settings.CPUAlertThreshold)))
			}
		}
		if validNonnegative(m.Load1M) && validNonnegative(m.CPUCores) && *m.CPUCores > 0 {
			normalized := *m.Load1M / *m.CPUCores
			if !math.IsNaN(normalized) && !math.IsInf(normalized, 0) {
				r := baseRank(a, normalized)
				r.CPUCores, r.Load1M = m.CPUCores, m.Load1M
				out.Top.Load = append(out.Top.Load, r)
				if normalized >= s.Settings.LoadAlertMultiplier {
					out.Alerts = append(out.Alerts, assetAlert(a, "load_high", "warning", "每核 1 分钟负载达到告警阈值", a.MetricsAt, false, pointer(normalized), pointer(s.Settings.LoadAlertMultiplier)))
				}
			}
		}
		if validPercent(m.MemUsagePercent) {
			v := *m.MemUsagePercent
			out.Top.Memory = append(out.Top.Memory, baseRank(a, v))
			if v >= s.Settings.MemAlertThreshold {
				out.Alerts = append(out.Alerts, assetAlert(a, "memory_high", "warning", "内存使用率达到告警阈值", a.MetricsAt, false, pointer(v), pointer(s.Settings.MemAlertThreshold)))
			}
		}
		if validPercent(m.DiskUsagePercent) {
			v := *m.DiskUsagePercent
			r := baseRank(a, v)
			if validNonnegative(m.DiskTotalGB) {
				r.DiskTotalGB = m.DiskTotalGB
			}
			out.Top.Disk = append(out.Top.Disk, r)
			if v >= s.Settings.DiskAlertThreshold {
				out.Alerts = append(out.Alerts, assetAlert(a, "disk_high", "warning", "硬盘使用率达到告警阈值", a.MetricsAt, false, pointer(v), pointer(s.Settings.DiskAlertThreshold)))
			}
		}
		if validNonnegative(m.NetRXMbps) && validNonnegative(m.NetTXMbps) {
			v := *m.NetRXMbps + *m.NetTXMbps
			if !math.IsInf(v, 0) {
				r := baseRank(a, v)
				r.NetRXMbps, r.NetTXMbps = m.NetRXMbps, m.NetTXMbps
				out.Top.Bandwidth = append(out.Top.Bandwidth, r)
			}
		}
	}
	for _, r := range s.Relays {
		stale := staleAt(r.CheckedAt, now, s.Settings.RelayProbeIntervalSec)
		count(&out.Relays.Counts, r.State, stale)
		if r.State == Offline {
			out.Alerts = append(out.Alerts, relayAlert(r, "relay_offline", "critical", "中转节点离线", stale, nil, nil))
		} else if r.ProbeError {
			out.Alerts = append(out.Alerts, relayAlert(r, "relay_probe_error", "warning", "中转节点探测未完成", stale, nil, nil))
		}
		if r.State != Online || stale || r.LatencyMS == nil || *r.LatencyMS < 0 {
			continue
		}
		if out.Relays.Best == nil || *r.LatencyMS < *out.Relays.Best.LatencyMS ||
			(*r.LatencyMS == *out.Relays.Best.LatencyMS && r.ID < out.Relays.Best.ID) {
			best := r
			out.Relays.Best = &best
		}
		if *r.LatencyMS >= int64(s.Settings.RelayLatencyAlertMS) {
			out.Alerts = append(out.Alerts, relayAlert(r, "relay_latency_high", "warning", "中转节点 RTT 达到告警阈值", false, pointer(float64(*r.LatencyMS)), pointer(float64(s.Settings.RelayLatencyAlertMS))))
		}
	}
	if out.Relays.Total > 0 {
		out.Relays.OnlineRate = math.Round(float64(out.Relays.Online)*1000/float64(out.Relays.Total)) / 10
	}
	out.Top.CPU = top5(out.Top.CPU)
	out.Top.Load = top5(out.Top.Load)
	out.Top.Memory = top5(out.Top.Memory)
	out.Top.Disk = top5(out.Top.Disk)
	out.Top.Bandwidth = top5(out.Top.Bandwidth)
	sort.Slice(out.Alerts, func(i, j int) bool {
		a, b := out.Alerts[i], out.Alerts[j]
		if a.Severity != b.Severity {
			return a.Severity == "critical"
		}
		if a.Stale != b.Stale {
			return !a.Stale
		}
		if a.ObservedAt != nil && b.ObservedAt != nil && !a.ObservedAt.Equal(*b.ObservedAt) {
			return a.ObservedAt.After(*b.ObservedAt)
		}
		if (a.ObservedAt != nil) != (b.ObservedAt != nil) {
			return a.ObservedAt != nil
		}
		return a.ID < b.ID
	})
	out.AlertCount = len(out.Alerts)
	return out
}
