package security

import (
	"strconv"
	"sync"
	"time"
)

// One guard per server, shared across password changes and all credential IDs.
// Reserve the attempt before Argon2 so parallel requests cannot race the lock.
type SecondaryGuard struct {
	mu      sync.Mutex
	limiter *RateLimiter
	users   map[int64]secondaryAttempts
}
type secondaryAttempts struct {
	busy     bool
	failures int
	until    time.Time
}

func NewSecondaryGuard() *SecondaryGuard {
	return &SecondaryGuard{limiter: NewRateLimiter(time.Minute, 10), users: make(map[int64]secondaryAttempts)}
}

// Begin returns nil when throttled. The caller must finish exactly once.
func (g *SecondaryGuard) Begin(id int64) func(bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.users[id]
	if a.busy || time.Now().Before(a.until) || !g.limiter.Allow(strconv.FormatInt(id, 10)) {
		return nil
	}
	a.busy = true
	g.users[id] = a
	return func(valid bool) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if valid {
			delete(g.users, id)
			return
		}
		a.busy = false
		a.failures++
		a.until = time.Now().Add(LoginBackoff(a.failures))
		g.users[id] = a
	}
}
