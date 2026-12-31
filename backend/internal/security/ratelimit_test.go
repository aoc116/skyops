package security

import (
	"testing"
	"time"
)

func TestRateLimiterBlocksBurst(t *testing.T) {
	limiter := NewRateLimiter(time.Minute, 2)
	if !limiter.Allow("ip:1") || !limiter.Allow("ip:1") {
		t.Fatal("first attempts should pass")
	}
	if limiter.Allow("ip:1") {
		t.Fatal("third attempt in window must fail")
	}
}

func TestLoginBackoff(t *testing.T) {
	if LoginBackoff(4) != 0 {
		t.Fatal("no lockout before 5 failures")
	}
	if LoginBackoff(5) != 15*time.Second {
		t.Fatal("first lockout should be 15s")
	}
}
