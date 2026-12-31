package monitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("unable to connect to test PostgreSQL")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	return db
}

// Fixture test for this module's actual SQL, not a replacement for the
// Batch 13 real migrations smoke test. Only a random test schema is mutated.
func TestMonitorSQLStoreIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	schema := "monitor_test_" + hex.EncodeToString(random)
	admin := openTestDB(t, dsn)
	if err := admin.WithContext(ctx).Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, c := context.WithTimeout(context.Background(), 30*time.Second)
		defer c()
		if err := admin.WithContext(cleanup).Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db := openTestDB(t, u.String()).WithContext(ctx)
	var actual string
	if err := db.Raw("SELECT current_schema()").Scan(&actual).Error; err != nil || actual != schema {
		t.Fatal("test schema isolation failed")
	}
	baseline := `CREATE TABLE asset_groups (
		id BIGINT PRIMARY KEY,name TEXT NOT NULL,color TEXT,sort_order INT NOT NULL DEFAULT 0
	);
	CREATE TABLE assets (
		id BIGINT PRIMARY KEY,name TEXT NOT NULL,type TEXT NOT NULL,provider TEXT,
		metadata JSONB NOT NULL DEFAULT '{}'::jsonb,status SMALLINT NOT NULL DEFAULT 1,
		group_id BIGINT REFERENCES asset_groups(id) ON DELETE SET NULL,
		deleted_at TIMESTAMPTZ,last_health_status TEXT,last_health_check_at TIMESTAMPTZ,
		last_latency_ms BIGINT,last_metrics JSONB,last_metrics_at TIMESTAMPTZ
	);
	CREATE TABLE relay_nodes (
		id BIGINT PRIMARY KEY,name TEXT NOT NULL,region TEXT,enabled BOOLEAN NOT NULL,
		status TEXT,latency_ms BIGINT,last_probe_at TIMESTAMPTZ
	);
	INSERT INTO asset_groups VALUES (1,'group A','#409eff',0);
	INSERT INTO assets(id,name,type,provider,metadata,group_id,last_health_status,last_health_check_at,last_metrics,last_metrics_at)
	VALUES (1,'Linux','server','ssh','{"os_type":"linux"}',1,'healthy',now(),
	'{"cpu_usage_percent":97,"cpu_cores":4,"load_1m":8,"mem_usage_percent":87,"disk_usage_percent":66,"net_rx_mbps":12,"net_tx_mbps":4}',now()),
	(2,'Windows','rdp_server','rdp','{"os_type":"windows"}',1,'healthy',now(),'{"cpu_usage_percent":99}',now()),
	(3,'Panel','panel','bt','{}',NULL,'unknown',NULL,NULL,NULL);
	INSERT INTO assets(id,name,type,status) VALUES (4,'disabled','server',0);
	INSERT INTO assets(id,name,type,deleted_at) VALUES (5,'deleted','server',now());
	INSERT INTO relay_nodes VALUES (1,'relay1','local',true,'online',15,now()),
	(2,'relay2','local',true,'offline',NULL,now()),
	(3,'disabled','local',false,'offline',NULL,now());`
	if err := db.Exec(baseline).Error; err != nil {
		t.Fatal(err)
	}
	migration := filepath.Join("..", "..", "..", "migrations", "000011_monitor_settings.sql")
	data, err := os.ReadFile(migration)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec(string(data)).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := NewSQLStore(db)
	cfg, err := store.GetSettings(ctx)
	if err != nil || cfg.AssetProbeIntervalSec != 120 || cfg.MaxConcurrency != 8 || cfg.RelayLatencyAlertMS != 300 {
		t.Fatalf("default settings: %v", err)
	}
	cfg.Enabled = false
	cfg.MaxConcurrency = 2
	if s, err := store.UpdateSettings(ctx, cfg.SettingsInput); err != nil || s.Enabled || s.MaxConcurrency != 2 {
		t.Fatalf("settings update: %v", err)
	}
	targets, err := store.ListTargets(ctx, AssetKind)
	if err != nil || len(targets) != 3 || targets[0].Platform != Linux || targets[1].Platform != Windows {
		t.Fatalf("asset targets: %v", err)
	}
	relays, err := store.ListTargets(ctx, RelayKind)
	if err != nil || len(relays) != 2 {
		t.Fatalf("relay targets: %v", err)
	}
	now := time.Now().UTC()
	if err := store.SaveProbe(ctx, targets[0], Outcome{State: Online, CheckedAt: now, LatencyMS: int64p(7)}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProbe(ctx, targets[0], Outcome{State: Offline, CheckedAt: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProbe(ctx, relays[0], Outcome{State: Online, CheckedAt: now, LatencyMS: int64p(11)}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkSweep(ctx, AssetKind, now); err != nil {
		t.Fatal(err)
	}
	snap, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Assets) != 3 || len(snap.Relays) != 2 || len(snap.Groups) != 1 ||
		snap.Assets[0].State != Online || snap.Assets[0].LatencyMS == nil || *snap.Assets[0].LatencyMS != 7 ||
		snap.Assets[1].Metrics != nil || snap.Assets[0].Metrics == nil ||
		snap.Settings.LastAssetSweepAt == nil || snap.Relays[0].LatencyMS == nil || *snap.Relays[0].LatencyMS != 11 {
		t.Fatal("SQL snapshot or latest probe merge is incorrect")
	}
	aggregate := Aggregate(snap, now)
	if aggregate.Assets.Total != 3 || aggregate.Top.LinuxFreshCount != 1 ||
		len(aggregate.Top.CPU) != 1 || aggregate.Top.CPU[0].AssetID != 1 {
		t.Fatal("SQL-derived aggregation is incorrect")
	}
	// Hard deletion cascades only the tiny monitor state row.
	if err := db.Exec("DELETE FROM assets WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("monitor_asset_results").Where("asset_id=?", 1).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("monitor result did not cascade")
	}
}
