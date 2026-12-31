package remote

import (
	"net/http"
	"testing"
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
