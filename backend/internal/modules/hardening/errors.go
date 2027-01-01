package hardening

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"gorm.io/gorm"
)

// Only application-authored messages may reach HTTP and job history.
// Never interpolate remote output, SQL, credentials or request values.
type publicError struct {
	message string
	cause   error
}

func (e *publicError) Error() string            { return e.message }
func (e *publicError) Unwrap() error            { return e.cause }
func notice(message string) error               { return &publicError{message: message} }
func explain(cause error, message string) error { return &publicError{message: message, cause: cause} }

const receiptMessage = "Windows 确认回执无效、已过期或已使用，请核对本次任务的回执码并刷新任务状态，切勿重复执行脚本"
const watchdogMessage = "看门狗超时必须在 60–900 秒之间"
const hostMessage = "该资产未配置服务器地址（Host），请先补充后再执行加固"
const credentialMessage = "该资产尚未绑定登录凭证，请先在「凭证保险库」创建并绑定凭证后再执行加固"

func sanitizeHardeningError(err error) string {
	if err == nil {
		return ""
	}
	var public *publicError
	switch {
	case errors.As(err, &public):
		return public.message
	case errors.Is(err, repository.ErrHardeningPolicyNotFound):
		return "加固策略不存在，请刷新策略列表后重新选择"
	case errors.Is(err, repository.ErrHardeningJobNotFound):
		return "加固任务不存在，请刷新任务历史"
	case errors.Is(err, repository.ErrHardeningStateConflict):
		return "当前任务状态不允许此操作，请刷新任务历史后核对状态"
	case errors.Is(err, batch15.ErrReceiptInvalid):
		return receiptMessage
	case errors.Is(err, batch15.ErrReceiptIssue):
		return "当前任务无法签发 Windows 确认回执，请刷新任务状态"
	case errors.Is(err, context.DeadlineExceeded):
		return "加固操作超时，请先核对设备和任务状态，再决定是否重试"
	case errors.Is(err, context.Canceled):
		return "请求已取消，请刷新任务历史确认执行结果"
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return "记录已存在，请检查策略名称或默认策略设置"
	default:
		return "加固操作未完成，请刷新任务状态并联系管理员检查服务日志"
	}
}

func checkTarget(asset *HardeningAsset, id int64, requireCredential bool) error {
	if asset == nil || asset.ID != id || id <= 0 {
		return ErrHardeningAssetInvalid
	}
	if requireCredential && asset.CredentialID <= 0 {
		return explain(ErrHardeningAssetInvalid, credentialMessage)
	}
	if strings.TrimSpace(asset.Host) == "" {
		return explain(ErrHardeningAssetInvalid, hostMessage)
	}
	return nil
}

var errCommitter = explain(ErrHardeningRunnerUnavailable, "加固结果提交器未配置，请联系管理员检查服务配置")

// Older execution.failed records can contain raw English driver errors.
// Translate on read only, never append the old diagnostic suffix.
func historyMessage(value string) string {
	if value == "" {
		return ""
	}
	switch {
	case strings.HasPrefix(value, "invalid hardening asset"):
		return ErrHardeningAssetInvalid.Error()
	case strings.HasPrefix(value, "new connection verification failed"):
		return ErrHardeningVerification.Error()
	case strings.HasPrefix(value, "device confirmed but database synchronization is pending"):
		return ErrHardeningSyncPending.Error()
	case strings.HasPrefix(value, "Linux staging failed"):
		return "Linux 双端口部署失败，请检查 SSH 配置、执行权限和端口占用"
	case strings.HasPrefix(value, "Linux confirm failed"):
		return "Linux 加固确认失败，请核对 SSH 端口和看门狗状态"
	case strings.HasPrefix(value, "new SSH port verification failed and rollback command failed"):
		return "新 SSH 端口验证及回滚均失败，请立即通过控制台检查设备状态"
	}
	if strings.IndexFunc(value, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
		return "历史加固操作失败，请核对设备状态并联系管理员排查"
	}
	return value
}
