package monitor

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeScheduleStore struct {
	mu       sync.Mutex
	settings Settings
	targets  map[Kind][]Target
	saved    map[Kind][]Outcome
	sweeps   map[Kind]int
}

func newFake(enabled bool) *fakeScheduleStore {
	cfg := DefaultSettings()
	cfg.Enabled = enabled
	return &fakeScheduleStore{
		settings: Settings{SettingsInput: cfg}, targets: map[Kind][]Target{},
		saved: map[Kind][]Outcome{}, sweeps: map[Kind]int{},
	}
}
func (f *fakeScheduleStore) GetSettings(ctx context.Context) (Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings, ctx.Err()
}
func (f *fakeScheduleStore) UpdateSettings(ctx context.Context, c SettingsInput) (Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	f.settings.SettingsInput = c
	return f.settings, nil
}
func (f *fakeScheduleStore) ListTargets(ctx context.Context, k Kind) ([]Target, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Target(nil), f.targets[k]...), ctx.Err()
}
func (f *fakeScheduleStore) SaveProbe(ctx context.Context, t Target, o Outcome) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	f.saved[t.Kind] = append(f.saved[t.Kind], o)
	return nil
}
func (f *fakeScheduleStore) MarkSweep(ctx context.Context, k Kind, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	f.sweeps[k]++
	if k == AssetKind {
		f.settings.LastAssetSweepAt = &at
	} else {
		f.settings.LastRelaySweepAt = &at
	}
	return nil
}
func (f *fakeScheduleStore) sweepCount(k Kind) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sweeps[k]
}

func eventually(t *testing.T, p func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !p() {
		if time.Now().After(deadline) {
			t.Fatal("condition did not become true before timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
func testStart(t *testing.T, store ScheduleStore, a, r ProbeFunc) *Scheduler {
	t.Helper()
	s, err := NewScheduler(store, a, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestManualSweepBoundedAcrossKindsAndNoReentry(t *testing.T) {
	f := newFake(false)
	f.settings.MaxConcurrency = 3
	for i := int64(1); i <= 12; i++ {
		f.targets[AssetKind] = append(f.targets[AssetKind], Target{ID: i, Kind: AssetKind, Platform: Linux})
		f.targets[RelayKind] = append(f.targets[RelayKind], Target{ID: i, Kind: RelayKind})
	}
	var active, peak atomic.Int32
	gate := make(chan struct{})
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for {
			previous := peak.Load()
			if n <= previous || peak.CompareAndSwap(previous, n) {
				break
			}
		}
		select {
		case <-gate:
			return Outcome{State: Online}, nil
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
	}
	s := testStart(t, f, probe, probe)
	if status, err := s.Trigger(); err != nil || !status.Running || !status.Manual {
		t.Fatalf("trigger: %v", err)
	}
	eventually(t, func() bool { return active.Load() == 3 })
	for i := 0; i < 20; i++ {
		if _, err := s.Trigger(); !errors.Is(err, ErrBusy) {
			t.Fatalf("expected busy, got %v", err)
		}
	}
	close(gate)
	eventually(t, func() bool { return !s.Status().Running })
	if peak.Load() > 3 || active.Load() != 0 {
		t.Fatal("global worker limit or worker cleanup violated")
	}
	if s.Status().Done != 24 || s.Status().Total != 24 {
		t.Fatalf("incomplete status: %+v", s.Status())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.saved[AssetKind]) != 12 || len(f.saved[RelayKind]) != 12 ||
		f.sweeps[AssetKind] != 1 || f.sweeps[RelayKind] != 1 {
		t.Fatal("not all targets were saved")
	}
}

func TestCloseCancelsActiveProbesAndRejectsFurtherWork(t *testing.T) {
	f := newFake(false)
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}}
	f.targets[RelayKind] = []Target{{ID: 1, Kind: RelayKind}}
	var active atomic.Int32
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		active.Add(1)
		defer active.Add(-1)
		<-ctx.Done()
		return Outcome{}, ctx.Err()
	}
	s := testStart(t, f, probe, probe)
	if _, err := s.Trigger(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return active.Load() == 2 })
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler Close did not return")
	}
	if active.Load() != 0 || s.Status().Running {
		t.Fatal("worker remained after Close")
	}
	if _, err := s.Trigger(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("trigger after Close: %v", err)
	}
	if f.sweepCount(AssetKind) != 0 || f.sweepCount(RelayKind) != 0 {
		t.Fatal("canceled sweep was marked complete")
	}
}

func TestIndependentDeadlinesAndDynamicInterval(t *testing.T) {
	f := newFake(true)
	now := time.Now()
	oldAsset := now.Add(-10 * time.Minute)
	recentRelay := now.Add(-25 * time.Second)
	f.settings.LastAssetSweepAt = &oldAsset
	f.settings.LastRelaySweepAt = &recentRelay
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}}
	f.targets[RelayKind] = []Target{{ID: 1, Kind: RelayKind}}
	probe := func(context.Context, Target) (Outcome, error) { return Outcome{State: Online}, nil }
	s := testStart(t, f, probe, probe)
	eventually(t, func() bool { return f.sweepCount(AssetKind) == 1 && !s.Status().Running })
	if f.sweepCount(RelayKind) != 0 {
		t.Fatal("relay incorrectly ran on asset deadline")
	}
	saved, err := f.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg := saved.SettingsInput
	cfg.RelayProbeIntervalSec = 15
	if _, err := s.Update(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return f.sweepCount(RelayKind) == 1 && !s.Status().Running })
	if f.sweepCount(AssetKind) != 1 {
		t.Fatal("asset ran again before own interval")
	}
}

