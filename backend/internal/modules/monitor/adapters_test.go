package monitor

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
)

type assetProbeFake struct {
	mode       string
	metricsErr string
}

func (f *assetProbeFake) TestConnection(_ context.Context, _ int64, mode string) (*assetmodule.TestResponse, error) {
	f.mode = mode
	return &assetmodule.TestResponse{Success: true, LatencyMS: 42, MetricsError: f.metricsErr}, nil
}

func TestAssetAdapterMode(t *testing.T) {
	fake := &assetProbeFake{}
	probe := AssetProbe(fake)
	for _, item := range []struct {
		platform Platform
		mode     string
	}{{Linux, "tcp"}, {Windows, "tcp"}, {Other, ""}} {
		out, err := probe(context.Background(), Target{ID: 1, Kind: AssetKind, Platform: item.platform})
		if err != nil || fake.mode != item.mode || out.State != Online || out.LatencyMS == nil || *out.LatencyMS != 42 {
			t.Fatal("existing Batch 11 asset probe was not preserved")
		}
	}
}

type relayReaderFake struct{ row RelaySnapshot }

func (f *relayReaderFake) ReadNativeRelay(context.Context, int64) (RelaySnapshot, error) {
	return f.row, nil
}

func TestRelayProbeDoesNotInventOffline(t *testing.T) {
	now := time.Now().UTC()
	before := now.Add(-time.Minute)
	reader := &relayReaderFake{row: RelaySnapshot{State: Online, CheckedAt: &before}}
	probe := RelayProbe(reader, func(context.Context, int64) error { return errors.New("TLS validation or authorization failed") })
	if _, err := probe(context.Background(), Target{ID: 1, Kind: RelayKind}); err == nil {
		t.Fatal("unchanged native state was accepted as new result")
	}
	probe = RelayProbe(reader, func(context.Context, int64) error {
		at := time.Now().UTC()
		reader.row = RelaySnapshot{State: Offline, CheckedAt: &at}
		return errors.New("network failure persisted by native relay probe")
	})
	result, err := probe(context.Background(), Target{ID: 1, Kind: RelayKind})
	if err != nil || result.State != Offline {
		t.Fatal("fresh persisted offline result not recognized")
	}
}

func TestMetricsErrorKeepsNetworkOnline(t *testing.T) {
	for _, tc := range []struct {
		platform  Platform
		raw, want string
	}{
		{Linux, "SSH 指标采集超时", "SSH 指标采集超时"},
		{Linux, "资产尚未绑定 SSH 凭证", "资产尚未绑定 SSH 凭证"},
		{Linux, "password=PRIVATE", "SSH 指标采集失败"},
		{Linux, "", ""}, {Windows, "SSH 指标采集超时", ""}, {Other, "SSH 指标采集超时", ""},
	} {
		fake := &assetProbeFake{metricsErr: tc.raw}
		var log bytes.Buffer
		probe := AssetProbe(fake)
		s, err := NewScheduler(newFake(true), probe, probe, slog.New(slog.NewJSONHandler(&log, nil)))
		if err != nil {
			t.Fatal(err)
		}
		out, failed := s.probe(context.Background(), Target{ID: 24, Kind: AssetKind, Platform: tc.platform})
		if failed || out.ProbeError || out.State != Online || out.LatencyMS == nil || *out.LatencyMS != 42 || out.MetricsError != tc.want {
			t.Fatalf("unexpected outcome %+v", out)
		}
		if strings.Contains(log.String(), "PRIVATE") || (tc.want == "" && log.Len() != 0) || (tc.want != "" && (!strings.Contains(log.String(), tc.want) || !strings.Contains(log.String(), `"asset_id":24`))) {
			t.Fatalf("bad diagnostic: %s", log.String())
		}
	}
}
