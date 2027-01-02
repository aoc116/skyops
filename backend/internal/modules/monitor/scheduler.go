package monitor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Scheduler is a single-instance, single-active-sweep coordinator. The two
// target kinds have independent completion-based deadlines but share one pool.
type Scheduler struct {
	store      ScheduleStore
	assetProbe ProbeFunc
	relayProbe ProbeFunc
	log        *slog.Logger

	mu               sync.Mutex
	updateMu         sync.Mutex
	wg               sync.WaitGroup
	started          bool
	closed           bool
	ctx              context.Context
	cancel           context.CancelFunc
	wake             chan struct{}
	settings         SettingsInput
	lastAssetAttempt time.Time
	lastRelayAttempt time.Time
	active           RuntimeStatus
	activeCancel     context.CancelFunc
}

func NewScheduler(store ScheduleStore, assets, relays ProbeFunc, logger *slog.Logger) (*Scheduler, error) {
	if store == nil || assets == nil || relays == nil {
		return nil, errors.New("monitor store and both probes are required")
	}
	return &Scheduler{
		store: store, assetProbe: assets, relayProbe: relays, log: logger,
		wake: make(chan struct{}, 1),
	}, nil
}

func (s *Scheduler) Start(parent context.Context) error {
	if parent == nil {
		return errors.New("monitor parent context is required")
	}
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	cfg, err := s.store.GetSettings(parent)
	if err != nil {
		return err
	}
	if err := cfg.SettingsInput.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.closed {
		return ErrAlreadyStarted
	}
	if err := parent.Err(); err != nil {
		return err
	}
	s.ctx, s.cancel = context.WithCancel(parent)
	s.started = true
	s.settings = cfg.SettingsInput
	now := time.Now()
	if cfg.LastAssetSweepAt != nil {
		s.lastAssetAttempt = boundedTime(*cfg.LastAssetSweepAt, now)
	}
	if cfg.LastRelaySweepAt != nil {
		s.lastRelayAttempt = boundedTime(*cfg.LastRelaySweepAt, now)
	}
	s.wg.Add(1)
	go s.loop()
	return nil
}

func boundedTime(t, now time.Time) time.Time {
	if t.After(now) {
		return now
	}
	return t
}

// Close stops new work, cancels the active probes and waits for the coordinator
// and every worker. Safe to call repeatedly or concurrently.
func (s *Scheduler) Close() {
	s.mu.Lock()
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.signal()
	s.wg.Wait()
}

func (s *Scheduler) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) Status() RuntimeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copyStatus(s.active)
}

func copyStatus(out RuntimeStatus) RuntimeStatus {
	if out.StartedAt != nil {
		at := *out.StartedAt
		out.StartedAt = &at
	}
	return out
}

func (s *Scheduler) Settings(ctx context.Context) (Settings, error) {
	return s.store.GetSettings(ctx)
}

// Update serializes persistence and in-memory application. Thresholds are read
// from the persisted row by every overview. New concurrency applies to the next
// sweep; disabling also cancels a currently running automatic sweep.
func (s *Scheduler) Update(ctx context.Context, cfg SettingsInput) (Settings, error) {
	if err := cfg.Validate(); err != nil {
		return Settings{}, err
	}
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	s.mu.Lock()
	running := s.started && s.ctx.Err() == nil
	s.mu.Unlock()
	if !running {
		return Settings{}, ErrNotRunning
	}
	persisted, err := s.store.UpdateSettings(ctx, cfg)
	if err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	s.settings = persisted.SettingsInput
	if !cfg.Enabled && s.active.Running && !s.active.Manual && s.activeCancel != nil {
		s.activeCancel()
	}
	s.mu.Unlock()
	s.signal()
	return persisted, nil
}

// Trigger accepts one manual full sweep and returns immediately. A disabled
// schedule still permits an explicit authorized manual sweep. No queue is kept.
func (s *Scheduler) Trigger() (RuntimeStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started || s.ctx.Err() != nil {
		return RuntimeStatus{}, ErrNotRunning
	}
	if s.active.Running {
		return copyStatus(s.active), ErrBusy
	}
	s.beginLocked(true, true, true)
	return copyStatus(s.active), nil
}

func (s *Scheduler) nextLocked(now time.Time) (time.Time, time.Time, bool) {
	if !s.settings.Enabled || s.active.Running || s.ctx.Err() != nil {
		return time.Time{}, time.Time{}, false
	}
	a := s.lastAssetAttempt.Add(time.Duration(s.settings.AssetProbeIntervalSec) * time.Second)
	r := s.lastRelayAttempt.Add(time.Duration(s.settings.RelayProbeIntervalSec) * time.Second)
	if s.lastAssetAttempt.IsZero() {
		a = now
	}
	if s.lastRelayAttempt.IsZero() {
		r = now
	}
	return a, r, true
}

