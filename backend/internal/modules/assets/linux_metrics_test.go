package assets

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

const validLinuxMetricsJSON = `{
  "uptime_seconds": 1234567,
  "uptime_human": "14天 6小时 22分",
  "os_pretty": "Ubuntu 24.04 LTS",
  "kernel": "6.8.0",
  "cpu_cores": 8,
  "cpu_usage_percent": 23.6,
  "load_1m": 1.2,
  "load_5m": 0.9,
  "load_15m": 0.7,
  "mem_total_mb": 8192,
  "mem_used_mb": 4096,
  "mem_usage_percent": 50,
  "disk_total_gb": 500,
  "disk_used_gb": 220,
  "disk_usage_percent": 44,
  "disks": [
    {
      "mount": "/",
      "total_gb": 100,
      "used_gb": 45,
      "usage_percent": 45
    },
    {
      "mount": "/data",
      "total_gb": 400,
      "used_gb": 175,
      "usage_percent": 43.75
    }
  ],
  "net_rx_mbps": 12.5,
  "net_tx_mbps": 3.2,
  "net_rx_bytes_total": 987654321,
  "net_tx_bytes_total": 123456789,
  "collected_at": "2026-12-29T10:00:00Z"
}`

func TestParseLinuxMetrics(t *testing.T) {
	metrics, err := ParseLinuxMetrics(validLinuxMetricsJSON)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.CPUCores != 8 || metrics.OSPretty != "Ubuntu 24.04 LTS" || metrics.UptimeSeconds != 1234567 {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}
}

func TestParseLinuxMetricsMultipleDisks(t *testing.T) {
	metrics, err := ParseLinuxMetrics(validLinuxMetricsJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics.Disks) != 2 {
		t.Fatalf("expected 2 disks, got %d", len(metrics.Disks))
	}
}

func TestParseLinuxMetricsRejectsInvalidData(t *testing.T) {
	for _, value := range []string{
		"",
		"not json",
		`{"cpu_usage_percent": 120}`,
		`{"cpu_cores": -1}`,
		`{"mem_usage_percent": 200}`,
		`{"disk_usage_percent": -1}`,
		`{"net_rx_mbps": -10}`,
	} {
		if _, err := ParseLinuxMetrics(value); err == nil {
			t.Fatalf("invalid metrics accepted: %s", value)
		}
	}
}

func TestParseLinuxMetricsRejectsOversizedOutput(t *testing.T) {
	if _, err := ParseLinuxMetrics(string(make([]byte, 1024*1024+1))); err == nil {
		t.Fatal("oversized metrics output accepted")
	}
}

func TestFormatLinuxUptime(t *testing.T) {
	tests := []struct {
		seconds int64
		want    string
	}{
		{0, "0分"},
		{60, "1分"},
		{3600, "1小时 0分"},
		{86400, "1天 0分"},
		{1234567, "14天 6小时 56分"},
	}
	for _, test := range tests {
		if got := FormatLinuxUptime(test.seconds); got != test.want {
			t.Fatalf("FormatLinuxUptime(%d) = %q, want %q", test.seconds, got, test.want)
		}
	}
}

func TestLinuxMetricsCommandReadOnly(t *testing.T) {
	command := LinuxMetricsCommand()
	for _, forbidden := range []string{
		"apt install", "yum install", "systemctl restart", "iptables",
		"chpasswd", "rm -rf", "mkfs", "reboot", "shutdown",
	} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("read-only metrics command contains forbidden operation: %s", forbidden)
		}
	}
	for _, required := range []string{"/proc/stat", "/proc/uptime", "/proc/meminfo", "/proc/net/dev", "df -Pk", "sleep 1"} {
		if !strings.Contains(command, required) {
			t.Fatalf("metrics command missing %s", required)
		}
	}
}

type fakeMetricsRunner struct {
	output string
	err    error
	calls  int
}

func (f *fakeMetricsRunner) ExecReadOnly(
	ctx context.Context,
	assetID int64,
	port int,
	command string,
	timeout time.Duration,
) (string, error) {
	f.calls++
	if assetID <= 0 || port <= 0 || timeout <= 0 {
		return "", errors.New("invalid runner arguments")
	}
	return f.output, f.err
}

type fakeMetricsPersistence struct {
	assetID int64
	payload json.RawMessage
	savedAt time.Time
	calls   int
	err     error
}

func (f *fakeMetricsPersistence) SaveLinuxMetrics(
	ctx context.Context,
	assetID int64,
	metrics json.RawMessage,
	collectedAt time.Time,
) error {
	f.calls++
	f.assetID = assetID
	f.payload = append(json.RawMessage(nil), metrics...)
	f.savedAt = collectedAt
	return f.err
}

