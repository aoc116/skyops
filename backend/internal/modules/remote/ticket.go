package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	ErrTicketInvalid  = errors.New("invalid terminal ticket")
	ErrTicketExpired  = errors.New("terminal ticket expired")
	ErrTicketConsumed = errors.New("terminal ticket already consumed")
	ErrTicketCapacity = errors.New("terminal ticket capacity reached")
)

type TerminalTicket struct {
	ID        uuid.UUID
	UserID    int64
	AssetID   int64
	Rows      int
	Cols      int
	ExpiresAt time.Time
}

type ticketEntry struct {
	Ticket TerminalTicket
	Hash   string
}

type TicketManager struct {
	mu sync.Mutex

	tickets map[string]ticketEntry

	ttl      time.Duration
	maxItems int

	now func() time.Time
}

func NewTicketManager(
	ttl time.Duration,
	maxItems int,
) *TicketManager {
	if ttl <= 0 || ttl > 2*time.Minute {
		ttl = 30 * time.Second
	}

	if maxItems <= 0 {
		maxItems = 10000
	}

	return &TicketManager{
		tickets:  make(map[string]ticketEntry),
		ttl:      ttl,
		maxItems: maxItems,
		now:      time.Now,
	}
}

func (m *TicketManager) Issue(
	userID int64,
	assetID int64,
	rows int,
	cols int,
) (string, TerminalTicket, error) {
	if userID <= 0 || assetID <= 0 {
		return "", TerminalTicket{}, ErrTicketInvalid
	}

	if rows < 1 || rows > 500 || cols < 1 || cols > 1000 {
		return "", TerminalTicket{}, ErrTicketInvalid
	}

	random := make([]byte, 32)

	if _, err := rand.Read(random); err != nil {
		return "", TerminalTicket{}, err
	}

	raw := base64.RawURLEncoding.EncodeToString(random)
	hash := hashTicket(raw)

	now := m.now()

	ticket := TerminalTicket{
		ID:        uuid.New(),
		UserID:    userID,
		AssetID:   assetID,
		Rows:      rows,
		Cols:      cols,
		ExpiresAt: now.Add(m.ttl),
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked(now)

	if len(m.tickets) >= m.maxItems {
		return "", TerminalTicket{}, ErrTicketCapacity
	}

	m.tickets[hash] = ticketEntry{
		Ticket: ticket,
		Hash:   hash,
	}

	return raw, ticket, nil
}

func (m *TicketManager) Consume(
	raw string,
) (TerminalTicket, error) {
	if raw == "" || len(raw) > 128 {
		return TerminalTicket{}, ErrTicketInvalid
	}

	hash := hashTicket(raw)

	m.mu.Lock()
	defer m.mu.Unlock()

	entry, exists := m.tickets[hash]
	if !exists {
		return TerminalTicket{}, ErrTicketInvalid
	}

	delete(m.tickets, hash)

	now := m.now()

	if !entry.Ticket.ExpiresAt.After(now) {
		return TerminalTicket{}, ErrTicketExpired
	}

	return entry.Ticket, nil
}

func (m *TicketManager) Cleanup() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked(m.now())
}

func (m *TicketManager) cleanupLocked(now time.Time) {
	for hash, entry := range m.tickets {
		if !entry.Ticket.ExpiresAt.After(now) {
			delete(m.tickets, hash)
		}
	}
}

func (m *TicketManager) RunCleanup(
	stop <-chan struct{},
	interval time.Duration,
) {
	if interval <= 0 {
		interval = 10 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return

		case <-ticker.C:
			m.Cleanup()
		}
	}
}

func hashTicket(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
