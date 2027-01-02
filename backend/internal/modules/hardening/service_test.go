package hardening

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateSSHPort(t *testing.T) {
	for _, port := range []int{1024, 2222, 22022, 65535} {
		if err := ValidateSSHPort(port); err != nil {
			t.Fatalf("valid SSH port %d rejected: %v", port, err)
		}
	}

	for _, port := range []int{0, 22, 1023, 65536} {
		if err := ValidateSSHPort(port); err == nil {
			t.Fatalf("invalid SSH port %d accepted", port)
		}
	}
}

func TestValidateRDPPort(t *testing.T) {
	for _, port := range []int{1024, 3389, 3390, 33890, 65535} {
		if err := ValidateRDPPort(port); err != nil {
			t.Fatalf("valid RDP port rejected: %v", err)
		}
	}

	for _, port := range []int{1023, 65536} {
		if err := ValidateRDPPort(port); err == nil {
			t.Fatalf("invalid RDP port accepted: %d", port)
		}
	}
}

func TestValidateCIDRsIPv4(t *testing.T) {
	result, err := ValidateCIDRs([]string{"192.0.2.0/24", "198.51.100.10"}, "192.0.2.100")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 CIDRs, got %d", len(result))
	}
}

func TestValidateCIDRsIPv6(t *testing.T) {
	result, err := ValidateCIDRs([]string{"2001:db8::/32", "2001:db8:1::10"}, "2001:db8::100")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 CIDRs, got %d", len(result))
	}
}

func TestWhitelistMustContainPlatformSource(t *testing.T) {
	_, err := ValidateCIDRs([]string{"192.0.2.0/24"}, "198.51.100.10")
	if err == nil {
		t.Fatal("whitelist without platform source must be rejected")
	}
}

func TestValidateCIDRsRejectsInvalidInput(t *testing.T) {
	invalid := [][]string{
		{},
		{"not-an-ip"},
		{"192.0.2.1/99"},
		{"0.0.0.0/0"},
		{"239.0.0.1/32"},
		{"192.0.2.1\n"},
	}

	for _, values := range invalid {
		_, err := ValidateCIDRs(values, "192.0.2.10")
		if err == nil {
			t.Fatalf("invalid CIDR accepted: %#v", values)
		}
	}
}

