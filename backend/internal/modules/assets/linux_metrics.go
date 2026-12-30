package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

var (
	ErrLinuxMetricsTimeout = errors.New("linux metrics collection timeout")
	ErrLinuxMetricsOutput  = errors.New("invalid linux metrics output")
	ErrLinuxMetricsRunner  = errors.New("linux metrics runner unavailable")
)

const (
	DefaultLinuxMetricsTimeout        = 9 * time.Second
	DefaultLinuxMetricsCommandTimeout = 8 * time.Second
)

type LinuxDiskMetric struct {
	Mount        string  `json:"mount"`
	TotalGB      float64 `json:"total_gb"`
	UsedGB       float64 `json:"used_gb"`
	UsagePercent float64 `json:"usage_percent"`
}

type AssetLinuxMetrics struct {
	UptimeSeconds int64  `json:"uptime_seconds"`
	UptimeHuman   string `json:"uptime_human"`

	OSPretty string `json:"os_pretty"`
	Kernel   string `json:"kernel"`

	CPUCores        int     `json:"cpu_cores"`
	CPUUsagePercent float64 `json:"cpu_usage_percent"`

	Load1M  float64 `json:"load_1m"`
	Load5M  float64 `json:"load_5m"`
	Load15M float64 `json:"load_15m"`

	MemTotalMB      float64 `json:"mem_total_mb"`
	MemUsedMB       float64 `json:"mem_used_mb"`
	MemUsagePercent float64 `json:"mem_usage_percent"`

	DiskTotalGB      float64           `json:"disk_total_gb"`
	DiskUsedGB       float64           `json:"disk_used_gb"`
	DiskUsagePercent float64           `json:"disk_usage_percent"`
	Disks            []LinuxDiskMetric `json:"disks"`

	NetRXMbps float64 `json:"net_rx_mbps"`
	NetTXMbps float64 `json:"net_tx_mbps"`

	NetRXBytesTotal uint64 `json:"net_rx_bytes_total"`
	NetTXBytesTotal uint64 `json:"net_tx_bytes_total"`

	CollectedAt time.Time `json:"collected_at"`
}

type LinuxMetricsRunner interface {
	ExecReadOnly(
		ctx context.Context,
		assetID int64,
		port int,
		command string,
		timeout time.Duration,
	) (string, error)
}

type LinuxMetricsCollector struct {
	runner  LinuxMetricsRunner
	timeout time.Duration
}

func NewLinuxMetricsCollector(runner LinuxMetricsRunner) *LinuxMetricsCollector {
	return &LinuxMetricsCollector{
		runner:  runner,
		timeout: DefaultLinuxMetricsTimeout,
	}
}

func NewLinuxMetricsCollectorWithTimeout(
	runner LinuxMetricsRunner,
	timeout time.Duration,
) *LinuxMetricsCollector {
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = DefaultLinuxMetricsTimeout
	}

	return &LinuxMetricsCollector{
		runner:  runner,
		timeout: timeout,
	}
}

func (c *LinuxMetricsCollector) Collect(
	ctx context.Context,
	assetID int64,
	port int,
) (*AssetLinuxMetrics, error) {
	if c == nil || c.runner == nil {
		return nil, ErrLinuxMetricsRunner
	}

	if assetID <= 0 {
		return nil, errors.New("invalid asset ID")
	}

	if port < 1 || port > 65535 {
		return nil, errors.New("invalid SSH port")
	}

	timeout := c.timeout
	if timeout <= 0 {
		timeout = DefaultLinuxMetricsTimeout
	}

	collectCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	output, err := c.runner.ExecReadOnly(
		collectCtx,
		assetID,
		port,
		LinuxMetricsCommand(),
		DefaultLinuxMetricsCommandTimeout,
	)
	if err != nil {
		if errors.Is(collectCtx.Err(), context.DeadlineExceeded) ||
			errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(err, context.Canceled) {
			return nil, ErrLinuxMetricsTimeout
		}

		return nil, fmt.Errorf("SSH metrics execution: %w", err)
	}

	if collectCtx.Err() != nil {
		return nil, ErrLinuxMetricsTimeout
	}

	return ParseLinuxMetrics(output)
}

