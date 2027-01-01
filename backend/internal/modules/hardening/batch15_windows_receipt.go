package hardening

import (
	"context"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Markers are added to the REAL existing PowerShell template at the two
// integration points specified in integration/backend-hardening.md.
const receiptFunctionMarker = "# BATCH15_RECEIPT_FUNCTION"
const receiptConfirmMarker = "# BATCH15_RECEIPT_CONFIRM"

// IssueBatch15ManualScript runs inside the manual job creation transaction.
// The caller sends Script only after commit, Cache-Control: no-store, and must
// never persist it in the job or log. The 240s rollback remains the existing
// script's responsibility.
type Batch15ManualScript struct {
	Script                string    `json:"script"`
	ConfirmTokenExpiresAt time.Time `json:"confirm_token_expires_at"`
}

func IssueBatch15ManualScript(ctx context.Context, tx *gorm.DB, jobID int64, powershellTemplate string) (Batch15ManualScript, error) {
	if strings.Count(powershellTemplate, receiptFunctionMarker) != 1 ||
		strings.Count(powershellTemplate, receiptConfirmMarker) != 1 ||
		strings.Index(powershellTemplate, receiptFunctionMarker) >= strings.Index(powershellTemplate, receiptConfirmMarker) {
		return Batch15ManualScript{}, notice("Windows 脚本缺少有效的确认回执标记，请联系管理员检查脚本模板")
	}
	receipt, err := batch15.IssueReceipt(ctx, tx, jobID)
	if err != nil {
		return Batch15ManualScript{}, explain(err, "Windows 确认回执签发失败，请检查任务状态及数据库连接")
	}
	fn, err := batch15.WindowsConfirmFunction(receipt.Token)
	if err != nil {
		return Batch15ManualScript{}, explain(err, "Windows 确认脚本生成失败，请检查回执配置")
	}
	script := strings.Replace(powershellTemplate, receiptFunctionMarker, fn, 1)
	script = strings.Replace(script, receiptConfirmMarker,
		"Complete-Batch15ManualConfirm -TaskName $Batch15RollbackTaskName -TaskPath $Batch15RollbackTaskPath", 1)
	return Batch15ManualScript{Script: script, ConfirmTokenExpiresAt: receipt.ExpiresAt}, nil
}

type Batch15VerifyConfirmFields struct {
	ConfirmToken string `json:"confirm_token"`
}

// ConfirmBatch15Manual checks the receipt before dialing the device, demands
// the existing authorized independent port/authentication test, then consumes
// the token and runs the existing atomic writeback on one transaction.
// The finalize closure MUST lock/re-read the job and asset, ensure the
// authorized snapshot has not changed, update the encrypted credential when
// appropriate, and transition status to confirmed using the supplied tx.
func ConfirmBatch15Manual(ctx context.Context, db *gorm.DB, jobID int64, copiedToken string,
	verify func(context.Context) error, finalize func(context.Context, *gorm.DB) error) error {
	if db == nil || verify == nil || finalize == nil {
		return notice("Windows 手动确认服务未配置完整，请联系管理员检查验证及回写配置")
	}
	token, err := batch15.ParseCopiedReceipt(copiedToken)
	if err != nil {
		return batch15.ErrReceiptInvalid
	}
	if err := batch15.CheckReceipt(ctx, db, jobID, token); err != nil {
		return err
	}
	if err := verify(ctx); err != nil {
		return err
	}
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout = '5s'").Error; err != nil {
			return err
		}
		if err := tx.Exec("SET LOCAL statement_timeout = '20s'").Error; err != nil {
			return err
		}
		if err := batch15.ConsumeReceipt(ctx, tx, jobID, token); err != nil {
			return err
		}
		return finalize(ctx, tx)
	})
}
