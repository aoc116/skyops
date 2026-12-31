package batch15

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func fixture(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	open := func(dsn string) *gorm.DB {
		db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal("cannot connect to PostgreSQL test database")
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	admin := open(dsn)
	random, err := randomID(12)
	if err != nil {
		t.Fatal(err)
	}
	schema := "batch15_test_" + random
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db := open(u.String())
	var actual string
	if err := db.Raw("SELECT current_schema()").Scan(&actual).Error; err != nil || actual != schema {
		t.Fatal("schema isolation failed")
	}
	mustExec(t, db, `CREATE TABLE hardening_policies (
		id BIGSERIAL PRIMARY KEY,scope TEXT NOT NULL,group_name TEXT,is_default BOOLEAN NOT NULL DEFAULT FALSE,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	);
	CREATE TABLE asset_groups (id BIGSERIAL PRIMARY KEY,name TEXT UNIQUE NOT NULL,description TEXT,color TEXT,
		sort_order INT NOT NULL DEFAULT 0,created_at TIMESTAMPTZ DEFAULT now(),updated_at TIMESTAMPTZ DEFAULT now());
	CREATE TABLE assets (id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL,code TEXT UNIQUE NOT NULL,type TEXT NOT NULL,
		host TEXT NOT NULL,port INT NOT NULL,group_id BIGINT REFERENCES asset_groups(id) ON DELETE SET NULL,
		credential_id BIGINT,deleted_at TIMESTAMPTZ);
	CREATE TABLE credentials (id BIGSERIAL PRIMARY KEY,name TEXT NOT NULL,status SMALLINT NOT NULL DEFAULT 1,credential_type TEXT NOT NULL DEFAULT 'ssh_password',
		asset_id BIGINT REFERENCES assets(id),deleted_at TIMESTAMPTZ);
	CREATE TABLE hardening_jobs (id BIGSERIAL PRIMARY KEY,asset_id BIGINT NOT NULL REFERENCES assets(id),
		os_type TEXT NOT NULL,mode TEXT NOT NULL,status TEXT NOT NULL,target_port INT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		synced_to_asset BOOLEAN,synced_to_credentials BOOLEAN);
	CREATE TABLE batch15_test_audit (action TEXT NOT NULL,resource_id TEXT NOT NULL);
	INSERT INTO assets(name,code,type,host,port) VALUES ('first','existing','server','EXAMPLE.ORG.',22),
		('second','existing2','rdp_server','192.0.2.22',3389),('third','existing3','server','[2001:db8::1]',22);
	INSERT INTO asset_groups(name) VALUES ('G');
	INSERT INTO credentials(name,status) VALUES ('root',1),('disabled',0),('ambiguous',1),('ambiguous',1);
	INSERT INTO hardening_policies(scope,group_name,is_default) VALUES
		('global',NULL,true),('global',NULL,false),('global',NULL,false),('group','G',true),('group','G',false);`)
	path := filepath.Join("..", "..", "..", "migrations", "000012_batch15_security_import.sql")
	migration, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(migration)).Error }); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func mustExec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *gorm.DB, query string, args ...any) int64 {
	t.Helper()
	var value int64
	if err := db.Raw(query, args...).Scan(&value).Error; err != nil {
		t.Fatal(err)
	}
	return value
}

func testActor() security.AuditRecord {
	id := int64(1)
	return security.AuditRecord{UserID: &id, Username: "admin"}
}

func testAudit(ctx context.Context, tx *gorm.DB, record security.AuditRecord) error {
	return tx.WithContext(ctx).Exec("INSERT INTO batch15_test_audit VALUES (?,?)", record.Action, record.ResourceID).Error
}

func rejectAudit(context.Context, *gorm.DB, security.AuditRecord) error {
	return errors.New("audit rejected")
}

func TestDefaultPolicyPostgres(t *testing.T) {
	db := fixture(t)
	ctx := context.Background()
	if _, err := SetDefaultPolicy(ctx, db, 2, testActor(), testAudit); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM hardening_policies WHERE id=2 AND is_default") != 1 {
		t.Fatal("target not default")
	}
	if err := db.Exec("UPDATE hardening_policies SET is_default=true WHERE id=1").Error; err == nil {
		t.Fatal("database allowed two global defaults")
	}
	var wg sync.WaitGroup
	out := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			_, err := SetDefaultPolicy(ctx, db, id, testActor(), testAudit)
			out <- err
		}(int64(i%3 + 1))
	}
	wg.Wait()
	close(out)
	for err := range out {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count(t, db, "SELECT count(*) FROM hardening_policies WHERE batch15_scope_key='global' AND is_default") != 1 ||
		count(t, db, "SELECT count(*) FROM hardening_policies WHERE id=4 AND is_default") != 1 {
		t.Fatal("scope exclusivity violated")
	}
	if _, err := SetDefaultPolicy(ctx, db, 5, testActor(), rejectAudit); err == nil {
		t.Fatal("audit failure ignored")
	}
	if count(t, db, "SELECT count(*) FROM hardening_policies WHERE id=4 AND is_default") != 1 ||
		count(t, db, "SELECT count(*) FROM batch15_test_audit") != 9 {
		t.Fatal("audit rollback failed")
	}
}

