package security

import (
	"context"
	"testing"
)

func TestResolveSafeRemoteHostRejectsLoopbackAndMetadata(t *testing.T) {
	ctx := context.Background()
	for _, host := range []string{"127.0.0.1", "::1", "169.254.169.254", "0.0.0.0"} {
		if _, err := ResolveSafeRemoteHost(ctx, host); err == nil {
			t.Fatalf("expected %s to be rejected", host)
		}
	}
}

func TestResolveSafeRemoteHostAllowsRFC1918(t *testing.T) {
	got, err := ResolveSafeRemoteHost(context.Background(), "10.0.0.8")
	if err != nil {
		t.Fatal(err)
	}
	if got != "10.0.0.8" {
		t.Fatalf("got %s", got)
	}
}
