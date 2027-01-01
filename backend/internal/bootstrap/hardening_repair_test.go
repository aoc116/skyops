package bootstrap

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPolicyPreservesSSHRepairChoice(t *testing.T) {
	_, api, _ := newSmokeSession(t)
	const path = "/api/v1/hardening/policies"
	for _, repair := range []bool{false, true} {
		name := "repair-off"
		if repair {
			name = "repair-on"
		}
		id := objectID(t, api.request(http.MethodPost, path, map[string]any{
			"name": name, "scope": "group", "group_name": name, "enabled": true,
			"default_ssh_port": 22022, "default_rdp_port": 23389,
			"allowed_cidrs":    []string{"192.0.2.0/24"},
			"repair_ssh_login": repair, "password_length": 24, "watchdog_timeout_seconds": 240,
			"password_require_upper": true, "password_require_lower": true,
			"password_require_digit": true, "password_require_symbol": true,
		}))
		var policies []struct {
			ID     int64 `json:"id"`
			Repair *bool `json:"repair_ssh_login"`
		}
		if err := json.Unmarshal(api.request(http.MethodGet, path, nil), &policies); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, policy := range policies {
			if policy.ID == id {
				found = true
				if policy.Repair == nil || *policy.Repair != repair {
					t.Fatalf("repair_ssh_login did not preserve %t", repair)
				}
			}
		}
		if !found {
			t.Fatal("new policy missing")
		}
	}
}
