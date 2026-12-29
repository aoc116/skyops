BEGIN;

CREATE TABLE IF NOT EXISTS users (
    id BIGSERIAL PRIMARY KEY,

    username VARCHAR(64) NOT NULL,
    email VARCHAR(255),

    password_hash VARCHAR(255) NOT NULL,

    display_name VARCHAR(128),
    avatar VARCHAR(512),

    status SMALLINT NOT NULL DEFAULT 1,
    is_superuser BOOLEAN NOT NULL DEFAULT FALSE,

    last_login_at TIMESTAMPTZ,
    last_login_ip INET,

    password_changed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT uq_users_username UNIQUE(username),
    CONSTRAINT uq_users_email UNIQUE(email),
    CONSTRAINT chk_users_status CHECK (status IN (0, 1, 2))
);

CREATE INDEX IF NOT EXISTS idx_users_status
    ON users(status);

CREATE INDEX IF NOT EXISTS idx_users_deleted_at
    ON users(deleted_at);

CREATE INDEX IF NOT EXISTS idx_users_created_at
    ON users(created_at DESC);


CREATE TABLE IF NOT EXISTS roles (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(64) NOT NULL,
    code VARCHAR(64) NOT NULL,

    description TEXT,

    is_system BOOLEAN NOT NULL DEFAULT FALSE,

    status SMALLINT NOT NULL DEFAULT 1,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT uq_roles_code UNIQUE(code),
    CONSTRAINT chk_roles_status CHECK (status IN (0, 1))
);

CREATE INDEX IF NOT EXISTS idx_roles_status
    ON roles(status);

CREATE INDEX IF NOT EXISTS idx_roles_deleted_at
    ON roles(deleted_at);