func ParseLinuxMetrics(output string) (*AssetLinuxMetrics, error) {
	output = strings.TrimSpace(output)

	if output == "" || len(output) > 1024*1024 {
		return nil, ErrLinuxMetricsOutput
	}

	start := strings.IndexByte(output, '{')
	end := strings.LastIndexByte(output, '}')

	if start < 0 || end <= start {
		return nil, ErrLinuxMetricsOutput
	}

	payload := output[start : end+1]

	decoder := json.NewDecoder(bytes.NewReader([]byte(payload)))
	decoder.DisallowUnknownFields()

	var metrics AssetLinuxMetrics

	if err := decoder.Decode(&metrics); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLinuxMetricsOutput, err)
	}

	if metrics.UptimeSeconds < 0 ||
		metrics.CPUCores < 1 ||
		metrics.CPUUsagePercent < 0 ||
		metrics.CPUUsagePercent > 100 ||
		metrics.MemTotalMB < 0 ||
		metrics.MemUsedMB < 0 ||
		metrics.MemUsagePercent < 0 ||
		metrics.MemUsagePercent > 100 ||
		metrics.DiskTotalGB < 0 ||
		metrics.DiskUsedGB < 0 ||
		metrics.DiskUsagePercent < 0 ||
		metrics.DiskUsagePercent > 100 ||
		metrics.NetRXMbps < 0 ||
		metrics.NetTXMbps < 0 {
		return nil, ErrLinuxMetricsOutput
	}

	if metrics.OSPretty == "" ||
		metrics.Kernel == "" ||
		metrics.CollectedAt.IsZero() {
		return nil, ErrLinuxMetricsOutput
	}

	if math.IsNaN(metrics.CPUUsagePercent) ||
		math.IsInf(metrics.CPUUsagePercent, 0) {
		return nil, ErrLinuxMetricsOutput
	}

	if len(metrics.Disks) > 256 {
		return nil, ErrLinuxMetricsOutput
	}

	for _, disk := range metrics.Disks {
		if disk.Mount == "" ||
			disk.TotalGB < 0 ||
			disk.UsedGB < 0 ||
			disk.UsagePercent < 0 ||
			disk.UsagePercent > 100 {
			return nil, ErrLinuxMetricsOutput
		}
	}

	return &metrics, nil
}

func FormatLinuxUptime(seconds int64) string {
	if seconds < 0 {
		return ""
	}

	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60

	parts := make([]string, 0, 3)

	if days > 0 {
		parts = append(parts, strconv.FormatInt(days, 10)+"天")
	}

	if hours > 0 {
		parts = append(parts, strconv.FormatInt(hours, 10)+"小时")
	}

	parts = append(parts, strconv.FormatInt(minutes, 10)+"分")

	return strings.Join(parts, " ")
}

type LinuxMetricsPersistence interface {
	SaveLinuxMetrics(
		ctx context.Context,
		assetID int64,
		metrics json.RawMessage,
		collectedAt time.Time,
	) error
}

type LinuxMetricsProbeRequest struct {
	AssetID         int64
	OSType          string
	Port            int
	CredentialBound bool
}

type LinuxMetricsProbeResult struct {
	LinuxMetrics       *AssetLinuxMetrics `json:"linux_metrics,omitempty"`
	MetricsError       string             `json:"metrics_error,omitempty"`
	MetricsCollectedAt *time.Time         `json:"metrics_collected_at,omitempty"`
}

type LinuxMetricsCoordinator struct {
	collector   *LinuxMetricsCollector
	persistence LinuxMetricsPersistence
}

func NewLinuxMetricsCoordinator(
	collector *LinuxMetricsCollector,
	persistence LinuxMetricsPersistence,
) *LinuxMetricsCoordinator {
	return &LinuxMetricsCoordinator{
		collector:   collector,
		persistence: persistence,
	}
}

