BEGIN;

CREATE TABLE IF NOT EXISTS hardening_policies (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(128) NOT NULL,

    scope VARCHAR(32) NOT NULL DEFAULT 'global',

    group_name VARCHAR(128) NOT NULL DEFAULT '',

    description VARCHAR(512) NOT NULL DEFAULT '',

    enabled BOOLEAN NOT NULL DEFAULT TRUE,

    default_ssh_port INTEGER NOT NULL DEFAULT 2222,

    default_rdp_port INTEGER NOT NULL DEFAULT 3390,

    allowed_cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,

    repair_ssh_login BOOLEAN NOT NULL DEFAULT TRUE,

    change_password BOOLEAN NOT NULL DEFAULT FALSE,

    password_length INTEGER NOT NULL DEFAULT 24,

    password_require_upper BOOLEAN NOT NULL DEFAULT TRUE,

    password_require_lower BOOLEAN NOT NULL DEFAULT TRUE,

    password_require_digit BOOLEAN NOT NULL DEFAULT TRUE,

    password_require_symbol BOOLEAN NOT NULL DEFAULT TRUE,

    watchdog_timeout_seconds INTEGER NOT NULL DEFAULT 240,

    created_by BIGINT,

    updated_by BIGINT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_hardening_policy_scope
        CHECK (scope IN ('global', 'group')),

    CONSTRAINT chk_hardening_ssh_port
        CHECK (default_ssh_port BETWEEN 1024 AND 65535),

    CONSTRAINT chk_hardening_rdp_port
        CHECK (default_rdp_port BETWEEN 1024 AND 65535),

    CONSTRAINT chk_hardening_password_length
        CHECK (password_length BETWEEN 16 AND 128),

    CONSTRAINT chk_hardening_watchdog
        CHECK (watchdog_timeout_seconds BETWEEN 60 AND 900),

    CONSTRAINT chk_hardening_allowed_cidrs
        CHECK (jsonb_typeof(allowed_cidrs) = 'array')
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_hardening_policy_scope_group
    ON hardening_policies(scope, group_name);

CREATE INDEX IF NOT EXISTS idx_hardening_policy_enabled
    ON hardening_policies(enabled);

CREATE TABLE IF NOT EXISTS hardening_jobs (
    id BIGSERIAL PRIMARY KEY,

    job_uuid UUID NOT NULL UNIQUE,

    asset_id BIGINT NOT NULL,

    os_type VARCHAR(16) NOT NULL,

    mode VARCHAR(32) NOT NULL,

    status VARCHAR(32) NOT NULL DEFAULT 'pending',

    original_port INTEGER NOT NULL,

    target_port INTEGER NOT NULL,

    allowed_cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,

    policy_id BIGINT,

    repair_ssh_login BOOLEAN NOT NULL DEFAULT FALSE,

    change_password BOOLEAN NOT NULL DEFAULT FALSE,

    watchdog_timeout_seconds INTEGER NOT NULL DEFAULT 240,

    credential_synced BOOLEAN NOT NULL DEFAULT FALSE,

    asset_port_synced BOOLEAN NOT NULL DEFAULT FALSE,

    password_changed BOOLEAN NOT NULL DEFAULT FALSE,

    rollback_available BOOLEAN NOT NULL DEFAULT FALSE,

    remote_transaction_id VARCHAR(128) NOT NULL DEFAULT '',

    remote_script_hash VARCHAR(128) NOT NULL DEFAULT '',

    error_message VARCHAR(1024) NOT NULL DEFAULT '',

    step_logs JSONB NOT NULL DEFAULT '[]'::jsonb,

    operator_id BIGINT NOT NULL,

    started_at TIMESTAMPTZ,

    confirmed_at TIMESTAMPTZ,

    rolled_back_at TIMESTAMPTZ,

    finished_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_hardening_job_os
        CHECK (os_type IN ('linux', 'windows')),

    CONSTRAINT chk_hardening_job_status
        CHECK (
            status IN (
                'pending',
                'staging',
                'verifying',
                'confirmed',
                'rolled_back',
                'failed'
            )
        ),

    CONSTRAINT chk_hardening_job_ports
        CHECK (
            original_port BETWEEN 1 AND 65535
            AND target_port BETWEEN 1 AND 65535
        ),

    CONSTRAINT chk_hardening_job_watchdog
        CHECK (watchdog_timeout_seconds BETWEEN 60 AND 900),

    CONSTRAINT chk_hardening_job_cidrs
        CHECK (jsonb_typeof(allowed_cidrs) = 'array'),

    CONSTRAINT fk_hardening_job_policy
        FOREIGN KEY (policy_id)
        REFERENCES hardening_policies(id)
        ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_hardening_jobs_asset
    ON hardening_jobs(asset_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_hardening_jobs_status
    ON hardening_jobs(status, updated_at);

CREATE INDEX IF NOT EXISTS idx_hardening_jobs_operator
    ON hardening_jobs(operator_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_hardening_jobs_uuid
    ON hardening_jobs(job_uuid);

CREATE INDEX IF NOT EXISTS idx_hardening_jobs_pending
    ON hardening_jobs(status, started_at)
    WHERE status IN ('pending', 'staging', 'verifying');

INSERT INTO permissions (
    name,
    code,
    resource,
    action,
    description
)
VALUES
    (
        '安全加固查看',
        'hardening.read',
        'hardening',
        'read',
        '查看设备加固策略与任务历史'
    ),
    (
        '设备安全加固',
        'hardening.execute',
        'hardening',
        'execute',
        '执行 SSH 和 RDP 首次连接安全加固'
    ),
    (
        '安全加固策略管理',
        'hardening.policy.write',
        'hardening',
        'policy.write',
        '创建、修改和删除加固策略模板'
    )
ON CONFLICT(code) DO NOTHING;

INSERT INTO role_permissions (
    role_id,
    permission_id
)
SELECT
    roles.id,
    permissions.id
FROM roles
CROSS JOIN permissions
WHERE roles.code = 'super_admin'
AND permissions.code IN (
    'hardening.read',
    'hardening.execute',
    'hardening.policy.write'
)
ON CONFLICT DO NOTHING;

COMMIT;
