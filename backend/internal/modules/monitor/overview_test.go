package monitor

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func metric(v float64) *float64 { return &v }
func int64p(v int64) *int64     { return &v }

func TestAggregateLinuxOnlyFreshAndRanked(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-time.Hour)
	snap := Snapshot{
		Settings: Settings{SettingsInput: DefaultSettings()},
		Groups:   []GroupSnapshot{{ID: 1, Name: "生产"}, {ID: 2, Name: "空组"}},
	}
	for i := int64(1); i <= 6; i++ {
		v := 80 + float64(i)*3
		snap.Assets = append(snap.Assets, AssetSnapshot{ID: i, Name: "Linux", GroupID: int64p(1),
			Platform: Linux, State: Online, CheckedAt: &now, MetricsAt: &now,
			Metrics: &LinuxMetrics{CPUUsagePercent: metric(v), CPUCores: metric(4), Load1M: metric(8),
				MemUsagePercent: metric(v), DiskUsagePercent: metric(v), NetRXMbps: metric(v), NetTXMbps: metric(1)}})
	}
	snap.Assets = append(snap.Assets,
		AssetSnapshot{ID: 7, Name: "Windows", Platform: Windows, State: Online, CheckedAt: &now, MetricsAt: &now,
			Metrics: &LinuxMetrics{CPUUsagePercent: metric(100), CPUCores: metric(1), Load1M: metric(99)}},
		AssetSnapshot{ID: 8, Name: "Offline", Platform: Linux, State: Offline, CheckedAt: &now, MetricsAt: &now,
			Metrics: &LinuxMetrics{CPUUsagePercent: metric(100)}},
		AssetSnapshot{ID: 9, Name: "Stale metrics", Platform: Linux, State: Online, CheckedAt: &now, MetricsAt: &old,
			Metrics: &LinuxMetrics{CPUUsagePercent: metric(100)}},
		AssetSnapshot{ID: 10, Name: "Unobserved", State: Unknown},
	)
	snap.Relays = []RelaySnapshot{
		{ID: 1, Name: "best", State: Online, LatencyMS: int64p(5), CheckedAt: &now},
		{ID: 2, Name: "high", State: Online, LatencyMS: int64p(400), CheckedAt: &now},
		{ID: 3, Name: "old", State: Online, LatencyMS: int64p(1), CheckedAt: &old},
		{ID: 4, Name: "offline", State: Offline, CheckedAt: &now},
	}
	o := Aggregate(snap, now)
	if o.Assets.Total != 10 || o.Assets.Online != 8 || o.Assets.Offline != 1 || o.Assets.Unknown != 1 {
		t.Fatalf("asset totals incorrect: %+v", o.Assets)
	}
	if o.Top.LinuxTotalCount != 8 || o.Top.LinuxFreshCount != 6 || len(o.Top.CPU) != 5 || o.Top.CPU[0].AssetID != 6 {
		t.Fatal("Linux filtering or Top 5 ordering incorrect")
	}
	if len(o.Top.Load) != 5 || o.Top.Load[0].Value != 2 || o.Top.Load[0].AssetID != 1 {
		t.Fatal("normalized load ranking or tie-break incorrect")
	}
	if len(o.Groups) != 3 || o.Groups[0].Total != 6 || o.Groups[1].Total != 0 || o.Groups[2].Total != 4 {
		t.Fatal("group counts incorrect")
	}
	if o.Relays.Online != 3 || o.Relays.OnlineRate != 75 || o.Relays.Best == nil || o.Relays.Best.ID != 1 {
		t.Fatal("relay best selection must ignore stale RTT")
	}
	var relayHigh, loadHigh, offline bool
	for _, a := range o.Alerts {
		if a.ResourceType == AssetKind && (a.ResourceID == 7 || a.ResourceID == 9) {
			t.Fatal("Windows/stale metrics generated resource alert")
		}
		if a.Kind == "relay_latency_high" {
			relayHigh = true
		}
		if a.Kind == "load_high" {
			loadHigh = true
		}
		if a.Kind == "asset_offline" {
			offline = true
		}
	}
	if !relayHigh || !loadHigh || !offline || o.AlertCount != len(o.Alerts) {
		t.Fatal("missing alerts")
	}
}

