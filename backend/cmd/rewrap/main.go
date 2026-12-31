package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/production"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

func main() {
	os.Exit(run())
}

func run() int {
	oldKey, err := security.LoadMasterKeyStrict(os.Getenv("MASTER_KEY_OLD"))
	if err != nil {
		oldKey, err = security.LoadMasterKeyStrict(os.Getenv("MASTER_KEY"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "MASTER_KEY_OLD or MASTER_KEY is required:", err)
		return 2
	}
	newKey, err := security.LoadMasterKeyStrict(os.Getenv("MASTER_KEY_NEW"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "MASTER_KEY_NEW is required:", err)
		return 2
	}
	oldGCM, err := security.NewAESGCM(oldKey)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	newGCM, err := security.NewAESGCM(newKey)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	db, err := production.Open(ctx, production.DSNFromEnvironment())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var credentials []models.Credential
	if err := db.WithContext(ctx).Find(&credentials).Error; err != nil {
		fmt.Fprintln(os.Stderr, "list credentials failed")
		return 1
	}
	rewrapped := 0
	for i := range credentials {
		item := credentials[i]
		assetID := int64(0)
		if item.AssetID != nil {
			assetID = *item.AssetID
		}
		plain, decErr := oldGCM.Decrypt(item.Ciphertext, item.Nonce, security.EncryptionContext{
			CredentialID: item.ID, AssetID: assetID, CredentialType: item.CredentialType, KeyVersion: item.KeyVersion,
		})
		if decErr != nil {
			plain, decErr = oldGCM.Decrypt(item.Ciphertext, item.Nonce, security.EncryptionContext{
				CredentialID: item.ID, AssetID: 0, CredentialType: item.CredentialType, KeyVersion: item.KeyVersion,
			})
		}
		if decErr != nil {
			fmt.Fprintf(os.Stderr, "decrypt credential %d failed\n", item.ID)
			return 1
		}
		nextVersion := item.KeyVersion + 1
		ciphertext, nonce, encErr := newGCM.Encrypt(plain, security.EncryptionContext{
			CredentialID: item.ID, AssetID: assetID, CredentialType: item.CredentialType, KeyVersion: nextVersion,
		})
		for j := range plain {
			plain[j] = 0
		}
		if encErr != nil {
			fmt.Fprintf(os.Stderr, "encrypt credential %d failed\n", item.ID)
			return 1
		}
		if err := db.WithContext(ctx).Model(&models.Credential{}).Where("id = ?", item.ID).Updates(map[string]any{
			"ciphertext": ciphertext, "nonce": nonce, "key_version": nextVersion,
		}).Error; err != nil {
			fmt.Fprintln(os.Stderr, "update credential failed")
			return 1
		}
		rewrapped++
	}
	_ = db.WithContext(ctx).Exec("UPDATE vault_key_meta SET key_version = key_version + 1, rotated_at = NOW(), updated_at = NOW() WHERE id = 1").Error
	fmt.Printf("rewrapped %d credentials; deploy MASTER_KEY_NEW as MASTER_KEY\n", rewrapped)
	return 0
}