func TestDisableCancelsAutomaticButManualRemainsAvailable(t *testing.T) {
	f := newFake(true)
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}}
	f.targets[RelayKind] = []Target{{ID: 1, Kind: RelayKind}}
	var active atomic.Int32
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		active.Add(1)
		defer active.Add(-1)
		<-ctx.Done()
		return Outcome{}, ctx.Err()
	}
	s := testStart(t, f, probe, probe)
	eventually(t, func() bool { return active.Load() == 2 })
	cfg := DefaultSettings()
	cfg.Enabled = false
	if _, err := s.Update(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return !s.Status().Running && active.Load() == 0 })
	if f.sweepCount(AssetKind) != 0 {
		t.Fatal("canceled poll was marked complete")
	}
	if _, err := s.Trigger(); err != nil {
		t.Fatalf("disabled schedule must permit manual sweep: %v", err)
	}
	eventually(t, func() bool { return active.Load() == 2 })
	s.Close()
}

func TestProbeErrorsAndOfflineDiffer(t *testing.T) {
	f := newFake(false)
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}, {ID: 2, Kind: AssetKind}, {ID: 3, Kind: AssetKind}}
	asset := func(_ context.Context, t Target) (Outcome, error) {
		switch t.ID {
		case 1:
			return Outcome{}, errors.New("invalid target")
		case 2:
			return Outcome{State: Offline}, nil
		default:
			panic("provider crashed")
		}
	}
	relay := func(context.Context, Target) (Outcome, error) { return Outcome{State: Online}, nil }
	s := testStart(t, f, asset, relay)
	if _, err := s.Trigger(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return !s.Status().Running })
	f.mu.Lock()
	defer f.mu.Unlock()
	offline, unknown := 0, 0
	for _, result := range f.saved[AssetKind] {
		if result.State == Offline && !result.ProbeError {
			offline++
		}
		if result.State == Unknown && result.ProbeError {
			unknown++
		}
	}
	if offline != 1 || unknown != 2 {
		t.Fatal("network offline, errors and panic not classified correctly")
	}
}

func TestSettingsValidation(t *testing.T) {
	if err := DefaultSettings().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*SettingsInput){
		func(c *SettingsInput) { c.MaxConcurrency = 0 },
		func(c *SettingsInput) { c.MaxConcurrency = 33 },
		func(c *SettingsInput) { c.AssetProbeIntervalSec = 1 },
		func(c *SettingsInput) { c.RelayProbeIntervalSec = 86401 },
		func(c *SettingsInput) { c.DiskAlertThreshold = 101 },
		func(c *SettingsInput) { c.LoadAlertMultiplier = 0 },
		func(c *SettingsInput) { c.RelayLatencyAlertMS = -1 },
	} {
		c := DefaultSettings()
		modify(&c)
		if !errors.Is(c.Validate(), ErrInvalidSettings) {
			t.Fatal("invalid settings accepted")
		}
	}
}

func TestCloseBeforeStart(t *testing.T) {
	f := newFake(false)
	p := func(context.Context, Target) (Outcome, error) { return Outcome{State: Online}, nil }
	s, err := NewScheduler(f, p, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := s.Start(context.Background()); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatal("closed scheduler restarted")
	}
}

func TestUpdatedConcurrencyAppliesToNextSweep(t *testing.T) {
	f := newFake(false)
	f.settings.MaxConcurrency = 1
	for i := int64(1); i <= 8; i++ {
		f.targets[AssetKind] = append(f.targets[AssetKind], Target{ID: i, Kind: AssetKind})
	}
	var active atomic.Int32
	var phase atomic.Int32
	first, second := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		active.Add(1)
		defer active.Add(-1)
		gate := first
		if phase.Load() == 1 {
			gate = second
		}
		select {
		case <-gate:
			return Outcome{State: Online}, nil
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
	}
	s := testStart(t, f, probe, probe)
	if _, err := s.Trigger(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return active.Load() == 1 })
	cfg := DefaultSettings()
	cfg.Enabled = false
	cfg.MaxConcurrency = 4
	if _, err := s.Update(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if active.Load() != 1 {
		t.Fatal("running sweep changed its concurrency")
	}
	close(first)
	eventually(t, func() bool { return !s.Status().Running })
	phase.Store(1)
	if _, err := s.Trigger(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return active.Load() == 4 })
	close(second)
	eventually(t, func() bool { return !s.Status().Running })
}

func TestParentContextCancellation(t *testing.T) {
	f := newFake(true)
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}}
	var active atomic.Int32
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		active.Add(1)
		defer active.Add(-1)
		<-ctx.Done()
		return Outcome{}, ctx.Err()
	}
	s, err := NewScheduler(f, probe, probe, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(s.Close)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return active.Load() == 1 })
	cancel()
	eventually(t, func() bool { return active.Load() == 0 && !s.Status().Running })
	if _, err := s.Trigger(); !errors.Is(err, ErrNotRunning) {
		t.Fatal("parent-canceled scheduler accepted work")
	}
}
