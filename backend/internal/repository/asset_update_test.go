package repository

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the real GORM update callback without opening a network connection.
func TestAssetUpdateSerializedFields(t *testing.T) {
	for _, tc := range []struct {
		name               string
		group              bool
		tags               []string
		meta               map[string]any
		wantTags, wantMeta string
	}{
		{"nil", false, nil, nil, "[]", "{}"},
		{"empty", true, []string{}, map[string]any{}, "[]", "{}"},
		{"filled", false, []string{"prod", "hk"}, map[string]any{"os": "linux"}, `["prod","hk"]`, `{"os":"linux"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=test dbname=test sslmode=disable"}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			if err != nil {
				t.Fatal(err)
			}
			called := false
			err = db.Callback().Update().After("gorm:update").Register("test:inspect_asset", func(tx *gorm.DB) {
				called = true
				sql := tx.Statement.SQL.String()
				if strings.Contains(sql, `"group_id"=`) != tc.group || strings.Contains(sql, `"credential_id"=`) || strings.Contains(sql, `"last_metrics"=`) {
					t.Errorf("unexpected update columns: %s", sql)
				}
				values := map[string]bool{}
				for _, arg := range tx.Statement.Vars {
					if v, ok := arg.(driver.Valuer); ok {
						raw, err := v.Value()
						if err != nil {
							t.Error(err)
						}
						if s, ok := raw.(string); ok {
							values[s] = true
						}
					}
				}
				if !values[tc.wantTags] || !values[tc.wantMeta] {
					t.Errorf("missing serialized parameters: %v", values)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			a := &models.Asset{ID: 18, Tags: tc.tags, Metadata: tc.meta}
			if err := NewAssetRepository(db).UpdateFields(context.Background(), a, tc.group); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("update callback not run")
			}
		})
	}
}
