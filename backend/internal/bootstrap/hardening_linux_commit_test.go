package bootstrap

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/google/uuid"
)

func TestLinuxHardeningAtomicPassword(t *testing.T) {
	server, api, _ := newSmokeSession(t)
	db := server.db
	enc, err := security.NewAESGCM(randomBytes(t, 32))
	if err != nil {
		t.Fatal(err)
	}
	c := hardeningCommitter{db: db, encryptor: enc}
	for _, kind := range []string{"ssh_password", "ssh_private_key"} {
		t.Run(kind, func(t *testing.T) {
			key := kind == "ssh_private_key"
			cid := objectID(t, api.request(http.MethodPost, "/api/v1/credentials", map[string]any{"name": kind, "credential_type": kind, "username": "root", "secret": "Mock-Existing-Secret-23!"}))
			aid := objectID(t, api.request(http.MethodPost, "/api/v1/assets", map[string]any{"name": kind, "code": kind, "type": "server", "provider": "ssh", "host": map[bool]string{true: "192.0.2.12", false: "192.0.2.13"}[key], "port": 22, "credential_id": cid, "metadata": map[string]any{"os_type": "linux", "protocol": "ssh"}, "tags": []string{"test"}}))
			if err := db.Model(&models.Credential{}).Where("id = ?", cid).Update("asset_id", aid).Error; err != nil {
				t.Fatal(err)
			}
			get := func(id int64) models.Credential {
				var cred models.Credential
				if e := db.First(&cred, id).Error; e != nil {
					t.Fatal(e)
				}
				return cred
			}
			before := get(cid)
			job := models.HardeningJob{JobUUID: uuid.NewString(), AssetID: aid, OSType: "linux", Mode: "ssh", Status: models.HardeningVerifying, ChangePassword: true, OriginalPort: 22, TargetPort: 8448, OperatorID: 1, StepLogs: []models.HardeningStepLog{}}
			if err := db.Create(&job).Error; err != nil {
				t.Fatal(err)
			}
			secret := []byte("Example-New-Secret-23!")
			commit := func(id int64) error {
				return c.CommitConfirmedHardening(context.Background(), aid, cid, 8448, secret, true, id)
			}
			if commit(job.ID+1000) == nil {
				t.Fatal("missing job should abort transaction")
			}
			asset := func() models.Asset {
				var a models.Asset
				if e := db.First(&a, aid).Error; e != nil {
					t.Fatal(e)
				}
				return a
			}
			a := asset()
			if *a.Port != 22 || *a.CredentialID != cid || !bytes.Equal(before.Ciphertext, get(cid).Ciphertext) {
				t.Fatal("partial commit")
			}
			if err := commit(job.ID); err != nil {
				t.Fatal(err)
			}
			a = asset()
			after := get(*a.CredentialID)
			if *a.Port != 8448 || after.CredentialType != "ssh_password" || (after.ID != cid) != key {
				t.Fatal("invalid binding")
			}
			if key && !bytes.Equal(get(cid).Ciphertext, before.Ciphertext) {
				t.Fatal("key overwritten")
			}
			plain, err := enc.Decrypt(after.Ciphertext, after.Nonce, security.EncryptionContext{CredentialID: after.ID, AssetID: aid, CredentialType: after.CredentialType, KeyVersion: after.KeyVersion})
			if err != nil || !bytes.Equal(plain, secret) {
				t.Fatal("invalid password encryption")
			}
		})
	}
}
