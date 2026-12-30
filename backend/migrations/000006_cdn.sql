BEGIN;

INSERT INTO permissions (
    name,
    code,
    resource,
    action,
    description
)
VALUES
(
    'CDN 系统查看',
    'cdn.read',
    'cdn',
    'read',
    '查询 CDN 节点、域名、证书和防护配置'
),
(
    'CDN 系统管理',
    'cdn.write',
    'cdn',
    'write',
    '管理 CDN 域名、回源、缓存刷新预热及防护配置'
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
    'cdn.read',
    'cdn.write'
)
ON CONFLICT DO NOTHING;

COMMIT;
