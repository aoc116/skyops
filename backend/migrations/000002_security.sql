BEGIN;

CREATE TABLE IF NOT EXISTS permissions (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(128) NOT NULL,
    code VARCHAR(128) NOT NULL UNIQUE,

    resource VARCHAR(64) NOT NULL,
    action VARCHAR(64) NOT NULL,

    description TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT uq_permissions_resource_action
        UNIQUE(resource, action)
);

CREATE INDEX IF NOT EXISTS idx_permissions_resource
    ON permissions(resource);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id BIGINT NOT NULL,
    permission_id BIGINT NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY(role_id, permission_id),

    CONSTRAINT fk_role_permissions_role
        FOREIGN KEY(role_id)
        REFERENCES roles(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_role_permissions_permission
        FOREIGN KEY(permission_id)
        REFERENCES permissions(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_role_permissions_permission
    ON role_permissions(permission_id);

CREATE TABLE IF NOT EXISTS auth_sessions (
    id UUID PRIMARY KEY,

    user_id BIGINT NOT NULL,

    refresh_token_hash VARCHAR(64) NOT NULL UNIQUE,

    expires_at TIMESTAMPTZ NOT NULL,

    revoked_at TIMESTAMPTZ,

    replaced_by UUID,

    ip_address INET,

    user_agent TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,

    CONSTRAINT fk_auth_sessions_user
        FOREIGN KEY(user_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_auth_sessions_replaced
        FOREIGN KEY(replaced_by)
        REFERENCES auth_sessions(id)
        ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_user
    ON auth_sessions(user_id);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_expires
    ON auth_sessions(expires_at);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_revoked
    ON auth_sessions(revoked_at);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_created
    ON auth_sessions(created_at DESC);

INSERT INTO permissions(name, code, resource, action, description)
VALUES
    ('查看用户', 'users.read', 'users', 'read', '查看用户信息'),
    ('管理用户', 'users.write', 'users', 'write', '创建和修改用户'),
    ('查看资产', 'assets.read', 'assets', 'read', '查看资产'),
    ('管理资产', 'assets.write', 'assets', 'write', '管理资产'),
    ('使用凭证', 'credentials.use', 'credentials', 'use', '使用授权凭证'),
    ('管理凭证', 'credentials.write', 'credentials', 'write', '创建和修改凭证'),
    ('查看审计日志', 'audit.read', 'audit', 'read', '查看审计日志'),
    ('管理角色', 'roles.write', 'roles', 'write', '管理角色权限')
ON CONFLICT(code) DO NOTHING;

INSERT INTO roles(name, code, description, is_system, status)
VALUES
    ('超级管理员', 'super_admin', '系统超级管理员', TRUE, 1),
    ('普通管理员', 'admin', '系统管理员', TRUE, 1),
    ('只读用户', 'viewer', '只读访问用户', TRUE, 1)
ON CONFLICT(code) DO NOTHING;

INSERT INTO role_permissions(role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.code = 'super_admin'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions(role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code IN (
    'users.read',
    'assets.read',
    'assets.write',
    'credentials.use',
    'credentials.write',
    'audit.read'
)
WHERE r.code = 'admin'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions(role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code IN (
    'assets.read',
    'users.read',
    'audit.read'
)
WHERE r.code = 'viewer'
ON CONFLICT DO NOTHING;

COMMIT;
