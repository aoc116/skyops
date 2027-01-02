package assets

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

func TestPlatformGuardsStoredMetrics(t *testing.T) {
	now := time.Now().UTC()
	rdp := 3389
	for _, tc := range []struct {
		name  string
		asset models.Asset
		linux bool
	}{
		{"server", models.Asset{Type: models.AssetTypeServer}, true},
		{"cloud", models.Asset{Type: models.AssetTypeCloud, Metadata: map[string]any{}}, true},
		{"rdp", models.Asset{Type: models.AssetTypeRDPServer, Provider: "ssh"}, false},
		{"provider", models.Asset{Type: models.AssetTypeCloud, Provider: "win"}, false},
		{"port", models.Asset{Type: models.AssetTypeServer, Port: &rdp}, false},
		{"os conflict", models.Asset{Type: models.AssetTypeServer, Metadata: map[string]any{"os": "linux", "os_type": "Windows 2022"}}, false},
		{"protocol conflict", models.Asset{Type: models.AssetTypeServer, Metadata: map[string]any{"protocol": "ssh", "remote_protocol": "rdp"}}, false},
		{"panel", models.Asset{Type: models.AssetTypePanel, Provider: "bt"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.asset
			a.LastMetrics = json.RawMessage(`{"cpu_usage_percent":98}`)
			a.LastMetricsAt = &now
			if a.IsLinuxSSHAsset() != tc.linux {
				t.Fatal("incorrect collector eligibility")
			}
			response := toAssetResponse(&a, true)
			if (response.LastMetrics != nil) != tc.linux || (response.LastMetricsAt != nil) != tc.linux {
				t.Fatal("incorrect metrics visibility")
			}
		})
	}
}
