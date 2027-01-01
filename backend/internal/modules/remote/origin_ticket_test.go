package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestCheckWebSocketOriginRejectsMissingAndForeign(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://mgmt.example/ws/rdp", nil)
	req.Host = "mgmt.example"
	if checkWebSocketOrigin(req) {
		t.Fatal("missing origin must be rejected")
	}
	req.Header.Set("Origin", "https://evil.example")
	if checkWebSocketOrigin(req) {
		t.Fatal("foreign origin must be rejected")
	}
	req.Header.Set("Origin", "https://mgmt.example")
	if !checkWebSocketOrigin(req) {
		t.Fatal("same origin must be accepted")
	}
}

func TestCheckWebSocketOriginNonStandardPort(t *testing.T) {
	const host = "203.88.123.244:18443"
	const origin = "https://" + host
	for _, path := range []string{"/ws/terminal", "/ws/rdp"} {
		for _, tc := range []struct {
			name, host, origin string
			allow              bool
		}{
			{"same", host, origin, true},
			{"stripped", "203.88.123.244", origin, false},
			{"other_port", "203.88.123.244:18444", origin, false},
			{"origin_without_port", host, "https://203.88.123.244", false},
			{"foreign", host, "https://other.example:18443", false},
			{"missing", host, "", false},
			{"default_https", "mgmt.example", "https://mgmt.example", true},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Host = tc.host
				if tc.origin != "" {
					req.Header.Set("Origin", tc.origin)
				}
				if got := checkWebSocketOrigin(req); got != tc.allow {
					t.Fatalf("Host=%q Origin=%q: got %t want %t", req.Host, tc.origin, got, tc.allow)
				}
			})
		}
	}
}

// Test only the HTTP upgrade. The client closes without presenting a ticket,
// so no credential store, remote device or database is used.
func TestNginxWebSocketHost(t *testing.T) {
	if os.Getenv("NGINX_BIN") == "" {
		t.Skip("set NGINX_BIN to run loopback TLS integration")
	}
	router := gin.New()
	router.GET("/ws/terminal", NewHandler(nil).WebSocketTerminal)
	router.GET("/ws/rdp", NewRDPHandler(nil).WebSocketRDP)
	router.GET("/api/v1/health", func(c *gin.Context) {
		c.String(http.StatusOK, "%s", c.Request.Host)
	})
	upstream := httptest.NewServer(router)
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "../../../../tests/batch17-nginx.py", "--ws-upstream", upstream.URL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Nginx regression failed: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