CREATE TABLE IF NOT EXISTS user_roles (
    user_id BIGINT NOT NULL,
    role_id BIGINT NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (user_id, role_id),

    CONSTRAINT fk_user_roles_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_user_roles_role
        FOREIGN KEY (role_id)
        REFERENCES roles(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_user_roles_role_id
    ON user_roles(role_id);


CREATE TABLE IF NOT EXISTS assets (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(128) NOT NULL,
    code VARCHAR(128) NOT NULL,

    type VARCHAR(32) NOT NULL,

    host VARCHAR(255),
    port INTEGER,

    description TEXT,

    provider VARCHAR(64),

    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,

    status SMALLINT NOT NULL DEFAULT 1,

    last_health_status VARCHAR(32),
    last_health_check_at TIMESTAMPTZ,

    created_by BIGINT,
    updated_by BIGINT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT uq_assets_code UNIQUE(code),

    CONSTRAINT chk_assets_type CHECK (
        type IN (
            'server',
            'panel',
            'cdn_master',
            'cdn_node',
            'cloud',
            'rdp_server'
        )
    ),

    CONSTRAINT chk_assets_port CHECK (
        port IS NULL OR port BETWEEN 1 AND 65535
    ),

    CONSTRAINT chk_assets_status CHECK (status IN (0, 1, 2)),

    CONSTRAINT fk_assets_created_by
        FOREIGN KEY (created_by)
        REFERENCES users(id)
        ON DELETE SET NULL,

    CONSTRAINT fk_assets_updated_by
        FOREIGN KEY (updated_by)
        REFERENCES users(id)
        ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_assets_type
    ON assets(type);

CREATE INDEX IF NOT EXISTS idx_assets_status
    ON assets(status);

CREATE INDEX IF NOT EXISTS idx_assets_provider
    ON assets(provider);

CREATE INDEX IF NOT EXISTS idx_assets_created_by
    ON assets(created_by);

CREATE INDEX IF NOT EXISTS idx_assets_metadata
    ON assets USING GIN(metadata);

CREATE INDEX IF NOT EXISTS idx_assets_tags
    ON assets USING GIN(tags);

CREATE INDEX IF NOT EXISTS idx_assets_deleted_at
    ON assets(deleted_at);

CREATE INDEX IF NOT EXISTS idx_assets_created_at
    ON assets(created_at DESC);


CREATE TABLE IF NOT EXISTS credentials (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(128) NOT NULL,

    credential_type VARCHAR(32) NOT NULL,

    username VARCHAR(128),

    ciphertext BYTEA NOT NULL,
    nonce BYTEA NOT NULL,

    key_version SMALLINT NOT NULL DEFAULT 1,

    encryption_algorithm VARCHAR(32) NOT NULL DEFAULT 'AES-256-GCM',

    asset_id BIGINT,

    created_by BIGINT,
    updated_by BIGINT,

    status SMALLINT NOT NULL DEFAULT 1,

    last_used_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT chk_credentials_type CHECK (
        credential_type IN (
            'ssh_password',
            'ssh_private_key',
            'ssh_passphrase',
            'panel_api_key',
            'panel_password',
            'cdn_api_key',
            'rdp_password'
        )
    ),

    CONSTRAINT chk_credentials_nonce
        CHECK (octet_length(nonce) = 12),

    CONSTRAINT chk_credentials_key_version
        CHECK (key_version > 0),

    CONSTRAINT chk_credentials_status
        CHECK (status IN (0, 1)),

    CONSTRAINT fk_credentials_asset
        FOREIGN KEY (asset_id)
        REFERENCES assets(id)
        ON DELETE SET NULL,

    CONSTRAINT fk_credentials_created_by
        FOREIGN KEY (created_by)
        REFERENCES users(id)
        ON DELETE SET NULL,

    CONSTRAINT fk_credentials_updated_by
        FOREIGN KEY (updated_by)
        REFERENCES users(id)
        ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_credentials_asset_id
    ON credentials(asset_id);

CREATE INDEX IF NOT EXISTS idx_credentials_type
    ON credentials(credential_type);

CREATE INDEX IF NOT EXISTS idx_credentials_status
    ON credentials(status);

CREATE INDEX IF NOT EXISTS idx_credentials_deleted_at
    ON credentials(deleted_at);

CREATE INDEX IF NOT EXISTS idx_credentials_created_at
    ON credentials(created_at DESC);


ALTER TABLE assets
    ADD COLUMN IF NOT EXISTS credential_id BIGINT;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'fk_assets_credential'
    ) THEN
        ALTER TABLE assets
            ADD CONSTRAINT fk_assets_credential
            FOREIGN KEY (credential_id)
            REFERENCES credentials(id)
            ON DELETE SET NULL;
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_assets_credential_id
    ON assets(credential_id);


CREATE TABLE IF NOT EXISTS audit_logs (
    id BIGSERIAL PRIMARY KEY,

    user_id BIGINT,

    username VARCHAR(64),

    action VARCHAR(128) NOT NULL,

    resource_type VARCHAR(64),
    resource_id VARCHAR(128),

    asset_id BIGINT,

    request_method VARCHAR(16),
    request_path TEXT,

    source_ip INET,

    user_agent TEXT,

    request_data JSONB NOT NULL DEFAULT '{}'::jsonb,

    result VARCHAR(32) NOT NULL DEFAULT 'success',

    error_message TEXT,

    duration_ms BIGINT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_audit_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE SET NULL,

    CONSTRAINT fk_audit_asset
        FOREIGN KEY (asset_id)
        REFERENCES assets(id)
        ON DELETE SET NULL,

    CONSTRAINT chk_audit_result CHECK (
        result IN ('success', 'failed', 'denied')
    ),

    CONSTRAINT chk_audit_duration CHECK (
        duration_ms IS NULL OR duration_ms >= 0
    )
);

CREATE INDEX IF NOT EXISTS idx_audit_user_id
    ON audit_logs(user_id);

CREATE INDEX IF NOT EXISTS idx_audit_asset_id
    ON audit_logs(asset_id);

CREATE INDEX IF NOT EXISTS idx_audit_action
    ON audit_logs(action);

CREATE INDEX IF NOT EXISTS idx_audit_created_at
    ON audit_logs(created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_resource
    ON audit_logs(resource_type, resource_id);

CREATE INDEX IF NOT EXISTS idx_audit_result
    ON audit_logs(result);

COMMIT;