func newManualJob(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var id int64
	r := db.Raw("INSERT INTO hardening_jobs(asset_id,os_type,mode,status,target_port) VALUES(2,'windows','manual','verifying',3390) RETURNING id").Scan(&id)
	if r.Error != nil || id <= 0 {
		t.Fatalf("job insert failed: %v", r.Error)
	}
	return id
}

func issue(t *testing.T, db *gorm.DB, job int64) Receipt {
	t.Helper()
	var receipt Receipt
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		receipt, err = IssueReceipt(context.Background(), tx, job)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestReceiptPostgres(t *testing.T) {
	db := fixture(t)
	ctx := context.Background()
	job := newManualJob(t, db)
	receipt := issue(t, db, job)
	if err := CheckReceipt(ctx, db, job, receipt.Token); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM hardening_jobs WHERE id=? AND confirm_token_hash=? AND confirm_token_used_at IS NULL", job, receipt.Token) != 0 {
		t.Fatal("plaintext receipt stored")
	}
	if err := db.Exec("UPDATE hardening_jobs SET status='confirmed' WHERE id=?", job).Error; err == nil {
		t.Fatal("legacy manual confirmation accepted without receipt")
	}
	if err := db.Exec("UPDATE hardening_jobs SET target_port=3391 WHERE id=?", job).Error; err == nil {
		t.Fatal("issued target port changed")
	}
	wrong, _, err := NewToken()
	if err != nil || !errors.Is(CheckReceipt(ctx, db, job, wrong), ErrReceiptInvalid) {
		t.Fatal("incorrect token accepted")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return ConsumeReceipt(ctx, tx, job, receipt.Token) }); err == nil {
		t.Fatal("receipt consumed without confirmation")
	}
	// A failed encrypted writeback must roll consumption back.
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := ConsumeReceipt(ctx, tx, job, receipt.Token); err != nil {
			return err
		}
		return errors.New("writeback failed")
	}); err == nil || CheckReceipt(ctx, db, job, receipt.Token) != nil {
		t.Fatal("failed transaction burned the receipt")
	}
	confirm := func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := ConsumeReceipt(ctx, tx, job, receipt.Token); err != nil {
				return err
			}
			if err := tx.Exec("UPDATE assets SET port=3390 WHERE id=2").Error; err != nil {
				return err
			}
			return tx.Exec("UPDATE hardening_jobs SET status='confirmed',synced_to_asset=true,synced_to_credentials=true WHERE id=?", job).Error
		})
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- confirm() }()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrReceiptInvalid) {
			t.Fatal(err)
		}
	}
	if success != 1 || !errors.Is(CheckReceipt(ctx, db, job, receipt.Token), ErrReceiptInvalid) ||
		count(t, db, "SELECT count(*) FROM hardening_jobs WHERE id=? AND status='confirmed' AND confirm_token_used_at IS NOT NULL", job) != 1 {
		t.Fatal("receipt replay or confirmation race")
	}
	expired := newManualJob(t, db)
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "UPDATE hardening_jobs SET confirm_token_hash=?,confirm_token_expires_at=now()-interval '1 second' WHERE id=?", hash, expired)
	if !errors.Is(CheckReceipt(ctx, db, expired, token), ErrReceiptInvalid) {
		t.Fatal("expired receipt accepted")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return ConsumeReceipt(ctx, tx, expired, token) }); !errors.Is(err, ErrReceiptInvalid) {
		t.Fatal("expired receipt consumed")
	}
}

func TestLatestPostgres(t *testing.T) {
	db := fixture(t)
	mustExec(t, db, `INSERT INTO hardening_jobs(asset_id,os_type,mode,status,target_port,created_at,synced_to_asset,synced_to_credentials)
	VALUES(1,'linux','auto','failed',2222,'2026-01-01',false,false),
	(1,'linux','auto','confirmed',2223,'2026-01-02',true,true),
	(1,'linux','auto','rolled_back',2224,'2026-01-02',false,false),
	(2,'windows','auto','confirmed',3390,'2026-01-03',true,true)`)
	authorize := func(_ context.Context, _ int64, ids []int64) ([]int64, error) { return ids, nil }
	got, err := LatestJobs(context.Background(), db, 1, []int64{2, 1, 3, 1}, authorize)
	if err != nil || len(got.Items) != 3 {
		t.Fatalf("latest batch failed: %v", err)
	}
	j1, j2 := got.Items[1].Latest, got.Items[0].Latest
	if j1 == nil || j2 == nil || j1.Status != "rolled_back" || j1.TargetPort == nil || *j1.TargetPort != 2224 ||
		j2.Synced == nil || !*j2.Synced || got.Items[2].Latest != nil {
		t.Fatal("latest tie-breaking or sync aggregation incorrect")
	}
	deny := func(context.Context, int64, []int64) ([]int64, error) { return []int64{1}, nil }
	if _, err := LatestJobs(context.Background(), db, 1, []int64{1, 2}, deny); !errors.Is(err, ErrForbidden) {
		t.Fatal("unauthorized job data returned")
	}
}

