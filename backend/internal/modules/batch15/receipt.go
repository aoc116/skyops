package batch15

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

const ReceiptTTL = 30 * time.Minute

var (
	ErrReceiptInvalid = errors.New("invalid, expired or already used confirmation receipt")
	ErrReceiptIssue   = errors.New("confirmation receipt cannot be issued for this job")
)

type Receipt struct {
	Token     string    `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
}

func NewToken() (string, string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", "", err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes[:])
	hash := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(hash[:]), nil
}

func validTokenShape(token string) bool {
	if len(token) != 43 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(raw) == 32
}

func verifyHash(token, hash string) bool {
	if !validTokenShape(token) {
		return false
	}
	expected, err := hex.DecodeString(hash)
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	actual := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(actual[:], expected) == 1
}

// IssueReceipt must be called on the same database transaction that creates
// the new Windows manual job. Never store the returned token or generated
// PowerShell text in the job/logs. A receipt is issued once, never rotated.
func IssueReceipt(ctx context.Context, tx *gorm.DB, jobID int64) (Receipt, error) {
	return issueReceipt(ctx, tx, jobID, ReceiptTTL)
}

func issueReceipt(ctx context.Context, tx *gorm.DB, jobID int64, ttl time.Duration) (Receipt, error) {
	if tx == nil || jobID <= 0 || ttl < time.Second || ttl > time.Hour {
		return Receipt{}, ErrReceiptIssue
	}
	token, hash, err := NewToken()
	if err != nil {
		return Receipt{}, errors.New("confirmation receipt generation failed")
	}
	var out struct{ ExpiresAt time.Time }
	// Logger Silent is used for the hash and all receipt SQL, so an error
	// cannot cause GORM interpolation of sensitive receipt material in logs.
	result := quiet(tx, ctx).Raw(`UPDATE hardening_jobs
		SET confirm_token_hash=?, confirm_token_expires_at=clock_timestamp() + (? * interval '1 second')
		WHERE id=? AND confirm_token_hash IS NULL AND confirm_token_used_at IS NULL
		  AND status::text IN ('pending','staging','verifying')
		  AND batch15_windows_manual(os_type::text,mode::text)
		RETURNING confirm_token_expires_at AS expires_at`, hash, int64(ttl/time.Second), jobID).Scan(&out)
	if result.Error != nil {
		return Receipt{}, errors.New("confirmation receipt persistence failed")
	}
	if result.RowsAffected != 1 || out.ExpiresAt.IsZero() {
		return Receipt{}, ErrReceiptIssue
	}
	return Receipt{Token: token, ExpiresAt: out.ExpiresAt}, nil
}

type receiptRow struct {
	Hash        *string
	ExpiresAt   *time.Time
	UsedAt      *time.Time
	DatabaseNow time.Time
}

// CheckReceipt is an inexpensive precheck before any remote reachability test.
// It does NOT consume the receipt. Call ConsumeReceipt again in the existing
// atomic confirmation transaction after a real connection check succeeds.
func CheckReceipt(ctx context.Context, db *gorm.DB, jobID int64, token string) error {
	return checkReceipt(ctx, db, jobID, token, false)
}

func checkReceipt(ctx context.Context, db *gorm.DB, jobID int64, token string, lock bool) error {
	if db == nil || jobID <= 0 || !validTokenShape(token) {
		return ErrReceiptInvalid
	}
	query := `SELECT confirm_token_hash AS hash,
		confirm_token_expires_at AS expires_at,confirm_token_used_at AS used_at,
		clock_timestamp() AS database_now
		FROM hardening_jobs WHERE id=? AND status::text IN ('pending','staging','verifying')
		AND batch15_windows_manual(os_type::text,mode::text)`
	if lock {
		query += " FOR UPDATE"
	}
	var row receiptRow
	result := quiet(db, ctx).Raw(query, jobID).Scan(&row)
	if result.Error != nil {
		return errors.New("confirmation receipt check failed")
	}
	if result.RowsAffected != 1 || row.Hash == nil || row.ExpiresAt == nil || row.UsedAt != nil ||
		!row.DatabaseNow.Before(*row.ExpiresAt) || !verifyHash(token, *row.Hash) {
		return ErrReceiptInvalid
	}
	return nil
}

// ConsumeReceipt must run inside the same transaction that transitions the
// locked job to confirmed, synchronizes the asset port and encrypts/writes the
// credential. The migration's deferred trigger rejects premature consumption.
func ConsumeReceipt(ctx context.Context, tx *gorm.DB, jobID int64, token string) error {
	if err := checkReceipt(ctx, tx, jobID, token, true); err != nil {
		return err
	}
	result := quiet(tx, ctx).Exec(`UPDATE hardening_jobs
		SET confirm_token_used_at=statement_timestamp()
		WHERE id=? AND confirm_token_used_at IS NULL
		  AND confirm_token_expires_at > statement_timestamp()
		  AND status::text IN ('pending','staging','verifying')
		  AND batch15_windows_manual(os_type::text,mode::text)`, jobID)
	if result.Error != nil {
		return errors.New("confirmation receipt consumption failed")
	}
	if result.RowsAffected != 1 {
		return ErrReceiptInvalid
	}
	return nil
}

// WindowsConfirmFunction is added to the existing generated script, not stored
// in the database. The -Confirm branch calls it while holding the SAME lock
// as the watchdog, after verifying the staged RDP configuration. The scheduled
// task identity comes from that existing script, not user input.
func WindowsConfirmFunction(token string) (string, error) {
	if !validTokenShape(token) {
		return "", ErrReceiptInvalid
	}
	// The token is canonical base64url, never arbitrary PowerShell syntax.
	const template = `function Complete-Batch15ManualConfirm {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory=$true)][ValidateNotNullOrEmpty()][string]$TaskName,
        [ValidateNotNullOrEmpty()][string]$TaskPath = '\'
    )
    $ErrorActionPreference = 'Stop'
    $tasks = @(Get-ScheduledTask -ErrorAction Stop | Where-Object { $_.TaskName -ceq $TaskName -and $_.TaskPath -ceq $TaskPath })
    if ($tasks.Count -ne 1) { throw 'Rollback task missing or ambiguous; no receipt emitted.' }
    $task = $tasks[0]
    if ([string]$task.State -ne 'Ready') { throw 'Rollback task is not Ready; no receipt emitted.' }
    $info = Get-ScheduledTaskInfo -InputObject $task -ErrorAction Stop
    if ($info.NextRunTime -le (Get-Date)) { throw 'Rollback deadline passed; no receipt emitted.' }
    Unregister-ScheduledTask -InputObject $task -Confirm:$false -ErrorAction Stop
    $remaining = @(Get-ScheduledTask -ErrorAction Stop | Where-Object { $_.TaskName -ceq $TaskName -and $_.TaskPath -ceq $TaskPath })
    if ($remaining.Count -ne 0) { throw 'Rollback task removal was not verified; no receipt emitted.' }
    Write-Output 'SKYHARDEN_CONFIRM_TOKEN=__TOKEN__'
}
`
	return strings.Replace(template, "__TOKEN__", token, 1), nil
}

// ParseCopiedReceipt permits copying the whole printed line or just its token.
// The browser should send only the canonical token, never log it.
func ParseCopiedReceipt(value string) (string, error) {
	token := strings.TrimSpace(value)
	token = strings.TrimPrefix(token, "SKYHARDEN_CONFIRM_TOKEN=")
	if !validTokenShape(token) {
		return "", fmt.Errorf("%w", ErrReceiptInvalid)
	}
	return token, nil
}
