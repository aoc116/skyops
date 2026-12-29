package relays

import (
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

func TestSortRelayCandidatesLatency(t *testing.T) {
	nodes := []models.RelayNode{
		{
			ID:        1,
			LatencyMS: 80,
			Priority:  1,
			Weight:    100,
		},
		{
			ID:        2,
			LatencyMS: 20,
			Priority:  5,
			Weight:    100,
		},
		{
			ID:        3,
			LatencyMS: 40,
			Priority:  2,
			Weight:    100,
		},
	}

	sortRelayCandidates(nodes)

	if nodes[0].ID != 2 {
		t.Fatalf("expected lowest latency node 2, got %d", nodes[0].ID)
	}

	if nodes[1].ID != 3 {
		t.Fatalf("expected second node 3, got %d", nodes[1].ID)
	}
}

func TestSortRelayCandidatesPriority(t *testing.T) {
	nodes := []models.RelayNode{
		{
			ID:        1,
			LatencyMS: 20,
			Priority:  5,
			Weight:    100,
		},
		{
			ID:        2,
			LatencyMS: 20,
			Priority:  1,
			Weight:    100,
		},
	}

	sortRelayCandidates(nodes)

	if nodes[0].ID != 2 {
		t.Fatalf("expected priority 1 node first, got %d", nodes[0].ID)
	}
}

func TestSortRelayCandidatesWeight(t *testing.T) {
	nodes := []models.RelayNode{
		{
			ID:        1,
			LatencyMS: 20,
			Priority:  1,
			Weight:    50,
		},
		{
			ID:        2,
			LatencyMS: 20,
			Priority:  1,
			Weight:    200,
		},
	}

	sortRelayCandidates(nodes)

	if nodes[0].ID != 2 {
		t.Fatalf("expected higher weight node first, got %d", nodes[0].ID)
	}
}

func TestRelayHealthCapacity(t *testing.T) {
	node := models.RelayNode{
		Status:            models.RelayStatusEnabled,
		HealthStatus:      models.RelayHealthHealthy,
		LatencyMS:         15,
		MaxConnections:    10,
		ActiveConnections: 10,
	}

	if node.IsHealthy() {
		t.Fatal("full capacity node must not be selected")
	}

	node.ActiveConnections = 9

	if !node.IsHealthy() {
		t.Fatal("available healthy node should be selectable")
	}
}

func TestLocalRelayMustUseLoopback(t *testing.T) {
	valid := &models.RelayNode{
		Name:           "local",
		Address:        "127.0.0.1",
		Port:           4822,
		ProtocolMode:   models.RelayProtocolGUCLocal,
		Status:         1,
		Weight:         100,
		Priority:       100,
		MaxConnections: 10,
	}

	if err := validateRelay(valid); err != nil {
		t.Fatalf("loopback relay rejected: %v", err)
	}

	invalid := *valid
	invalid.Address = "192.168.1.10"

	if err := validateRelay(&invalid); err == nil {
		t.Fatal("non-loopback guacd_local endpoint must be rejected")
	}
}

func TestRemoteRelayRequiresTLS(t *testing.T) {
	node := &models.RelayNode{
		Name:           "remote",
		Address:        "relay.example.net",
		Port:           4822,
		ProtocolMode:   models.RelayProtocolGUCADTLS,
		Status:         1,
		Weight:         100,
		Priority:       100,
		MaxConnections: 10,
	}

	if err := validateRelay(node); err != nil {
		t.Fatalf("DNS hostname should infer TLS server name: %v", err)
	}

	if node.TLSServerName != "relay.example.net" {
		t.Fatalf("unexpected TLS server name: %s", node.TLSServerName)
	}
}

func TestUnknownProtocolRejected(t *testing.T) {
	node := &models.RelayNode{
		Name:           "invalid",
		Address:        "127.0.0.1",
		Port:           4822,
		ProtocolMode:   "plain_remote",
		Status:         1,
		Weight:         100,
		Priority:       100,
		MaxConnections: 10,
	}

	if err := validateRelay(node); err == nil {
		t.Fatal("unknown protocol must be rejected")
	}
}
