BEGIN;

CREATE TABLE IF NOT EXISTS relay_nodes (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    region VARCHAR(128) NOT NULL DEFAULT '',
    line_tag VARCHAR(128) NOT NULL DEFAULT '',
    address VARCHAR(255) NOT NULL,
    port INTEGER NOT NULL DEFAULT 4822,
    protocol_mode VARCHAR(32) NOT NULL,
    tls_server_name VARCHAR(255) NOT NULL DEFAULT '',
    tls_ca_pem TEXT NOT NULL DEFAULT '',
    status SMALLINT NOT NULL DEFAULT 1,
    health_status VARCHAR(32) NOT NULL DEFAULT 'unknown',
    latency_ms BIGINT NOT NULL DEFAULT -1,
    weight INTEGER NOT NULL DEFAULT 100,
    priority INTEGER NOT NULL DEFAULT 100,
    last_probe_at TIMESTAMPTZ,
    last_error VARCHAR(512) NOT NULL DEFAULT '',
    max_connections INTEGER NOT NULL DEFAULT 100,
    active_connections INTEGER NOT NULL DEFAULT 0,
    description VARCHAR(512) NOT NULL DEFAULT '',
    created_by BIGINT,
    updated_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_relay_port
        CHECK (port BETWEEN 1 AND 65535),

    CONSTRAINT chk_relay_protocol
        CHECK (protocol_mode IN ('guacd_tls', 'guacd_local')),

    CONSTRAINT chk_relay_status
        CHECK (status IN (0, 1)),

    CONSTRAINT chk_relay_health
        CHECK (
            health_status IN (
                'unknown',
                'healthy',
                'unhealthy'
            )
        ),

    CONSTRAINT chk_relay_latency
        CHECK (latency_ms >= -1),

    CONSTRAINT chk_relay_weight
        CHECK (weight BETWEEN 1 AND 10000),

    CONSTRAINT chk_relay_priority
        CHECK (priority BETWEEN 1 AND 10000),

    CONSTRAINT chk_relay_connections
        CHECK (
            max_connections BETWEEN 1 AND 100000
            AND active_connections >= 0
        )
);

CREATE INDEX IF NOT EXISTS idx_relay_status_health
    ON relay_nodes(status, health_status);

CREATE INDEX IF NOT EXISTS idx_relay_region
    ON relay_nodes(region);

CREATE INDEX IF NOT EXISTS idx_relay_line
    ON relay_nodes(line_tag);

CREATE INDEX IF NOT EXISTS idx_relay_selection
    ON relay_nodes(status, health_status, priority, latency_ms);

CREATE INDEX IF NOT EXISTS idx_relay_created
    ON relay_nodes(created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_relay_endpoint
    ON relay_nodes(address, port, protocol_mode);

INSERT INTO permissions (
    name,
    code,
    resource,
    action,
    description
)
VALUES
    (
        'Windows 远程桌面',
        'remote.rdp',
        'remote',
        'rdp',
        '建立 Windows RDP 远程桌面会话'
    ),
    (
        '中转节点查看',
        'relay.read',
        'relay',
        'read',
        '查看中转节点和健康状态'
    ),
    (
        '中转节点管理',
        'relay.write',
        'relay',
        'write',
        '创建、修改、删除和探测中转节点'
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
    'remote.rdp',
    'relay.read',
    'relay.write'
)
ON CONFLICT DO NOTHING;

COMMIT;
