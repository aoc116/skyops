package batch15

import "testing"

func TestImportRejectsSpreadsheetFormulaPrefix(t *testing.T) {
	rows, err := ParseImport("=cmd,10.0.0.8,22,server\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != "invalid" {
		t.Fatalf("formula name should be invalid: %+v", rows)
	}
}
