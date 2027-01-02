package monitor

import (
	"context"
	"errors"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
)

// The exact Batch 3 TestConnection signature was present in backend_context.zip.
// Batch 11 must retain its Linux-only metrics implementation behind this method.
type AssetProber interface {
	TestConnection(context.Context, int64, string) (*assets.TestResponse, error)
}

func AssetProbe(service AssetProber) ProbeFunc {
	return func(ctx context.Context, target Target) (Outcome, error) {
		mode := ""
		// Windows never uses HTTP or metrics probes; Linux uses its existing
		// TCP + best-effort SSH collector. Other assets retain configured mode.
		if target.Platform == Windows || target.Platform == Linux {
			mode = "tcp"
		}
		result, err := service.TestConnection(ctx, target.ID, mode)
		if err != nil {
			return Outcome{}, err
		}
		if result == nil {
			return Outcome{}, errors.New("asset probe returned no result")
		}
		if !result.Success {
			return Outcome{State: Offline}, nil
		}
		rtt := result.LatencyMS
		out := Outcome{State: Online, LatencyMS: &rtt}
		if target.Platform == Linux {
			// TestConnection returns sanitized diagnostics. Never forward
			// arbitrary SSH output from an alternative prober to the log.
			switch result.MetricsError {
			case "":
			case "资产尚未绑定 SSH 凭证", "Linux 指标采集器未初始化", "Linux 指标采集服务未初始化", "指标序列化失败", "指标持久化仓储未初始化", "指标持久化失败", "SSH 指标采集超时", "Linux 指标数据解析失败", "SSH 指标采集失败":
				out.MetricsError = result.MetricsError
			default:
				out.MetricsError = "SSH 指标采集失败"
			}
		}
		return out, nil
	}
}

type NativeRelayReader interface {
	ReadNativeRelay(context.Context, int64) (RelaySnapshot, error)
}

// RelayProbe invokes the actual Batch 9 TCP/TLS probe, which owns target
// validation, TLS verification and persistence. No dialling is reimplemented
// here, so private-address policy and TLS identity rules remain intact.
func RelayProbe(reader NativeRelayReader, invoke func(context.Context, int64) error) ProbeFunc {
	return func(ctx context.Context, target Target) (Outcome, error) {
		before, err := reader.ReadNativeRelay(ctx, target.ID)
		if err != nil {
			return Outcome{}, err
		}
		started := time.Now().UTC()
		probeErr := invoke(ctx, target.ID)
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		after, err := reader.ReadNativeRelay(ctx, target.ID)
		if err != nil {
			return Outcome{}, err
		}
		if probeErr != nil {
			// An error alone is not proof of offline. Accept only a fresh
			// persisted network result produced during this probe.
			if after.CheckedAt == nil || after.CheckedAt.Before(started.Add(-time.Second)) ||
				(before.CheckedAt != nil && !after.CheckedAt.After(*before.CheckedAt)) ||
				after.State != Offline {
				return Outcome{}, probeErr
			}
		}
		if after.State != Online && after.State != Offline {
			return Outcome{}, errors.New("relay probe did not persist a recognized network state")
		}
		if after.CheckedAt != nil && before.CheckedAt != nil && !after.CheckedAt.After(*before.CheckedAt) {
			return Outcome{}, errors.New("relay probe result was not refreshed")
		}
		return Outcome{State: after.State, LatencyMS: after.LatencyMS}, nil
	}
}
