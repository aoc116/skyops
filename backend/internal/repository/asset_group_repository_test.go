package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openGroupTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := os.Getenv("ASSET_GROUP_TEST_DSN")
	if dsn == "" {
		dsn = "postgres://xiagao:xiagao@127.0.0.1:5432/xiagao?sslmode=disable"
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	if err := sqlDB.Ping(); err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}

	migrations := filepath.Join("..", "..", "migrations")
	if err := database.Migrate(context.Background(), db, migrations); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db
}

func TestDeleteGroupMovesAssetsToUngrouped(t *testing.T) {
	db := openGroupTestDB(t)
	repo := NewAssetGroupRepository(db)
	ctx := context.Background()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	group := &models.AssetGroup{Name: "delete-group-" + suffix, Color: "#3478f6"}
	if err := repo.Create(ctx, group); err != nil {
		t.Fatalf("create group: %v", err)
	}

	asset := models.Asset{
		Name:     "group-delete-asset",
		Code:     "group-delete-" + suffix,
		Type:     models.AssetTypeServer,
		Metadata: map[string]any{},
		Tags:     []string{},
		Status:   models.AssetStatusEnabled,
		GroupID:  &group.ID,
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatalf("create asset: %v", err)
	}

	audited := false
	err := repo.DeleteWithAudit(ctx, group.ID, func(tx *gorm.DB, moved int64) error {
		if moved != 1 {
			t.Fatalf("moved = %d, want 1", moved)
		}
		audited = true
		return tx.Exec(
			`INSERT INTO audit_logs (action, resource_type, resource_id, request_data, result) VALUES (?, ?, ?, '{}'::jsonb, ?)`,
			"asset_group.delete",
			"asset_group",
			"1",
			"success",
		).Error
	})
	if err != nil {
		t.Fatalf("delete group: %v", err)
	}
	if !audited {
		t.Fatal("audit callback was not called")
	}

	var stored models.Asset
	if err := db.First(&stored, asset.ID).Error; err != nil {
		t.Fatalf("asset missing after group delete: %v", err)
	}
	if stored.GroupID != nil {
		t.Fatalf("asset group_id = %v, want nil", stored.GroupID)
	}

	if _, err := repo.GetByID(ctx, group.ID); !errors.Is(err, ErrAssetGroupNotFound) {
		t.Fatalf("group still present: %v", err)
	}
}

func TestDeleteGroupRollsBackWhenAuditFails(t *testing.T) {
	db := openGroupTestDB(t)
	repo := NewAssetGroupRepository(db)
	ctx := context.Background()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	group := &models.AssetGroup{Name: "rollback-group-" + suffix, Color: "#3478f6"}
	if err := repo.Create(ctx, group); err != nil {
		t.Fatalf("create group: %v", err)
	}

	asset := models.Asset{
		Name:     "group-rollback-asset",
		Code:     "group-rollback-" + suffix,
		Type:     models.AssetTypeServer,
		Metadata: map[string]any{},
		Tags:     []string{},
		Status:   models.AssetStatusEnabled,
		GroupID:  &group.ID,
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatalf("create asset: %v", err)
	}

	err := repo.DeleteWithAudit(ctx, group.ID, func(tx *gorm.DB, moved int64) error {
		return errors.New("audit failed")
	})
	if err == nil {
		t.Fatal("expected audit failure")
	}

	if _, err := repo.GetByID(ctx, group.ID); err != nil {
		t.Fatalf("group was deleted despite audit failure: %v", err)
	}

	var stored models.Asset
	if err := db.First(&stored, asset.ID).Error; err != nil {
		t.Fatalf("reload asset: %v", err)
	}
	if stored.GroupID == nil || *stored.GroupID != group.ID {
		t.Fatalf("asset group changed after rollback: %v", stored.GroupID)
	}
}

func TestBatchMoveRollsBackWhenAssetMissing(t *testing.T) {
	db := openGroupTestDB(t)
	repo := NewAssetGroupRepository(db)
	ctx := context.Background()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	group := &models.AssetGroup{Name: "move-group-" + suffix, Color: "#20a879"}
	if err := repo.Create(ctx, group); err != nil {
		t.Fatalf("create group: %v", err)
	}

	asset := models.Asset{
		Name:     "group-move-asset",
		Code:     "group-move-" + suffix,
		Type:     models.AssetTypeServer,
		Metadata: map[string]any{},
		Tags:     []string{},
		Status:   models.AssetStatusEnabled,
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatalf("create asset: %v", err)
	}

	_, err := repo.MoveAssets(ctx, []int64{asset.ID, 9_000_000_001}, &group.ID)
	if !errors.Is(err, ErrAssetGroupAssetsNotFound) {
		t.Fatalf("move error = %v, want missing asset", err)
	}

	var stored models.Asset
	if err := db.First(&stored, asset.ID).Error; err != nil {
		t.Fatalf("reload asset: %v", err)
	}
	if stored.GroupID != nil {
		t.Fatalf("partial move committed: group_id = %v", stored.GroupID)
	}

	moved, err := repo.MoveAssets(ctx, []int64{asset.ID}, &group.ID)
	if err != nil {
		t.Fatalf("move asset: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1", moved)
	}

	if err := db.First(&stored, asset.ID).Error; err != nil {
		t.Fatalf("reload moved asset: %v", err)
	}
	if stored.GroupID == nil || *stored.GroupID != group.ID {
		t.Fatalf("asset was not moved: %v", stored.GroupID)
	}
}