func (c *LinuxMetricsCoordinator) Probe(
	ctx context.Context,
	request LinuxMetricsProbeRequest,
) LinuxMetricsProbeResult {
	if request.OSType != "linux" {
		return LinuxMetricsProbeResult{}
	}

	if !request.CredentialBound {
		return LinuxMetricsProbeResult{
			MetricsError: "资产尚未绑定 SSH 凭证",
		}
	}

	if c == nil || c.collector == nil {
		return LinuxMetricsProbeResult{
			MetricsError: "Linux 指标采集器未初始化",
		}
	}

	metrics, err := c.collector.Collect(ctx, request.AssetID, request.Port)
	if err != nil {
		return LinuxMetricsProbeResult{
			MetricsError: sanitizeLinuxMetricsError(err),
		}
	}

	encoded, err := json.Marshal(metrics)
	if err != nil {
		return LinuxMetricsProbeResult{
			MetricsError: "指标序列化失败",
		}
	}

	if c.persistence == nil {
		return LinuxMetricsProbeResult{
			MetricsError: "指标持久化仓储未初始化",
		}
	}

	if err := c.persistence.SaveLinuxMetrics(
		ctx,
		request.AssetID,
		encoded,
		metrics.CollectedAt,
	); err != nil {
		return LinuxMetricsProbeResult{
			MetricsError: "指标持久化失败",
		}
	}

	collectedAt := metrics.CollectedAt

	return LinuxMetricsProbeResult{
		LinuxMetrics:       metrics,
		MetricsCollectedAt: &collectedAt,
	}
}

func sanitizeLinuxMetricsError(err error) string {
	if err == nil {
		return ""
	}

	switch {
	case errors.Is(err, ErrLinuxMetricsTimeout):
		return "SSH 指标采集超时"
	case errors.Is(err, ErrLinuxMetricsOutput):
		return "Linux 指标数据解析失败"
	case errors.Is(err, context.DeadlineExceeded):
		return "SSH 指标采集超时"
	default:
		return "SSH 指标采集失败"
	}
}

type NetworkCounters struct {
	RXBytes uint64
	TXBytes uint64
}

type NetworkRates struct {
	RXMbps float64
	TXMbps float64
}

func CalculateNetworkRate(
	before NetworkCounters,
	after NetworkCounters,
	elapsed time.Duration,
) NetworkRates {
	if elapsed <= 0 {
		return NetworkRates{}
	}

	rx := uint64(0)
	tx := uint64(0)

	if after.RXBytes >= before.RXBytes {
		rx = after.RXBytes - before.RXBytes
	}

	if after.TXBytes >= before.TXBytes {
		tx = after.TXBytes - before.TXBytes
	}

	seconds := elapsed.Seconds()

	return NetworkRates{
		RXMbps: float64(rx) * 8 / seconds / 1_000_000,
		TXMbps: float64(tx) * 8 / seconds / 1_000_000,
	}
}

func AggregateLinuxDisks(
	disks []LinuxDiskMetric,
) (totalGB float64, usedGB float64, usagePercent float64) {
	for _, disk := range disks {
		if disk.TotalGB <= 0 ||
			disk.UsedGB < 0 ||
			disk.UsedGB > disk.TotalGB {
			continue
		}

		totalGB += disk.TotalGB
		usedGB += disk.UsedGB
	}

	if totalGB > 0 {
		usagePercent = usedGB * 100 / totalGB
	}

	return
}

func IsLinuxSSHType(assetType string) bool {
	switch strings.ToLower(strings.TrimSpace(assetType)) {
	case "server", "cloud", "linux", "linux_ssh", "linux_server", "ssh":
		return true
	default:
		return false
	}
}

