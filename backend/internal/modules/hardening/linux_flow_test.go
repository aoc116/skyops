package hardening

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const testLinuxSecret = "Change!23-Sample-Key"

type linuxSpy struct {
	HardeningRemoteExecutor
	HardeningCredentialStore
	HardeningCommitter
	t     *testing.T
	calls []string
	mode  string
}

func (m *linuxSpy) DecryptForAsset(context.Context, int64, int64) ([]byte, error) {
	return []byte("old"), nil
}
func (m *linuxSpy) VerifySSHWithExistingCredential(_ context.Context, _ *HardeningAsset, port int) error {
	m.calls = append(m.calls, fmt.Sprint("existing", port))
	switch m.mode {
	case "rollback", "fallback":
		return errors.New("timeout")
	case "retry":
		return errors.New("ssh: unable to authenticate")
	}
	return nil
}
func (m *linuxSpy) VerifySSH(_ context.Context, _ *HardeningAsset, port int, password []byte) error {
	if string(password) != testLinuxSecret {
		m.t.Fatal("wrong verification credential")
	}
	m.calls = append(m.calls, fmt.Sprint("new", port))
	if m.mode == "post" {
		return errors.New("rejected")
	}
	return nil
}
func (m *linuxSpy) ExecuteWithPasswordOverride(ctx context.Context, id int64, p int, cmd string, in, pw []byte) (string, error) {
	if string(pw) != testLinuxSecret {
		m.t.Fatal("wrong override")
	}
	m.calls = append(m.calls, "override")
	if m.mode == "fallback" {
		return "ROLLED_BACK\n", nil
	}
	return m.Execute(ctx, id, p, cmd, in)
}
func (m *linuxSpy) Execute(_ context.Context, _ int64, p int, cmd string, in []byte) (string, error) {
	if strings.Contains(cmd, testLinuxSecret) {
		m.t.Fatal("secret in command")
	}
	if strings.Contains(cmd, "--rollback") {
		m.calls = append(m.calls, fmt.Sprint("rollback", p))
		if m.mode == "fallback" {
			return "", errors.New("ssh: unable to authenticate")
		}
		return "ROLLED_BACK\n", nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(in)))
	if err != nil {
		m.t.Fatal(err)
	}
	if !strings.Contains(cmd, "--confirm") {
		if strings.Contains(string(data), testLinuxSecret) {
			m.t.Fatal("secret in stage")
		}
		m.calls = append(m.calls, fmt.Sprint("stage", p))
		return "STAGING_READY\n", nil
	}
	m.calls = append(m.calls, fmt.Sprint("confirm", p))
	if m.mode == "plain" && len(in) == 0 {
		return "CONFIRMED\n", nil
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil || fields["change_password"] != true || fields["new_password"] != testLinuxSecret {
		m.t.Fatal("wrong confirmation input")
	}
	if (fields["password_already_verified"] == true) != (m.mode == "retry") {
		m.t.Fatal("invalid password retry flag")
	}
	if m.mode == "bad" {
		return "NOT_CONFIRMED\n", nil
	}
	return "PASSWORD_CHANGED=YES\nCONFIRMED\n", nil
}
func (m *linuxSpy) CommitConfirmedHardening(_ context.Context, id, cred int64, p int, password []byte, change bool, job int64) error {
	if id != 3 || cred != 4 || p != 8448 || job != 7 || change != (m.mode != "plain") || change && string(password) != testLinuxSecret || !change && len(password) > 0 {
		m.t.Fatal("invalid transaction")
	}
	m.calls = append(m.calls, "commit")
	return nil
}

func TestLinuxCredentialOrder(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=test dbname=test sslmode=disable"}), &gorm.Config{DryRun: true, SkipDefaultTransaction: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = db.Callback().Update().After("gorm:update").Register("test:success", func(tx *gorm.DB) { tx.RowsAffected = 1 }); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]string{
		"ok":       "stage22 existing8448 confirm8448 new8448 commit",
		"plain":    "stage22 existing8448 confirm8448 commit",
		"rollback": "stage22 existing8448 rollback22",
		"fallback": "stage22 existing8448 rollback22 override",
		"bad":      "stage22 existing8448 confirm8448",
		"post":     "stage22 existing8448 confirm8448 new8448",
		"retry":    "existing8448 new8448 override confirm8448 new8448",
		"sync":     "new8448",
		"manual":   "existing8448 confirm8448 new8448",
	} {
		t.Run(mode, func(t *testing.T) {
			spy := &linuxSpy{t: t, mode: mode}
			s := NewService(repository.NewHardeningRepository(db), nil, spy, spy, nil, spy)
			a := &HardeningAsset{ID: 3, CredentialID: 4}
			j := &models.HardeningJob{ID: 7, AssetID: 3, OriginalPort: 22, TargetPort: 8448, ChangePassword: mode != "plain", WatchdogTimeoutSeconds: 240, RollbackAvailable: mode != "sync"}
			var e error
			if mode == "retry" || mode == "manual" || mode == "sync" {
				e = s.confirmLinux(context.Background(), a, j, testLinuxSecret, true, true)
			} else {
				e = s.executeLinux(context.Background(), a, j, []string{"192.0.2.0/24"}, "192.0.2.8", true, j.ChangePassword, testLinuxSecret, &models.HardeningPolicy{PasswordLength: 16})
			}
			if got := strings.Join(spy.calls, " "); got != want {
				t.Fatalf("calls %q, want %q, err=%v", got, want, e)
			}
			switch mode {
			case "rollback", "fallback":
				if j.PasswordChanged || j.CredentialSynced || j.Status != models.HardeningRolledBack || !errors.Is(e, ErrHardeningVerification) {
					t.Fatal("invalid rollback state")
				}
			case "bad", "post":
				if !errors.Is(e, ErrHardeningVerification) || j.RollbackAvailable != (mode == "bad") {
					t.Fatal("incorrect retry state")
				}
			default:
				if e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}
