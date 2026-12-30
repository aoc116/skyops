package monitor

import (
	"context"
	"errors"
	"testing"
	"time"

	assetmodule "github.com/aoc116/xiagaoxiagmu/backend/internal/modules/assets"
)

type assetProbeFake struct{ mode string }

func (f *assetProbeFake) TestConnection(_ context.Context, _ int64, mode string) (*assetmodule.TestResponse, error) {
	f.mode = mode
	return &assetmodule.TestResponse{Success: true, LatencyMS: 42}, nil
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