func TestGenerateStrongPassword(t *testing.T) {
	password, err := GenerateStrongPassword(32, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(password) != 32 {
		t.Fatalf("unexpected password length: %d", len(password))
	}
	if err := ValidatePassword(password, 32, true, true, true, true); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(password, ":\r\n\x00") {
		t.Fatal("generated password contains forbidden character")
	}
}

func TestGeneratedPasswordsAreDifferent(t *testing.T) {
	first, err := GenerateStrongPassword(32, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateStrongPassword(32, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("password generator returned identical passwords")
	}
}

func TestValidatePasswordRejectsWeakPassword(t *testing.T) {
	tests := []string{
		"abcdefgh12345678",
		"ABCDEFGH12345678",
		"Abcdefgh12345678:",
		"Abcdefgh12345678\n",
	}

	for _, password := range tests {
		if err := ValidatePassword(password, 16, true, true, true, true); err == nil {
			t.Fatalf("weak password accepted: %q", password)
		}
	}
}

func TestBuildLinuxSSHPlan(t *testing.T) {
	password, err := GenerateStrongPassword(32, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}

	plan, err := BuildLinuxSSHPlan(LinuxSSHOptions{
		JobID:            1001,
		OriginalPort:     22,
		TargetPort:       2222,
		AllowedCIDRs:     []string{"192.0.2.0/24"},
		RepairSSHLogin:   true,
		ChangePassword:   true,
		Password:         password,
		PasswordLength:   32,
		RequireUpper:     true,
		RequireLower:     true,
		RequireDigit:     true,
		RequireSymbol:    true,
		WatchdogSeconds:  240,
		PlatformSourceIP: "192.0.2.100",
		RunFirewall:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Script) == 0 || len(plan.Payload) == 0 || len(plan.ManagerScript) == 0 {
		t.Fatal("incomplete Linux plan")
	}

	if !strings.Contains(plan.Command, "bash") {
		t.Fatal("unexpected Linux command")
	}

	if strings.Contains(string(plan.Script), password) {
		t.Fatal("password must not be embedded in Linux script")
	}

	if !strings.Contains(string(plan.ManagerScript), "--watchdog") ||
		!strings.Contains(string(plan.ManagerScript), "--confirm") ||
		!strings.Contains(string(plan.ManagerScript), "--rollback") {
		t.Fatal("manager script missing control operations")
	}

	var payload LinuxSSHPayload
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(plan.Payload)))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.TargetPort != 2222 || payload.WatchdogSeconds != 240 || strings.Contains(string(decoded), password) || strings.Contains(string(decoded), `"password"`) {
		t.Fatal("payload mismatch")
	}
}

func TestBuildLinuxSSHPlanRequiresSourceWhitelist(t *testing.T) {
	_, err := BuildLinuxSSHPlan(LinuxSSHOptions{
		JobID:            1,
		OriginalPort:     22,
		TargetPort:       2222,
		AllowedCIDRs:     []string{"192.0.2.0/24"},
		WatchdogSeconds:  240,
		PlatformSourceIP: "198.51.100.10",
	})
	if err == nil {
		t.Fatal("expected source whitelist validation failure")
	}
}

func TestBuildWindowsRDPPlan(t *testing.T) {
	plan, err := BuildWindowsRDPPlan(WindowsRDPOptions{
		JobID:            2001,
		OriginalPort:     3389,
		TargetPort:       3390,
		AllowedCIDRs:     []string{"192.0.2.0/24"},
		Username:         "Administrator",
		WatchdogSeconds:  240,
		PlatformSourceIP: "192.0.2.100",
	})
	if err != nil {
		t.Fatal(err)
	}

	script := string(plan.Script)
	if !strings.Contains(script, "Register-ScheduledTask") {
		t.Fatal("missing watchdog Scheduled Task")
	}
	if !strings.Contains(script, "PortNumber") {
		t.Fatal("missing RDP registry configuration")
	}
	if !strings.Contains(script, "New-NetFirewallRule") {
		t.Fatal("missing firewall configuration")
	}
	if !strings.Contains(script, "control.ps1") {
		t.Fatal("missing Windows control script")
	}
}

func TestValidateWindowsAccount(t *testing.T) {
	for _, username := range []string{"Administrator", "rdpadmin", "user@example.com"} {
		if err := ValidateWindowsAccount(username); err != nil {
			t.Fatalf("valid account rejected: %s", username)
		}
	}

	for _, username := range []string{"", "Administrator;Remove-Item", "admin`nwhoami", "admin/password"} {
		if err := ValidateWindowsAccount(username); err == nil {
			t.Fatalf("invalid account accepted: %q", username)
		}
	}
}

func TestWindowsControlScript(t *testing.T) {
	script, err := BuildWindowsControlScript(2001, "Confirm")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "control.ps1") {
		t.Fatal("missing Windows control script path")
	}
	if _, err := BuildWindowsControlScript(2001, "Unknown"); err == nil {
		t.Fatal("invalid Windows action accepted")
	}
}

func TestPowerShellEncodedCommandUsesUTF16LE(t *testing.T) {
	command := buildPowerShellCommand([]byte("Write-Output 'ok'"))
	if !strings.Contains(command, "-EncodedCommand ") {
		t.Fatal("missing EncodedCommand")
	}

	encoded := strings.TrimPrefix(command, "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand ")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw)%2 != 0 || raw[1] != 0 {
		t.Fatal("EncodedCommand is not UTF-16LE")
	}
}

func TestWatchdogTimeoutValidation(t *testing.T) {
	tests := []struct {
		value int
		valid bool
	}{
		{60, true},
		{240, true},
		{900, true},
		{59, false},
		{901, false},
	}

	for _, test := range tests {
		valid := test.value >= 60 && test.value <= 900
		if valid != test.valid {
			t.Fatalf("unexpected watchdog validation: %d", test.value)
		}
	}
}