func testCreate(ctx context.Context, tx *gorm.DB, row ImportInsert) (int64, error) {
	var id int64
	r := tx.WithContext(ctx).Raw("INSERT INTO assets(name,code,type,host,port,group_id,credential_id) VALUES(?,?,?,?,?,?,?) RETURNING id",
		row.Asset.Name, row.Code, row.Asset.Type, row.Asset.Host, row.Asset.Port, row.GroupID, row.CredentialID).Scan(&id)
	if r.Error != nil {
		return 0, r.Error
	}
	if row.Asset.Name == "fail" {
		return 0, errors.New("injected row failure")
	}
	if row.CredentialID != nil {
		if err := tx.Exec("UPDATE credentials SET asset_id=? WHERE id=?", id, *row.CredentialID).Error; err != nil {
			return 0, err
		}
	}
	return id, nil
}

func TestImportPostgres(t *testing.T) {
	db := fixture(t)
	ctx := context.Background()
	service := NewImportService(db, testCreate, testAudit)
	req := ImportRequest{Text: "existing,example.org,22,server\nv6,2001:0db8::1,22,server\nnew,192.0.2.40,22,server,G,root\nwin,192.0.2.41,3389,windows,NewGroup\nfail,192.0.2.42,22,server,NotCreated\nbad,192.0.2.43,22,server,G,disabled",
		DryRun: true, SkipDuplicates: true, AutoCreateGroups: true}
	if _, err := service.Run(ctx, testActor(), req, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("credential access bypass")
	}
	preview, err := service.Run(ctx, testActor(), req, true)
	if err != nil || preview.Valid != 3 || preview.Duplicate != 2 || preview.Invalid != 1 {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if count(t, db, "SELECT count(*) FROM assets") != 3 || count(t, db, "SELECT count(*) FROM asset_groups") != 1 ||
		count(t, db, "SELECT count(*) FROM batch15_test_audit") != 0 {
		t.Fatal("dry run performed writes")
	}
	req.DryRun = false
	actual, err := service.Run(ctx, testActor(), req, true)
	if err != nil || actual.Success != 2 || actual.Skipped != 2 || actual.Failed != 2 {
		t.Fatalf("commit: %+v, %v", actual, err)
	}
	if count(t, db, "SELECT count(*) FROM assets") != 5 ||
		count(t, db, "SELECT count(*) FROM credentials WHERE name='root' AND asset_id IS NOT NULL") != 1 ||
		count(t, db, "SELECT count(*) FROM asset_groups WHERE name='NotCreated'") != 0 ||
		count(t, db, "SELECT count(*) FROM assets WHERE type='rdp_server' AND group_id=(SELECT id FROM asset_groups WHERE name='NewGroup')") != 1 ||
		count(t, db, "SELECT count(*) FROM batch15_test_audit WHERE action='assets.batch_import'") != 1 {
		t.Fatal("asset/group/credential/audit writeback inconsistent")
	}
	repeated, err := service.Run(ctx, testActor(), req, true)
	if err != nil || repeated.Success != 0 || repeated.Skipped != 4 {
		t.Fatalf("repeat: %+v %v", repeated, err)
	}
	req.SkipDuplicates = false
	noSkip, err := service.Run(ctx, testActor(), ImportRequest{Text: "x,example.org,22,server", SkipDuplicates: false}, true)
	if err != nil || noSkip.Failed != 1 || noSkip.Success != 0 {
		t.Fatal("duplicate policy ignored")
	}
	badAudit := NewImportService(db, testCreate, rejectAudit)
	if _, err := badAudit.Run(ctx, testActor(), ImportRequest{Text: "newer,192.0.2.99,22,server,AuditRollback", AutoCreateGroups: true}, true); err == nil {
		t.Fatal("audit failure ignored")
	}
	if count(t, db, "SELECT count(*) FROM asset_groups WHERE name='AuditRollback'") != 0 ||
		count(t, db, "SELECT count(*) FROM assets WHERE host='192.0.2.99'") != 0 {
		t.Fatal("batch did not roll back on audit failure")
	}
}

func TestConcurrentImportsPostgres(t *testing.T) {
	db := fixture(t)
	service := NewImportService(db, testCreate, testAudit)
	var wg sync.WaitGroup
	results := make(chan ImportResponse, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := service.Run(context.Background(), testActor(), ImportRequest{Text: "parallel,192.0.2.123,22,server", SkipDuplicates: true}, true)
			results <- r
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	success, skipped := 0, 0
	for r := range results {
		success += r.Success
		skipped += r.Skipped
	}
	if success != 1 || skipped != 1 || count(t, db, "SELECT count(*) FROM assets WHERE host='192.0.2.123'") != 1 {
		t.Fatal("concurrent import created duplicate")
	}
}