func TestWindowsSkipsLinuxMetrics(t *testing.T) {
	runner := &fakeMetricsRunner{output: validLinuxMetricsJSON}
	persistence := &fakeMetricsPersistence{}
	result := NewLinuxMetricsCoordinator(NewLinuxMetricsCollector(runner), persistence).Probe(
		context.Background(),
		LinuxMetricsProbeRequest{AssetID: 100, OSType: "windows", Port: 3389, CredentialBound: true},
	)
	if result.LinuxMetrics != nil || result.MetricsError != "" || runner.calls != 0 || persistence.calls != 0 {
		t.Fatal("Windows must not collect or return Linux metrics")
	}
}

func TestSSHNotBoundDegradesGracefully(t *testing.T) {
	runner := &fakeMetricsRunner{output: validLinuxMetricsJSON}
	persistence := &fakeMetricsPersistence{}
	result := NewLinuxMetricsCoordinator(NewLinuxMetricsCollector(runner), persistence).Probe(
		context.Background(),
		LinuxMetricsProbeRequest{AssetID: 101, OSType: "linux", Port: 22, CredentialBound: false},
	)
	if result.LinuxMetrics != nil || result.MetricsError == "" || runner.calls != 0 || persistence.calls != 0 {
		t.Fatal("unbound credential must degrade without collection")
	}
}

func TestLinuxMetricsCollectionAndPersistence(t *testing.T) {
	runner := &fakeMetricsRunner{output: validLinuxMetricsJSON}
	persistence := &fakeMetricsPersistence{}
	result := NewLinuxMetricsCoordinator(NewLinuxMetricsCollector(runner), persistence).Probe(
		context.Background(),
		LinuxMetricsProbeRequest{AssetID: 102, OSType: "linux", Port: 2222, CredentialBound: true},
	)
	if result.LinuxMetrics == nil || result.MetricsError != "" || runner.calls != 1 || persistence.calls != 1 {
		t.Fatalf("collection failed: %s", result.MetricsError)
	}
}

func TestLinuxMetricsSSHFailureDoesNotChangeOnlineState(t *testing.T) {
	runner := &fakeMetricsRunner{err: errors.New("SSH authentication failed")}
	persistence := &fakeMetricsPersistence{}
	result := NewLinuxMetricsCoordinator(NewLinuxMetricsCollector(runner), persistence).Probe(
		context.Background(),
		LinuxMetricsProbeRequest{AssetID: 103, OSType: "linux", Port: 22, CredentialBound: true},
	)
	if result.LinuxMetrics != nil || result.MetricsError == "" || persistence.calls != 0 {
		t.Fatal("failed collection must not persist metrics")
	}
}

func TestLinuxMetricsTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewLinuxMetricsCollector(&fakeMetricsRunner{output: validLinuxMetricsJSON}).Collect(ctx, 104, 22)
	if err == nil {
		t.Fatal("expected timeout or canceled context")
	}
}

func TestCalculateNetworkRate(t *testing.T) {
	rates := CalculateNetworkRate(
		NetworkCounters{RXBytes: 1_000_000, TXBytes: 2_000_000},
		NetworkCounters{RXBytes: 2_250_000, TXBytes: 2_500_000},
		time.Second,
	)
	if rates.RXMbps != 10 || rates.TXMbps != 4 {
		t.Fatalf("unexpected rates: %+v", rates)
	}
}

func TestCalculateNetworkRateCounterReset(t *testing.T) {
	rates := CalculateNetworkRate(
		NetworkCounters{RXBytes: 1000, TXBytes: 1000},
		NetworkCounters{RXBytes: 500, TXBytes: 500},
		time.Second,
	)
	if rates.RXMbps != 0 || rates.TXMbps != 0 {
		t.Fatal("counter reset must not produce negative bandwidth")
	}
}

func TestAggregateLinuxDisks(t *testing.T) {
	total, used, percent := AggregateLinuxDisks([]LinuxDiskMetric{
		{Mount: "/", TotalGB: 100, UsedGB: 40, UsagePercent: 40},
		{Mount: "/data", TotalGB: 400, UsedGB: 180, UsagePercent: 45},
		{Mount: "/backup", TotalGB: 500, UsedGB: 250, UsagePercent: 50},
	})
	if total != 1000 || used != 470 || percent != 47 {
		t.Fatalf("unexpected aggregate: %f %f %f", total, used, percent)
	}
}
