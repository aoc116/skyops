package credentials

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/production"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

func TestSecondaryPasswordAndGuard(t *testing.T) {
	for _, v := range []string{"12345", strings.Repeat("a", 129)} {
		if _, err := security.HashSecondaryPassword(v); err == nil {
			t.Fatal("invalid password length accepted")
		}
	}
	for _, v := range []string{"测试", strings.Repeat("a", 128)} {
		hash, err := security.HashSecondaryPassword(v)
		if err != nil || !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
			t.Fatal("incorrect hash parameters")
		}
		if ok, err := security.VerifySecondaryPassword(v, hash); !ok || err != nil {
			t.Fatal("verification failed")
		}
		if ok, _ := security.VerifySecondaryPassword("wrong-password", hash); ok {
			t.Fatal("incorrect password accepted")
		}
		b, err := json.Marshal(models.User{SecondaryPasswordHash: hash})
		if err != nil || bytes.Contains(b, []byte(hash)) {
			t.Fatal("hash disclosed")
		}
	}
	g := security.NewSecondaryGuard()
	for i := 0; i < 10; i++ {
		finish := g.Begin(1)
		if finish == nil || g.Begin(1) != nil {
			t.Fatal("attempt reservation failed")
		}
		finish(true)
	}
	if g.Begin(1) != nil {
		t.Fatal("minute limit bypassed")
	}
	for i := 0; i < 5; i++ {
		finish := g.Begin(2)
		if finish == nil {
			t.Fatal("unexpected lock")
		}
		finish(false)
	}
	if g.Begin(2) != nil {
		t.Fatal("backoff missing")
	}
}
func TestReadOnlyRevealAAD(t *testing.T) {
	enc, err := security.NewAESGCM(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{encryptor: enc}
	for _, tc := range []struct {
		bound, aad int64
		allow      bool
	}{{0, 0, true}, {7, 7, true}, {7, 0, true}, {7, 8, false}} {
		item := models.Credential{ID: 8, CredentialType: "ssh_private_key", KeyVersion: 1}
		if tc.bound != 0 {
			item.AssetID = &tc.bound
		}
		secret := []byte("test\nkey\n")
		item.Ciphertext, item.Nonce, err = enc.Encrypt(secret, security.EncryptionContext{CredentialID: 8, AssetID: tc.aad, CredentialType: item.CredentialType, KeyVersion: 1})
		if err != nil {
			t.Fatal(err)
		}
		cipher, nonce := bytes.Clone(item.Ciphertext), bytes.Clone(item.Nonce)
		plain, e := s.revealSecret(&item)
		if (e == nil) != tc.allow || tc.allow && !bytes.Equal(plain, secret) || !bytes.Equal(cipher, item.Ciphertext) || !bytes.Equal(nonce, item.Nonce) {
			t.Fatal("invalid read-only decryption")
		}
	}
}

func TestSecondaryMigrationSplitter(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid test DSN")
	}
	ctx := context.Background()
	admin, err := production.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var suffix [12]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "test_secondary_" + hex.EncodeToString(suffix[:])
	if err = admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := production.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var active string
	if db.Raw("SELECT current_schema()").Scan(&active).Error != nil || active != schema {
		t.Fatal("test isolation failed")
	}
	if err = db.Exec("CREATE TABLE users(id int PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO users VALUES(1)").Error; err != nil {
		t.Fatal(err)
	}
	name := "000014_secondary_operation_password.sql"
	data, err := os.ReadFile(filepath.Join("../../../migrations", name))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, file := range []string{name, "000015_idempotence_test.sql"} {
		if err = os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
			t.Fatal(err)
		}
		if err = database.Migrate(ctx, db, dir); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if db.Raw("SELECT count(*) FROM users WHERE secondary_password_hash='' AND secondary_password_updated_at IS NULL").Scan(&count).Error != nil || count != 1 {
		t.Fatal("incorrect migration defaults")
	}
}
