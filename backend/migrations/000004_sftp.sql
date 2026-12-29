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
    '远程文件读取',
    'remote.files.read',
    'remote.files',
    'read',
    '允许浏览远程目录、下载文件及查看文本文件'
),
(
    '远程文件写入',
    'remote.files.write',
    'remote.files',
    'write',
    '允许上传、编辑、重命名、删除远程文件'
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
    'remote.files.read',
    'remote.files.write'
)
ON CONFLICT DO NOTHING;

COMMIT;