func TestAggregateDoesNotTreatUnknownAsOffline(t *testing.T) {
	now := time.Now()
	out := Aggregate(Snapshot{
		Settings: Settings{SettingsInput: DefaultSettings()},
		Assets:   []AssetSnapshot{{ID: 1, State: Unknown, ProbeError: true, CheckedAt: &now}},
		Relays:   []RelaySnapshot{{ID: 1, State: Unknown}},
	}, now)
	if out.Assets.Offline != 0 || out.Relays.Offline != 0 || out.AlertCount != 1 ||
		out.Alerts[0].Kind != "asset_probe_error" {
		t.Fatal("unknown misclassified")
	}
}

func TestInvalidMetricsDoNotPoisonJSONRankings(t *testing.T) {
	now := time.Now()
	inf := math.Inf(1)
	nan := math.NaN()
	out := Aggregate(Snapshot{
		Settings: Settings{SettingsInput: DefaultSettings()},
		Assets: []AssetSnapshot{{ID: 1, Platform: Linux, State: Online, CheckedAt: &now, MetricsAt: &now,
			Metrics: &LinuxMetrics{CPUUsagePercent: &nan, CPUCores: metric(1), Load1M: &inf, NetRXMbps: &nan, NetTXMbps: metric(2), MemUsagePercent: metric(101)}}},
	}, now)
	if len(out.Top.CPU)+len(out.Top.Load)+len(out.Top.Bandwidth)+len(out.Top.Memory) != 0 {
		t.Fatal("invalid metrics accepted")
	}
}

type snapshotFake struct{ snap Snapshot }

func (f snapshotFake) Snapshot(context.Context) (Snapshot, error) { return f.snap, nil }

func TestOverviewAuthorizationFiltersAssetsAndGroups(t *testing.T) {
	now := time.Now()
	snap := Snapshot{
		Settings: Settings{SettingsInput: DefaultSettings()},
		Groups:   []GroupSnapshot{{ID: 1, Name: "allowed"}, {ID: 2, Name: "hidden"}},
		Assets: []AssetSnapshot{
			{ID: 1, GroupID: int64p(1), State: Online, CheckedAt: &now},
			{ID: 2, GroupID: int64p(2), State: Offline, CheckedAt: &now},
		},
	}
	out, err := BuildOverview(context.Background(), snapshotFake{snap}, func(_ context.Context, id int64) (bool, error) { return id == 1, nil }, now)
	if err != nil || out.Assets.Total != 1 || out.AlertCount != 0 || len(out.Groups) != 2 {
		t.Fatal("unauthorized asset was not filtered")
	}
	for _, g := range out.Groups {
		if g.Name == "hidden" {
			t.Fatal("inaccessible group name exposed")
		}
	}
	_, err = BuildOverview(context.Background(), snapshotFake{snap}, func(context.Context, int64) (bool, error) { return false, errors.New("auth failed") }, now)
	if err == nil {
		t.Fatal("authorization failures must fail closed")
	}
}

func TestClassifyWindowsOverridesSSH(t *testing.T) {
	if classifyAsset("server", "ssh", "Windows Server 2022", "ssh") != Windows {
		t.Fatal("Windows treated as Linux")
	}
	if classifyAsset("rdp_server", "ssh", "", "") != Windows {
		t.Fatal("RDP treated as Linux")
	}
	if classifyAsset("server", "ssh", "", "") != Linux {
		t.Fatal("SSH not classified")
	}
	if classifyAsset("panel", "bt", "", "https") != Other {
		t.Fatal("panel treated as Linux")
	}
	if classifyAsset("server", "", "", "") != Other {
		t.Fatal("unidentified server treated as Linux")
	}
}

func TestEffectiveStateUsesLatestManualProbe(t *testing.T) {
	old := time.Now().Add(-time.Minute)
	now := time.Now()
	s, lat, at, errFlag := effective(Online, int64p(7), &now, ResultRow{MonitorState: "offline", MonitorCheckedAt: &old})
	if s != Online || lat == nil || *lat != 7 || at == nil || errFlag {
		t.Fatal("manual probe did not supersede old sweep")
	}
	s, _, _, errFlag = effective(Online, int64p(7), &old, ResultRow{MonitorState: "unknown", MonitorCheckedAt: &now, MonitorError: true})
	if s != Unknown || !errFlag {
		t.Fatal("new probe error ignored")
	}
	if parseTime(now.UTC().Format(time.RFC3339Nano)) == nil || parseLatency("-1") != nil || parseLatency("NaN") != nil {
		t.Fatal("parsing bounds invalid")
	}
	if decodeMetrics("null") != nil || decodeMetrics("{}") != nil {
		t.Fatal("empty metrics should not be displayed")
	}
}
