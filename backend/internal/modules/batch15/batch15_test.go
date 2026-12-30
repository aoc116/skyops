package batch15

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestTokenAndWindowsOutput(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil || len(token) != 43 {
		t.Fatal("token generation failed")
	}
	sum := sha256.Sum256([]byte(token))
	if hash != hex.EncodeToString(sum[:]) || !verifyHash(token, hash) {
		t.Fatal("hash mismatch")
	}
	other, _, err := NewToken()
	if err != nil || other == token || verifyHash(other, hash) || verifyHash(token+"!", hash) {
		t.Fatal("nonmatching token accepted")
	}
	parsed, err := ParseCopiedReceipt(" SKYHARDEN_CONFIRM_TOKEN=" + token + "\r\n")
	if err != nil || parsed != token {
		t.Fatal("receipt parsing failed")
	}
	if _, err := ParseCopiedReceipt("bad"); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatal("malformed token accepted")
	}
	script, err := WindowsConfirmFunction(token)
	if err != nil {
		t.Fatal(err)
	}
	remove := strings.Index(script, "Unregister-ScheduledTask")
	recheck := strings.Index(script, "$remaining.Count -ne 0")
	output := strings.Index(script, "SKYHARDEN_CONFIRM_TOKEN="+token)
	if remove < 0 || recheck < remove || output < recheck ||
		!strings.Contains(script, "$info.NextRunTime -le (Get-Date)") {
		t.Fatal("script receipt precedes verified removal")
	}
	if _, err := WindowsConfirmFunction("'\n"); err == nil {
		t.Fatal("script injection accepted")
	}
}

func TestCSVParsing(t *testing.T) {
	rows, err := ParseImport("\uFEFFname,host,port,type,group_name,credential_name,tags\r\n" +
		"\"香港, Web\",EXAMPLE.COM.,22,linux,核心,root-hk,\"prod;edge;prod\"\r\n" +
		"windows,[2001:0db8::1],3389,windows,,,\"office|win\"\n" +
		"bad,https://bad.example,22,server\n" +
		"badport,1.2.3.4,65536,server\n" +
		"badip,1.2.3.999,22,server\n" +
		"badtype,192.0.2.1,22,cdn\n")
	if err != nil || len(rows) != 6 {
		t.Fatalf("unexpected parsed rows: %v %v", rows, err)
	}
	if rows[0].Line != 2 || rows[0].Name != "香港, Web" || rows[0].Host != "example.com" ||
		len(rows[0].Tags) != 2 || rows[0].Status != "valid" || rows[0].Type != "server" {
		t.Fatalf("first row: %+v", rows[0])
	}
	if rows[1].Host != "2001:db8::1" || rows[1].Type != "rdp_server" || rows[1].Line != 3 {
		t.Fatalf("second row: %+v", rows[1])
	}
	for _, row := range rows[2:] {
		if row.Status != "invalid" || row.Reason == "" {
			t.Fatal("invalid row accepted")
		}
	}
	if _, err := ParseImport(strings.Repeat("x", MaxImportBytes+1)); !errors.Is(err, ErrInvalid) {
		t.Fatal("byte limit not enforced")
	}
	if _, err := ParseImport(strings.Repeat("a,example.org,22,server\n", MaxImportRows+1)); !errors.Is(err, ErrInvalid) {
		t.Fatal("row limit not enforced")
	}
}

func TestImportPlanning(t *testing.T) {
	rows, err := ParseImport("a,example.org,22,server,G,root\nb,EXAMPLE.ORG.,22,server\nc,b.example,22,server,G,root\nd,c.example,22,server,missing\ne,d.example,22,server,G,ambiguous\nf,e.example,22,server,G,disabled")
	if err != nil {
		t.Fatal(err)
	}
	refs := importRefs{groups: map[string]int64{"G": 1}, credentials: map[string][]credentialRef{
		"root": {{ID: 1, Status: 1, CredentialType: "ssh_password"}}, "ambiguous": {{ID: 2, Status: 1}, {ID: 3, Status: 1}},
		"disabled": {{ID: 4, Status: 0}},
	}, existing: map[string]bool{}}
	planRows(rows, refs, false)
	for i, expected := range []string{"valid", "duplicate", "invalid", "invalid", "invalid", "invalid"} {
		if rows[i].Status != expected {
			t.Fatalf("row %d: %s want %s", i, rows[i].Status, expected)
		}
	}
}

func TestCredentialProtocolCompatibility(t *testing.T) {
	if !compatibleCredential("server", "ssh_password") ||
		!compatibleCredential("rdp_server", "rdp_password") ||
		compatibleCredential("rdp_server", "ssh_password") ||
		compatibleCredential("server", "api_key") ||
		compatibleCredential("server", "") {
		t.Fatal("invalid credential protocol compatibility")
	}
}

func TestBatchIDValidation(t *testing.T) {
	ids, err := uniqueIDs([]int64{3, 2, 3, 1})
	if err != nil || len(ids) != 3 || ids[0] != 3 || ids[1] != 2 || ids[2] != 1 {
		t.Fatal("deduplication failed")
	}
	for _, bad := range [][]int64{nil, {0}, {-1}, make([]int64, MaxBatchAssets+1)} {
		if _, err := uniqueIDs(bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid ID set accepted")
		}
	}
}
