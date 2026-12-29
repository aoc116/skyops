package credentials

import (
	"context"
	"errors"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

var (
	ErrCredentialNotAuthorized = errors.New("credential is not authorized for this asset")
	ErrCredentialDecryptFailed = errors.New("credential decryption failed")
)

func (s *Service) DecryptForAsset(
	ctx context.Context,
	credentialID int64,
	assetID int64,
) ([]byte, error) {
	if credentialID <= 0 || assetID <= 0 {
		return nil, ErrCredentialNotAuthorized
	}

	credential, err := s.repository.GetByID(ctx, credentialID)
	if err != nil {
		return nil, ErrCredentialNotAuthorized
	}

	if credential.Status != 1 ||
		credential.AssetID == nil ||
		*credential.AssetID != assetID {
		return nil, ErrCredentialNotAuthorized
	}

	if credential.KeyVersion <= 0 {
		return nil, ErrCredentialDecryptFailed
	}

	currentContext := security.EncryptionContext{
		CredentialID:   credential.ID,
		AssetID:        assetID,
		CredentialType: credential.CredentialType,
		KeyVersion:     credential.KeyVersion,
	}

	plaintext, err := s.encryptor.Decrypt(
		credential.Ciphertext,
		credential.Nonce,
		currentContext,
	)

	if err == nil {
		return plaintext, nil
	}

	legacyContext := currentContext
	legacyContext.AssetID = 0

	legacyPlaintext, legacyErr := s.encryptor.Decrypt(
		credential.Ciphertext,
		credential.Nonce,
		legacyContext,
	)

	if legacyErr != nil {
		return nil, ErrCredentialDecryptFailed
	}

	updateErr := s.repository.UpdateEncrypted(
		ctx,
		credential,
		func(id int64) ([]byte, []byte, error) {
			return s.encryptor.Encrypt(
				legacyPlaintext,
				currentContext,
			)
		},
	)

	if updateErr != nil {
		zeroSecret(legacyPlaintext)
		return nil, ErrCredentialDecryptFailed
	}

	return legacyPlaintext, nil
}

func (s *Service) DecryptByAssetType(
	ctx context.Context,
	assetID int64,
	credentialType string,
) ([]byte, error) {
	if assetID <= 0 || credentialType == "" {
		return nil, ErrCredentialNotAuthorized
	}

	credential, err := s.repository.GetByAssetAndType(
		ctx,
		assetID,
		credentialType,
	)

	if err != nil {
		return nil, ErrCredentialNotAuthorized
	}

	return s.DecryptForAsset(
		ctx,
		credential.ID,
		assetID,
	)
}

func (s *Service) GetCredentialType(
	ctx context.Context,
	credentialID int64,
	assetID int64,
) (string, error) {
	credential, err := s.repository.GetByID(ctx, credentialID)
	if err != nil {
		return "", ErrCredentialNotAuthorized
	}

	if credential.AssetID == nil ||
		*credential.AssetID != assetID ||
		credential.Status != 1 {
		return "", ErrCredentialNotAuthorized
	}

	return credential.CredentialType, nil
}

func zeroSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}
