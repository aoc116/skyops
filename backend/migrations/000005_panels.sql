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
    '查看第三方面板',
    'panels.read',
    'panels',
    'read',
    '查看宝塔和1Panel信息、网站、证书及服务状态'
),
(
    '管理第三方面板',
    'panels.write',
    'panels',
    'write',
    '创建和删除网站、重启服务及管理容器'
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
    'panels.read',
    'panels.write'
)
ON CONFLICT DO NOTHING;

COMMIT;
