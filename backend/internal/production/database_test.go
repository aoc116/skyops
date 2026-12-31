package production

import (
	"strings"
	"testing"
)

func TestTransactionBody(t *testing.T) {
	tests := []struct {
		name, sql string
		wantError bool
	}{
		{"plain", "CREATE TABLE a(id bigint);", false},
		{"wrapped", "-- legacy wrapper\nBEGIN; CREATE TABLE a(id bigint); COMMIT; -- done", false},
		{"procedure", "DO $$ BEGIN RAISE NOTICE 'commit;'; END; $$;", false},
		{"nested comment", "/* BEGIN; /* COMMIT; */ */ SELECT 'rollback;';", false},
		{"escape", "SELECT E'one\\'two;';", false},
		{"rollback", "CREATE TABLE a(id bigint); ROLLBACK;", true},
		{"partial", "BEGIN; SELECT 1;", true},
		{"multiple", "BEGIN; SELECT 1; COMMIT; BEGIN; SELECT 2; COMMIT;", true},
		{"unclosed", "DO $$ SELECT 1;", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := transactionBody(test.sql)
			if (err != nil) != test.wantError {
				t.Fatalf("transactionBody error = %v, want error %t", err, test.wantError)
			}
			if test.name == "wrapped" && strings.Contains(body, "COMMIT") {
				t.Fatal("outer transaction was not removed")
			}
		})
	}
}
