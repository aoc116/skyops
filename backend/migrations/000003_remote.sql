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
        '远程终端连接',
        'remote.terminal',
        'remote',
        'terminal',
        '允许建立 SSH 交互式终端'
    ),
    (
        '远程命令执行',
        'remote.exec',
        'remote',
        'exec',
        '允许通过 SSH 执行单条命令'
    )
ON CONFLICT(code) DO NOTHING;

INSERT INTO role_permissions (
    role_id,
    permission_id
)
SELECT
    r.id,
    p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.code = 'super_admin'
  AND p.code IN (
      'remote.terminal',
      'remote.exec'
  )
ON CONFLICT DO NOTHING;

COMMIT;
