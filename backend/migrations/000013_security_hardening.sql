BEGIN;

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS totp_secret_ciphertext BYTEA,
    ADD COLUMN IF NOT EXISTS totp_secret_nonce BYTEA,
    ADD COLUMN IF NOT EXISTS totp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS failed_login_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS locked_until TIMESTAMPTZ;

ALTER TABLE relay_nodes
    ADD COLUMN IF NOT EXISTS tls_client_cert_pem TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tls_client_key_pem TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS require_mtls BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS allowed_source_cidrs TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS user_asset_groups (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES asset_groups(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_user_asset_groups_group
    ON user_asset_groups(group_id);

CREATE TABLE IF NOT EXISTS ssh_host_keys (
    id BIGSERIAL PRIMARY KEY,
    host VARCHAR(255) NOT NULL,
    port INTEGER NOT NULL,
    key_type VARCHAR(64) NOT NULL,
    fingerprint VARCHAR(128) NOT NULL,
    public_key TEXT NOT NULL,
    pinned_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (host, port)
);

CREATE TABLE IF NOT EXISTS vault_key_meta (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    key_version SMALLINT NOT NULL DEFAULT 1,
    rotated_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO vault_key_meta (id, key_version)
VALUES (1, 1)
ON CONFLICT (id) DO NOTHING;

COMMIT;
