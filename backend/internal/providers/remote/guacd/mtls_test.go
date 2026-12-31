package guacd

import (
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

func TestRelayRequiresMTLSFlagDefault(t *testing.T) {
	node := models.RelayNode{ProtocolMode: models.RelayProtocolGUCADTLS, RequireMTLS: true}
	if !node.RequireMTLS {
		t.Fatal("remote relays must require mTLS by default")
	}
}
