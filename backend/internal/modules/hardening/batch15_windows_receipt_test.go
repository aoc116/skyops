package hardening

import (
	"context"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"gorm.io/gorm"
)

func TestManualScriptRejectsMissingMarkers(t *testing.T) {
	for _, value := range []string{
		"param([switch]$Confirm)",
		receiptFunctionMarker,
		receiptFunctionMarker + "\n" + receiptFunctionMarker + "\n" + receiptConfirmMarker,
		receiptConfirmMarker + "\n" + receiptFunctionMarker,
	} {
		if _, err := IssueBatch15ManualScript(context.Background(), nil, 1, value); err == nil {
			t.Fatal("invalid script template accepted")
		}
	}
}

func TestMalformedReceiptSkipsVerification(t *testing.T) {
	called := false
	verify := func(context.Context) error { called = true; return nil }
	finalize := func(context.Context, *gorm.DB) error { called = true; return nil }
	if err := ConfirmBatch15Manual(context.Background(), &gorm.DB{}, 1, "fake", verify, finalize); err != batch15.ErrReceiptInvalid || called {
		t.Fatal("malformed receipt triggered remote probe or writeback")
	}
}