func LinuxMetricsCommand() string {
	return `sh -c 'set -u
LC_ALL=C
export LC_ALL

json_escape() {
    printf "%s" "$1" | awk "BEGIN{ORS=\"\"} {
        gsub(/\\\\/,\"\\\\\\\\\")
        gsub(/\"/,\"\\\\\\\"\")
        gsub(/\\t/,\"\\\\t\")
        gsub(/\\r/,\"\\\\r\")
        gsub(/\\n/,\"\\\\n\")
        printf \"%s\", \$0
    }"
}

read_uptime() {
    awk "{printf \"%.0f\", \$1}" /proc/uptime 2>/dev/null || echo 0
}

format_uptime() {
    seconds="$1"
    days=$((seconds / 86400))
    hours=$(((seconds % 86400) / 3600))
    minutes=$(((seconds % 3600) / 60))

    result=""

    if [ "$days" -gt 0 ]; then
        result="${days}天 "
    fi

    if [ "$hours" -gt 0 ]; then
        result="${result}${hours}小时 "
    fi

    result="${result}${minutes}分"

    printf "%s" "$result"
}

read_cpu() {
    awk "/^cpu / {
        idle=\$5+\$6
        total=0
        for(i=2;i<=NF;i++) total+=\$i
        printf \"%.0f %.0f\\n\", idle,total
        exit
    }" /proc/stat
}

read_net() {
    awk "
    NR>2 {
        iface=\$1
        gsub(/:/,\"\",iface)

        if (iface==\"lo\" || iface ~ /^veth/ || iface ~ /^docker/ || iface ~ /^br-/ || iface ~ /^virbr/ || iface ~ /^tun/ || iface ~ /^tap/ || iface ~ /^wg/ || iface ~ /^dummy/) next

        rx+=\$2
        tx+=\$10
    }
    END {
        printf \"%.0f %.0f\\n\",rx,tx
    }" /proc/net/dev
}

CPU1=$(read_cpu)
NET1=$(read_net)

UPTIME=$(read_uptime)

sleep 1

CPU2=$(read_cpu)
NET2=$(read_net)

CPU_IDLE1=$(printf "%s" "$CPU1" | awk "{print \$1}")
CPU_TOTAL1=$(printf "%s" "$CPU1" | awk "{print \$2}")

CPU_IDLE2=$(printf "%s" "$CPU2" | awk "{print \$1}")
CPU_TOTAL2=$(printf "%s" "$CPU2" | awk "{print \$2}")

CPU_USAGE=$(awk \
    -v i1="$CPU_IDLE1" \
    -v t1="$CPU_TOTAL1" \
    -v i2="$CPU_IDLE2" \
    -v t2="$CPU_TOTAL2" \
    "BEGIN {
        dt=t2-t1
        di=i2-i1
        if(dt<=0) print 0
        else {
            value=(dt-di)*100/dt
            if(value<0) value=0
            if(value>100) value=100
            printf \"%.2f\",value
        }
    }")

NET_RX1=$(printf "%s" "$NET1" | awk "{print \$1}")
NET_TX1=$(printf "%s" "$NET1" | awk "{print \$2}")

NET_RX2=$(printf "%s" "$NET2" | awk "{print \$1}")
NET_TX2=$(printf "%s" "$NET2" | awk "{print \$2}")

NET_RX_DIFF=$((NET_RX2 - NET_RX1))
NET_TX_DIFF=$((NET_TX2 - NET_TX1))

[ "$NET_RX_DIFF" -ge 0 ] || NET_RX_DIFF=0
[ "$NET_TX_DIFF" -ge 0 ] || NET_TX_DIFF=0

NET_RX_MBPS=$(awk -v n="$NET_RX_DIFF" \
    "BEGIN{printf \"%.3f\",n*8/1000000}")

NET_TX_MBPS=$(awk -v n="$NET_TX_DIFF" \
    "BEGIN{printf \"%.3f\",n*8/1000000}")

CPU_CORES=$(getconf _NPROCESSORS_ONLN 2>/dev/null || \
    awk "/^processor/ {n++} END{print n+0}" /proc/cpuinfo)

[ "${CPU_CORES:-0}" -gt 0 ] || CPU_CORES=1

LOADS=$(awk "{printf \"%.2f %.2f %.2f\", \$1,\$2,\$3}" /proc/loadavg)

LOAD1=$(printf "%s" "$LOADS" | awk "{print \$1}")
LOAD5=$(printf "%s" "$LOADS" | awk "{print \$2}")
LOAD15=$(printf "%s" "$LOADS" | awk "{print \$3}")

MEM=$(awk "
/^MemTotal:/ {total=\$2}
/^MemAvailable:/ {available=\$2}
END {
    if(total<=0) {
        print \"0 0 0\"
    } else {
        used=total-available
        if(used<0) used=0
        printf \"%.2f %.2f %.2f\",total/1024,used/1024,used*100/total
    }
}" /proc/meminfo)

MEM_TOTAL=$(printf "%s" "$MEM" | awk "{print \$1}")
MEM_USED=$(printf "%s" "$MEM" | awk "{print \$2}")
MEM_PERCENT=$(printf "%s" "$MEM" | awk "{print \$3}")

OS_PRETTY="Linux"

if [ -r /etc/os-release ]; then
    OS_PRETTY=$(sed -n "s/^PRETTY_NAME=//p" /etc/os-release | head -n 1)
    OS_PRETTY=$(printf "%s" "$OS_PRETTY" | sed "s/^\\\"//;s/\\\"$//")
fi

KERNEL=$(uname -r 2>/dev/null || echo unknown)

DISKS=$(df -Pk \
    -x tmpfs \
    -x devtmpfs \
    -x squashfs \
    -x overlay \
    -x proc \
    -x sysfs \
    -x devpts \
    2>/dev/null | awk "
NR>1 {
    mount=\$NF
    total=\$2
    used=\$3
    percent=\$5
    gsub(/%/,\"\",percent)

    if(total<=0) next

    totalGB=total/1048576
    usedGB=used/1048576

    if(count++) printf \",\"

    gsub(/\\\\/,\"\\\\\\\\\",mount)
    gsub(/\"/,\"\\\\\\\"\",mount)

    printf \"{\\\"mount\\\":\\\"%s\\\",\\\"total_gb\\\":%.3f,\\\"used_gb\\\":%.3f,\\\"usage_percent\\\":%.2f}\",
        mount,totalGB,usedGB,percent

    totalSum+=total
    usedSum+=used
}
END {
    printf \"\\n%.0f %.0f\",totalSum,usedSum
}")

DISK_JSON=$(printf "%s" "$DISKS" | sed -n "1p")
DISK_TOTAL_KB=$(printf "%s" "$DISKS" | tail -n 1 | awk "{print \$1}")
DISK_USED_KB=$(printf "%s" "$DISKS" | tail -n 1 | awk "{print \$2}")

DISK_TOTAL=$(awk -v n="${DISK_TOTAL_KB:-0}" \
    "BEGIN{printf \"%.3f\",n/1048576}")

DISK_USED=$(awk -v n="${DISK_USED_KB:-0}" \
    "BEGIN{printf \"%.3f\",n/1048576}")

DISK_PERCENT=$(awk -v t="${DISK_TOTAL_KB:-0}" \
    -v u="${DISK_USED_KB:-0}" \
    "BEGIN{if(t<=0) print 0; else printf \"%.2f\",u*100/t}")

UPTIME_HUMAN=$(format_uptime "$UPTIME")

OS_JSON=$(json_escape "$OS_PRETTY")
KERNEL_JSON=$(json_escape "$KERNEL")
UPTIME_JSON=$(json_escape "$UPTIME_HUMAN")

COLLECTED_AT=$(date -u "+%Y-%m-%dT%H:%M:%SZ")

printf "{"
printf "\"uptime_seconds\":%s," "$UPTIME"
printf "\"uptime_human\":\"%s\"," "$UPTIME_JSON"
printf "\"os_pretty\":\"%s\"," "$OS_JSON"
printf "\"kernel\":\"%s\"," "$KERNEL_JSON"
printf "\"cpu_cores\":%s," "$CPU_CORES"
printf "\"cpu_usage_percent\":%s," "$CPU_USAGE"
printf "\"load_1m\":%s," "$LOAD1"
printf "\"load_5m\":%s," "$LOAD5"
printf "\"load_15m\":%s," "$LOAD15"
printf "\"mem_total_mb\":%s," "$MEM_TOTAL"
printf "\"mem_used_mb\":%s," "$MEM_USED"
printf "\"mem_usage_percent\":%s," "$MEM_PERCENT"
printf "\"disk_total_gb\":%s," "$DISK_TOTAL"
printf "\"disk_used_gb\":%s," "$DISK_USED"
printf "\"disk_usage_percent\":%s," "$DISK_PERCENT"
printf "\"disks\":[%s]," "$DISK_JSON"
printf "\"net_rx_mbps\":%s," "$NET_RX_MBPS"
printf "\"net_tx_mbps\":%s," "$NET_TX_MBPS"
printf "\"net_rx_bytes_total\":%s," "$NET_RX2"
printf "\"net_tx_bytes_total\":%s," "$NET_TX2"
printf "\"collected_at\":\"%s\"" "$COLLECTED_AT"
printf "}\n"
'`
}
