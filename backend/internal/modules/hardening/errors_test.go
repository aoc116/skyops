package hardening

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type messageStore struct {
	asset *HardeningAsset
	err   error
	deny  bool
}

func (m messageStore) CanAccess(context.Context, int64, int64) (bool, error) { return !m.deny, nil }
func (m messageStore) GetHardeningAsset(context.Context, int64) (*HardeningAsset, error) {
	return m.asset, m.err
}
func (messageStore) UpdateHardeningPort(context.Context, int64, int) error { panic("unexpected write") }

func postError(t *testing.T, svc *Service, path, body string) string {
	t.Helper()
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(security.ContextUserID, int64(7)) })
	NewHandler(svc).RegisterRoutes(router.Group("/api/v1"), func(string) gin.HandlerFunc { return func(c *gin.Context) { c.Next() } })
	req := httptest.NewRequest(http.MethodPost, "/api/v1/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var result struct {
		Code    int
		Message string
		Data    any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != 400 || result.Code != 400 || result.Data != nil {
		t.Fatalf("unexpected response %d %s", rec.Code, rec.Body)
	}
	return result.Message
}

func TestExecuteAssetErrorsChinese(t *testing.T) {
	const invalid = "加固目标资产无效或不存在"
	for _, tc := range []struct {
		name  string
		asset *HardeningAsset
		want  string
	}{
		{"unbound", &HardeningAsset{ID: 1, Host: "server"}, "该资产尚未绑定登录凭证，请先在「凭证保险库」创建并绑定凭证后再执行加固"},
		{"no_host", &HardeningAsset{ID: 1, CredentialID: 1}, "该资产未配置服务器地址（Host），请先补充后再执行加固"},
		{"blank_host", &HardeningAsset{ID: 1, CredentialID: 1, Host: "   "}, hostMessage},
		{"negative_credential", &HardeningAsset{ID: 1, CredentialID: -1, Host: "server"}, credentialMessage},
		{"missing", nil, invalid}, {"wrong_id", &HardeningAsset{ID: 2}, invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{assets: messageStore{asset: tc.asset}}
			_, err := svc.Execute(context.Background(), 7, 1, ExecuteHardeningRequest{OSType: "linux"})
			if !errors.Is(err, ErrHardeningAssetInvalid) || err.Error() != tc.want {
				t.Fatalf("unexpected error %v", err)
			}
			if got := postError(t, svc, "assets/1/hardening/execute", `{"os_type":"linux"}`); got != tc.want {
				t.Fatal(got)
			}
		})
	}
	for _, ids := range [][2]int64{{0, 1}, {1, 0}} {
		_, err := (&Service{}).Execute(context.Background(), ids[0], ids[1], ExecuteHardeningRequest{})
		if !errors.Is(err, ErrHardeningAssetInvalid) || err.Error() != invalid {
			t.Fatal(err)
		}
	}
}
func TestPolicyErrorsChinese(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{}`, "策略名称不能为空"},
		{`{"name":"  ","scope":"global"}`, "策略名称不能为空"},
		{`{"name":"A"}`, "策略作用范围无效，请选择全局或分组"},
		{`{"name":"A","scope":"other"}`, "策略作用范围无效，请选择全局或分组"},
		{`{"name":"A","scope":"group"}`, "分组策略必须填写分组名"},
		{`{"name":"A","scope":"global","default_ssh_port":22}`, "目标 SSH 端口必须在 1024–65535 之间"},
		{`{"name":"A","scope":"global","default_ssh_port":2222,"default_rdp_port":3389,"password_length":20,"watchdog_timeout_seconds":59}`, "看门狗超时必须在 60–900 秒之间"},
	} {
		if got := postError(t, &Service{}, "hardening/policies", tc.body); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
func TestHardeningMessageBoundary(t *testing.T) {
	for _, sentinel := range []error{ErrHardeningAccessDenied, ErrHardeningAssetInvalid, ErrHardeningRunnerUnavailable, ErrHardeningVerification, ErrHardeningCredential, ErrHardeningSyncPending} {
		err := fmt.Errorf("token=secret: %w", explain(sentinel, "请检查任务状态"))
		if !errors.Is(err, sentinel) || sanitizeHardeningError(err) != "请检查任务状态" {
			t.Fatal("sentinel or public message lost")
		}
	}
	for _, tc := range []struct {
		err  error
		part string
	}{
		{gorm.ErrRecordNotFound, "加固操作未完成"},
		{repository.ErrHardeningJobNotFound, "任务不存在"},
		{repository.ErrHardeningPolicyNotFound, "策略不存在"},
		{batch15.ErrReceiptInvalid, "无效、已过期或已使用"},
		{context.DeadlineExceeded, "超时"},
		{errCommitter, "提交器"},
	} {
		if got := sanitizeHardeningError(fmt.Errorf("private SQL %w", tc.err)); !strings.Contains(got, tc.part) || strings.Contains(got, "private") {
			t.Error(got)
		}
	}
	raw := errors.New("SQLSTATE 12345 password=secret")
	got := postError(t, &Service{assets: messageStore{err: raw}}, "assets/1/hardening/execute", `{"os_type":"linux"}`)
	if got != sanitizeHardeningError(raw) || !strings.HasPrefix(got, "加固操作未完成") || strings.Contains(got, "secret") {
		t.Error(got)
	}
}
func TestWindowsReceiptMessages(t *testing.T) {
	job := &models.HardeningJob{OSType: models.HardeningOSWindows, Mode: "rdp_manual", Status: models.HardeningVerifying}
	err := checkConfirmation(job, "  ")
	if !errors.Is(err, batch15.ErrReceiptInvalid) || !strings.Contains(err.Error(), "粘贴") {
		t.Fatal(err)
	}
	job.Status = models.HardeningConfirmed
	err = checkConfirmation(job, "x")
	if !errors.Is(err, repository.ErrHardeningStateConflict) || !strings.Contains(err.Error(), "已使用") {
		t.Fatal(err)
	}
	job.Mode = "rdp_ssh"
	job.Status = models.HardeningVerifying
	if err := checkConfirmation(job, ""); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryFailureMessage(t *testing.T) {
	const raw = "Linux staging failed: password=secret"
	job := &models.HardeningJob{ErrorMessage: raw, StepLogs: []models.HardeningStepLog{{Status: "failed", Message: raw}}}
	got := toHardeningJobResponse(job)
	if !strings.Contains(got.ErrorMessage, "部署失败") || strings.Contains(got.ErrorMessage, "secret") || got.StepLogs[0].Message != got.ErrorMessage || job.StepLogs[0].Message != raw {
		t.Fatal("history must not disclose diagnostic details or mutate job")
	}
}

func TestExecuteValidationMessages(t *testing.T) {
	svc := &Service{assets: messageStore{asset: &HardeningAsset{ID: 1, Host: "server", CredentialID: 1, OSType: "linux"}}}
	for _, tc := range []struct{ body, part string }{
		{`{"os_type":"windows"}`, "系统类型与资产不匹配"},
		{`{"os_type":"linux"}`, "执行器"},
		{`{}`, "操作系统类型"},
	} {
		if got := postError(t, svc, "assets/1/hardening/execute", tc.body); !strings.Contains(got, tc.part) {
			t.Error(got)
		}
	}
}