func (s *Scheduler) loop() {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		now := time.Now()
		a, r, scheduled := s.nextLocked(now)
		if scheduled && (!a.After(now) || !r.After(now)) {
			s.beginLocked(false, !a.After(now), !r.After(now))
			s.mu.Unlock()
			continue
		}
		s.mu.Unlock()
		var timer *time.Timer
		var tick <-chan time.Time
		if scheduled {
			next := a
			if r.Before(next) {
				next = r
			}
			timer = time.NewTimer(time.Until(next))
			tick = timer.C
		}
		select {
		case <-s.ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.wake:
		case <-tick:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

// Caller holds mu; Add happens before Close can begin waiting.
func (s *Scheduler) beginLocked(manual, assets, relays bool) {
	ctx, cancel := context.WithCancel(s.ctx)
	now := time.Now().UTC()
	s.active = RuntimeStatus{Running: true, Manual: manual, Assets: assets, Relays: relays, StartedAt: &now}
	s.activeCancel = cancel
	limit := s.settings.MaxConcurrency
	s.wg.Add(1)
	go s.run(ctx, cancel, assets, relays, limit)
}

func interleave(a, r []Target) []Target {
	result := make([]Target, 0, len(a)+len(r))
	for i := 0; i < len(a) || i < len(r); i++ {
		if i < len(a) {
			result = append(result, a[i])
		}
		if i < len(r) {
			result = append(result, r[i])
		}
	}
	return result
}

func (s *Scheduler) run(ctx context.Context, cancel context.CancelFunc, assets, relays bool, limit int) {
	defer s.wg.Done()
	defer cancel()
	defer func() {
		s.mu.Lock()
		now := time.Now().UTC()
		// Even failed inventory reads are rate limited to avoid a retry storm.
		if assets {
			s.lastAssetAttempt = now
		}
		if relays {
			s.lastRelayAttempt = now
		}
		s.active.Running = false
		s.activeCancel = nil
		s.mu.Unlock()
		s.signal()
	}()

	var at, rt []Target
	var aerr, rerr error
	if assets {
		at, aerr = s.store.ListTargets(ctx, AssetKind)
		if aerr != nil {
			at = nil
			s.warn("asset inventory read failed")
		}
	}
	if relays && ctx.Err() == nil {
		rt, rerr = s.store.ListTargets(ctx, RelayKind)
		if rerr != nil {
			rt = nil
			s.warn("relay inventory read failed")
		}
	}
	if ctx.Err() != nil {
		return
	}
	all := interleave(at, rt)
	s.mu.Lock()
	s.active.Total = len(all)
	if aerr != nil {
		s.active.Failed++
	}
	if rerr != nil {
		s.active.Failed++
	}
	s.mu.Unlock()

	// Only limit workers are created, rather than one goroutine per asset.
	jobs := make(chan Target)
	var workers sync.WaitGroup
	var outcomeMu sync.Mutex
	aSaveFailed, rSaveFailed := false, false
	if limit > len(all) {
		limit = len(all)
	}
	for i := 0; i < limit; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case target, ok := <-jobs:
					if !ok || ctx.Err() != nil {
						return
					}
					out, probeErr := s.probe(ctx, target)
					saveErr := false
					if ctx.Err() == nil {
						if err := s.store.SaveProbe(ctx, target, out); err != nil {
							saveErr = true
							s.warn("monitor outcome persistence failed")
						}
					} else {
						saveErr = true
					}
					if saveErr {
						outcomeMu.Lock()
						if target.Kind == AssetKind {
							aSaveFailed = true
						} else {
							rSaveFailed = true
						}
						outcomeMu.Unlock()
					}
					s.mu.Lock()
					s.active.Done++
					if probeErr || saveErr {
						s.active.Failed++
					}
					s.mu.Unlock()
				}
			}
		}()
	}
dispatch:
	for _, target := range all {
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- target:
		}
	}
	close(jobs)
	workers.Wait()
	if ctx.Err() != nil {
		return
	}

	now := time.Now().UTC()
	if assets && aerr == nil && !aSaveFailed {
		if err := s.store.MarkSweep(ctx, AssetKind, now); err != nil {
			s.incrementFailure()
			s.warn("asset sweep timestamp update failed")
		}
	}
	if relays && rerr == nil && !rSaveFailed {
		if err := s.store.MarkSweep(ctx, RelayKind, now); err != nil {
			s.incrementFailure()
			s.warn("relay sweep timestamp update failed")
		}
	}
}

func (s *Scheduler) probe(parent context.Context, t Target) (out Outcome, failed bool) {
	ctx, cancel := context.WithTimeout(parent, ProbeTimeout)
	defer cancel()
	defer func() {
		// A provider fault must not crash the main control plane.
		if recover() != nil {
			out = NormalizeOutcome(Outcome{State: Unknown, ProbeError: true}, time.Now())
			failed = true
			s.warn("monitor probe panic")
		}
	}()
	fn := s.assetProbe
	if t.Kind == RelayKind {
		fn = s.relayProbe
	}
	result, err := fn(ctx, t)
	// A network failure reported explicitly as Offline is a successful probe.
	// Errors from authorization, invalid configuration or cancellation are not
	// silently turned into offline alerts.
	if err != nil || ctx.Err() != nil {
		result = Outcome{State: Unknown, ProbeError: true}
	}
	if s.log != nil && t.Kind == AssetKind && t.Platform == Linux && result.MetricsError != "" {
		s.log.WarnContext(ctx, "Linux 指标采集失败", "asset_id", t.ID, "metrics_error", result.MetricsError)
	}
	out = NormalizeOutcome(result, time.Now())
	return out, out.ProbeError
}

func (s *Scheduler) incrementFailure() {
	s.mu.Lock()
	s.active.Failed++
	s.mu.Unlock()
}

func (s *Scheduler) warn(message string) {
	if s.log != nil {
		s.log.Warn(message)
	}
}
