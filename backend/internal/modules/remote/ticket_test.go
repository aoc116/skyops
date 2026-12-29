package remote

import (
	"errors"
	"testing"
	"time"
)

func TestTicketIssueAndConsume(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	raw, ticket, err := manager.Issue(
		1,
		1001,
		24,
		80,
	)

	if err != nil {
		t.Fatal(err)
	}

	if raw == "" {
		t.Fatal("ticket must not be empty")
	}

	if ticket.UserID != 1 {
		t.Fatal("unexpected user ID")
	}

	if ticket.AssetID != 1001 {
		t.Fatal("unexpected asset ID")
	}

	consumed, err := manager.Consume(raw)
	if err != nil {
		t.Fatal(err)
	}

	if consumed.ID != ticket.ID {
		t.Fatal("ticket ID mismatch")
	}
}

func TestTicketCannotBeReplayed(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	raw, _, err := manager.Issue(
		1,
		1001,
		24,
		80,
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := manager.Consume(raw); err != nil {
		t.Fatal(err)
	}

	_, err = manager.Consume(raw)

	if !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("expected invalid ticket, got %v", err)
	}
}

func TestTicketExpired(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	now := time.Now()

	manager.now = func() time.Time {
		return now
	}

	raw, _, err := manager.Issue(
		1,
		1001,
		24,
		80,
	)

	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(31 * time.Second)

	_, err = manager.Consume(raw)

	if !errors.Is(err, ErrTicketExpired) {
		t.Fatalf("expected expired ticket, got %v", err)
	}
}

func TestTicketCapacity(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		1,
	)

	_, _, err := manager.Issue(1, 1001, 24, 80)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = manager.Issue(1, 1002, 24, 80)

	if !errors.Is(err, ErrTicketCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}
}

func TestTicketConcurrentConsume(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	raw, _, err := manager.Issue(1, 1001, 24, 80)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 20

	results := make(chan bool, workers)

	for i := 0; i < workers; i++ {
		go func() {
			_, err := manager.Consume(raw)
			results <- err == nil
		}()
	}

	successCount := 0

	for i := 0; i < workers; i++ {
		if <-results {
			successCount++
		}
	}

	if successCount != 1 {
		t.Fatalf(
			"expected exactly one successful consume, got %d",
			successCount,
		)
	}
}

func TestTicketRejectInvalidDimensions(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	_, _, err := manager.Issue(1, 1001, 0, 80)

	if err == nil {
		t.Fatal("invalid terminal dimensions must be rejected")
	}
}

func TestTicketCleanup(t *testing.T) {
	manager := NewTicketManager(
		30*time.Second,
		100,
	)

	now := time.Now()

	manager.now = func() time.Time {
		return now
	}

	_, _, err := manager.Issue(1, 1001, 24, 80)
	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(31 * time.Second)

	manager.Cleanup()

	manager.mu.Lock()
	count := len(manager.tickets)
	manager.mu.Unlock()

	if count != 0 {
		t.Fatalf("expected empty ticket store, got %d", count)
	}
}
