> SkyOps 当前部署请参阅 [原生部署](SKYOPS.md) 和 [宝塔部署](../bt/README.md)。以下保留历史说明与 guacd 运维参考。

# SkyOps - 原生 RDP / Guacamole 中转部署

## 1. 架构

本方案使用：

- Go 远程桌面网关
- Apache Guacamole guacd
- FreeRDP RDP 客户端插件
- stunnel TLS 中转
- systemd 服务管理
- Nginx WebSocket 反向代理

所有组件运行在宿主机。

不需要容器运行时。

架构：

```
Browser
   |
   | HTTPS / WSS
   v
Nginx
   |
   | WebSocket
   v
Go Management Backend
   |
   | guacd TLS
   v
Regional Relay
   |
   | Loopback
   v
guacd
   |
   | RDP
   v
Windows Server
```

## 2. 主控节点部署

主控节点安装：

- Go 管理服务
- PostgreSQL
- Nginx
- guacd
- RDP Provider

Ubuntu / Debian：

```bash
chmod +x install-guacd.sh
sudo ./install-guacd.sh --mode local
```

RHEL 系：

```bash
sudo ./install-guacd.sh --mode local
```

本地 guacd：

```
127.0.0.1:4822
```

禁止从公网直接访问 4822。

## 3. 海外中转节点部署

每个地域独立部署一台 Linux 中转服务器。

例如：

- 美国洛杉矶
- 美国纽约
- 德国法兰克福
- 日本东京
- 新加坡
- 中国香港

节点安装 guacd 和 TLS 入口：

```bash
sudo ./install-guacd.sh \
  --mode relay \
  --guacd-port 4822 \
  --listen-address 0.0.0.0 \
  --listen-port 4823 \
  --tls-cert /etc/ssl/relay/fullchain.pem \
  --tls-key /etc/ssl/relay/privkey.pem
```

本机结构：

```
127.0.0.1:4822
    |
    | stunnel
    v
0.0.0.0:4823 TLS
```

安装脚本会把证书和私钥复制到专用目录：

```
/etc/stunnel/certs/relay-fullchain.pem
/etc/stunnel/certs/relay-privkey.pem
```

目录权限为 `0750`，私钥权限为 `0640`，属主为 `root:guacd`。stunnel 只读取这份副本，不直接依赖 `/etc/letsencrypt/live` 等可能禁止 `guacd` 用户遍历的目录。

## 4. TLS 证书

中转节点必须使用可信 TLS 证书。

证书必须包含：

```
Subject Alternative Name
```

例如：

```
relay-us.example.com
```

证书与私钥必须匹配。

检查：

```bash
openssl x509 \
  -in /etc/ssl/relay/fullchain.pem \
  -noout -subject -issuer -dates
```

检查私钥：

```bash
openssl pkey \
  -in /etc/ssl/relay/privkey.pem \
  -noout
```

比较证书和私钥公钥：

```bash
openssl x509 \
  -in /etc/ssl/relay/fullchain.pem \
  -pubkey -noout |
  openssl pkey -pubin -outform DER |
  sha256sum

openssl pkey \
  -in /etc/ssl/relay/privkey.pem \
  -pubout -outform DER |
  sha256sum
```

两次 SHA256 必须一致。

证书续期后，必须重新复制证书并重启 TLS 服务。建议配置 ACME deploy hook：

```bash
chmod +x deploy/native/acme-deploy-hook.sh

certbot renew --deploy-hook \
  /www/wwwroot/skyops/deploy/native/acme-deploy-hook.sh
```

如果证书不在 certbot 的 `RENEWED_LINEAGE` 目录，可显式传入：

```bash
RELAY_TLS_CERT=/etc/ssl/relay/fullchain.pem \
RELAY_TLS_KEY=/etc/ssl/relay/privkey.pem \
  deploy/native/acme-deploy-hook.sh
```

该钩子会把新证书复制到 `/etc/stunnel/certs/`，并在 `guacd-relay-tls.service` 已启用时重启该服务。

## 5. 服务检查

guacd：

```bash
systemctl status guacd
```

TLS：

```bash
systemctl status guacd-relay-tls
```

日志：

```bash
journalctl -u guacd -f
journalctl -u guacd-relay-tls -f
```

监听：

```bash
ss -lntp | grep -E '4822|4823'
```

预期：

```
127.0.0.1:4822
0.0.0.0:4823
```

## 6. TLS 连通性测试

从主控执行：

```bash
openssl s_client \
  -connect relay-us.example.com:4823 \
  -servername relay-us.example.com \
  -verify_return_error \
  -showcerts
```

必须满足：

```
Verify return code: 0 (ok)
```

禁止在生产环境跳过证书验证。

## 7. 数据库中登记中转节点

协议模式：

```
guacd_tls
```

地址：

```
relay-us.example.com
```

端口：

```
4823
```

TLS ServerName：

```
relay-us.example.com
```

状态：

```
启用
```

健康检查：

```
POST /api/v1/relays/:id/probe
```

只有健康节点才允许参与自动选优。

## 8. 本地节点登记

本地节点：

```
address = 127.0.0.1
port = 4822
protocol_mode = guacd_local
```

IPv6：

```
address = ::1
```

本地模式禁止使用非 Loopback 地址。

## 9. 网络防火墙

主控：

- 443/TCP：Web 控制台
- 8080/TCP：仅本机 Go 服务
- 4822/TCP：仅本机 guacd

海外中转：

- 4823/TCP：TLS guacd 中转入口
- 4822/TCP：仅本机
- Windows RDP 目标端口：只允许必要的来源网络访问

不要将 4822 直接开放到公网。

Windows 服务器应限制 RDP 3389 的来源地址。

如果中转节点固定，优先只允许中转节点出口 IP 访问 Windows 3389。

## 10. 自动选优

系统按照：

1. 节点启用状态
2. 健康状态
3. 当前并发容量
4. RTT
5. 优先级
6. 权重

选择最佳中转节点。

探测周期应由主控调度任务管理。

用户也可以手动选择中转节点。

前端展示的延迟是中转节点探活 RTT，不是 Windows 桌面实时往返延迟。

## 11. 连接安全

- 浏览器只连接 Go WebSocket。
- 浏览器不连接 guacd。
- 一次性票据只允许消费一次。
- RDP 密码不进入票据。
- RDP 密码不写入日志。
- TLS 必须验证证书。
- 本地明文仅允许 Loopback。
- 节点停用后不能继续建立新会话。
- 已经建立的会话应在断连时释放连接计数。

## 12. 常用运维命令

重启 guacd：

```bash
systemctl restart guacd
```

重启 TLS：

```bash
systemctl restart guacd-relay-tls
```

查看 guacd 日志：

```bash
journalctl -u guacd --since "10 minutes ago"
```

查看 TLS 日志：

```bash
journalctl -u guacd-relay-tls --since "10 minutes ago"
```

查看服务启动失败：

```bash
systemctl --failed
```

查看端口：

```bash
ss -lntp
```

## 13. 升级建议

升级前备份：

- /etc/skyops/guacd
- /etc/stunnel/certs
- TLS 证书
- systemd 服务文件
- 中转节点数据库记录

升级后：

1. 检查 guacd 版本。
2. 检查 RDP 插件。
3. 检查 Loopback 监听。
4. 检查 TLS 证书。
5. 执行 TLS 连通性测试。
6. 执行一次真实 Windows RDP 登录。
7. 检查中转连接计数是否正确释放。

## 14. 故障诊断

### guacd 无法启动

```bash
journalctl -u guacd -n 100 --no-pager
```

### RDP 插件加载失败

```bash
find /usr/lib /usr/lib64 /usr/local/lib \
  -name 'libguac-client-rdp.so'
```

### TLS 连接失败

```bash
openssl s_client \
  -connect relay-us.example.com:4823 \
  -servername relay-us.example.com
```

### 证书验证失败

检查：

- 证书是否过期
- ServerName 是否匹配
- 中转节点 CA 是否受信任
- 完整证书链是否正确

### Windows 无法连接

检查：

- Windows RDP 是否开启
- 3389 是否监听
- 防火墙来源 IP
- Windows 账号权限
- NLA 配置
- RDP 目标地址是否可由中转节点访问

# Batch 13：主控端原生部署、初始化与升级（追加章节）

当前主控安装入口已改为 Batch 16 的 `install-master.sh --domain` 与 `SKYOPS.md`。下文保留历史说明；新部署不要再使用旧的 `--host` / `--tls-cert` 参数。

本文件是对 Batch 9B 现有 deploy/native/README.md 的追加内容，不替换其中 guacd 与中转部署说明。

## 1. 部署约定

支持 Ubuntu/Debian（apt）和具备受支持软件源的 CentOS/Rocky（dnf/yum）。要求有 systemd、PostgreSQL 13+、Go 1.23+、Node.js 22.12+（或更新的 LTS）、Nginx。建议使用仍有安全更新的发行版；老旧 CentOS 仓库无法提供这些版本时须先升级系统或配置经过管理员审核的官方仓库。脚本不关闭 SELinux，也不修改现有防火墙或其他站点。若本机 PostgreSQL 默认鉴权不允许应用登录，仅新增专用数据库 + 专用角色 + 127.0.0.1/32 的 SCRAM 规则，备份原 pg_hba.conf 并在验证失败时恢复；不修改其他规则。

Go 与 Node.js 包版本不足时，从各自官方 HTTPS 发布源下载安装，校验发布源给出的 SHA-256；生产环境建议固定经审查的工具链版本并预装。编译使用独立低权限用户 xiag-build，服务使用 skyops。依赖下载须能访问 Go module/npm 官方源或组织配置的镜像。脚本不执行第三方安装管道。

| 路径 | 用途 |
| --- | --- |
| /etc/skyops/backend.env | root:root，0600，数据库密码、AES 主密钥和 JWT Secret |
| /etc/skyops | root:root，0700 |
| /www/wwwroot/skyops/data/configs/config.yaml | 非秘密运行配置，root:服务组，0640 |
| /www/wwwroot/skyops/releases/ | 已编译版本、静态包和 SQL 迁移 |
| /www/wwwroot/skyops/current | 原子切换的当前发布链接 |
| /www/wwwroot/skyops/current/frontend | 指向当前前端静态产物的链接 |
| /www/wwwroot/skyops/backups/ | 每次升级的数据库、旧程序、配置、密钥备份；0700 |
| /var/www/.skyops-maintenance | 升级维护标记，API/UI/WebSocket 暂时返回 503 |

BACKEND_PORT 为 8080，必须绑定 127.0.0.1；Nginx 本地预览端口为 8090。公开管理端必须使用 TLS。未提供证书时不会公开登录入口。

## 2. 合入前的接口核对（必须）

本批复用旧 context 包中已确认的 bootstrap.NewServer(cfg, db, logger, version, commit)、Handler、Close、/api/v1/health、MASTER_KEY、JWT_SECRET。该健康接口返回 code=0、data.status=healthy、data.database=connected。

当前没有 PR #1 合并后的全部源码。下面是需要在 main 分支严格核验的接口契约，不应以静态检查替代真实构建。

- security.HashPassword(string) (string, error)：须返回登录校验器支持的现有 Argon2id 格式。若实际参数签名不同，适配 internal/production/admin.go 中唯一的哈希调用；不要换哈希算法。
- users 表须有 username、email、password_hash、is_superuser、status、created_at、updated_at，超级管理员 status=1；roles 的角色标识字段为 code 或 name，user_roles 具有 (user_id, role_id) 唯一约束。若 users 使用非空、无默认值的其他字段，应在 INSERT 中补齐真实字段。
- 主程序须读取 CONFIG_PATH 或默认相对路径 configs/config.yaml；DB_PASSWORD / DB_USER / DB_NAME / DATABASE_URL 等环境变量须正确覆盖配置文件，server.host/port 须生成 127.0.0.1:8080。脚本保留 config.example.yaml 的其他字段并更新已存在的数据库字段，不将秘密写入可读 YAML。若 main 当前仅读取 YAML 密码，需要先让配置加载器读取环境变量，不能将明文密码填入示例配置或提交仓库。
- 本批部署与测试共同使用 production.Migrate。关闭 server 启动时的旧自动迁移：database.auto_migrate=false、DB_AUTO_MIGRATE=false。若现有 cmd/server 无条件执行旧 migrator，必须修改为尊重自动迁移配置或统一调用 production.Migrate；不得在生产中并用两个账本或让旧迁移器重复执行 SQL。不要在未确认这一点时运行安装脚本。
- 真实的 000001 至 000010 文件应为单向事务安全 SQL，连续编号；已执行迁移永不修改，不在里面使用无法事务执行的命令（CREATE INDEX CONCURRENTLY、VACUUM、CREATE DATABASE 等）。支持常规外层 BEGIN; COMMIT; 及 dollar-quoted 函数体，但不是 psql 元命令解析器。
- schema_migrations 按文件记录；支持 version 或 filename 主键、整型版本、六位数字、文件名及去扩展名几种已有账本格式，新增 batch13_sha256 用于本批执行的文件。若历史账本是 golang-migrate 的单行 dirty/version 模式、其他列布局，或已有业务表没有账本，本批会拒绝迁移；先用真实生产备份校验并适配，不允许虚构已执行记录。
- smoke_integration_test.go 的 API fixture 使用 credential_type=ssh_password、secret 字符串、资产 type=server/rdp_server、relay host/mode、策略 scope/default_ssh_port/default_rdp_port/allowed_cidrs/watchdog_seconds 等字段；以 main 的 DTO 为准，若不同只调整测试请求字段，不放宽 RBAC 或绕过真实 API。审计查询也必须与目前 audit.List 的分页结构及真实 action/request_path 对齐。
- Batch 8 仪表盘若由资产列表与分组聚合构建，烟雾测试验证其真实数据接口；若 main 另外实现了 /api/v1/dashboard 或 /api/v1/dashboard/overview，测试也调用该 GET 路径。
- 确保资产、凭证、加固、RDP 等请求不记录 secret、JWT、票据或请求体。样例 smoke 使用的 IP 为文档测试地址，没有对远端设备发起操作。

## 3. 首次安装

将 Batch 13 文件合入仓库后执行：

```bash
cd /path/to/skyops
chmod +x deploy/native/install-master.sh deploy/native/upgrade-master.sh
sudo bash deploy/native/install-master.sh --admin-username admin --admin-email admin@example.com
```

终端中两次输入至少 16 字节的强密码，输入不可见。脚本运行前不需要在命令行设置明文口令。

若需要公开 TLS 站点（证书和私钥应已安全签发、放好并限制权限）：

```bash
sudo bash deploy/native/install-master.sh \
  --host ops.example.com \
  --tls-cert /etc/ssl/ops/fullchain.pem \
  --tls-key /etc/ssl/ops/privkey.pem \
  --admin-username admin \
  --admin-email admin@example.com \
  --with-local-guacd
```

请自行配置真实域名 DNS、证书更新机制与入站防火墙（仅开放需要的 HTTPS 端口）。可选 guacd 安装调用的是 Batch 9B 原生安装脚本，只在本机环回监听。

没有 TLS 时，从管理者工作站通过 SSH 隧道进入：

```bash
ssh -L 8090:127.0.0.1:8090 root@your-master
```

浏览器访问 http://127.0.0.1:8090/。已有正常安装重复运行安装器不会覆盖发布目录或重新生成密钥；升级使用下一节脚本。若首次安装中断并已建立 current 链接，先保留密钥与数据库，核对日志、配置和当前链接，手动完成 systemd/Nginx 安装并检查健康；不要通过删除数据目录来重试。

### 管理员 CLI

生产主控上使用系统管理员执行以下命令。配置目录仅 root 可读；先加载 root 的环境文件，然后切换到服务用户运行 CLI。

```bash
sudo bash
set +x
set -a
source /etc/skyops/backend.env
set +a
read -rs -p '新的管理员密码: ' ADMIN_PASSWORD
printf '\n'
printf '%s\n' "$ADMIN_PASSWORD" |
  runuser -u skyops -- /www/wwwroot/skyops/current/initadmin \
    --username admin --email admin@example.com --password-stdin
unset ADMIN_PASSWORD DATABASE_URL DB_PASSWORD DATABASE_PASSWORD MASTER_KEY JWT_SECRET
exit
```

已有启用的超级管理员安全跳过密码更新并确保绑定 super_admin。已有普通或禁用账号不会被偷偷提升或重新启用。仅在明确指定 --reset-password 才重置已有超管密码；使用同样的 stdin 方式，在 initadmin 命令末尾附加该参数。CLI 清理现有 auth_sessions 记录（若表存在），在 JWT 是无状态校验的情况下，已经签发的 access token 可能继续有效至其原到期时间；立即撤销全部 JWT 需要额外会话校验或计划内轮换 JWT_SECRET。AES MASTER_KEY 不能随升级轮换，否则原凭证不可解密。

## 4. 健康检查

```bash
sudo systemctl status skyops-backend --no-pager
sudo journalctl -u skyops-backend -n 100 --no-pager
curl -fsS http://127.0.0.1:8080/api/v1/health
curl -fsS http://127.0.0.1:8090/healthz
sudo ss -lntp
sudo nginx -t
```

/healthz 由 Nginx 映射到已有真实数据库健康 API，避免修改 Bootstrap 现有路由。它只允许本机访问，不是静态 200 文本。请确认后端 8080 没有监听公网地址；安装/升级最后会检查实际监听地址。

SELinux 环境设置前端发布目录的 httpd_sys_content_t，以及反代需要的通用 httpd_can_network_connect 开关。若组织要求更严格的策略，应由管理员使用最小化自定义 SELinux 策略替代通用开关。本脚本不自动放行公网端口。

## 5. 生产升级与回滚

先将通过 CI 的新源码放到独立目录。支持原地工作树，但不要修改已执行迁移文件。

```bash
sudo bash deploy/native/upgrade-master.sh --source /path/to/new-source
```

执行顺序：

1. 锁定安装/升级任务；验证现有服务和数据库健康。
2. 在低权限账号下构建新版本，当前线上仍在服务。
3. 备份旧二进制、配置和密钥；开启维护模式、停止后端，等待关闭。
4. pg_dump 写入临时文件，pg_restore --list 校验可读取性，生成 SHA-256 并保存备份。
5. 执行尚未记录的新 SQL 文件，每个迁移及其记录在同一事务中完成。
6. 原子切换 current，使后端和前端一起切换；启动服务，依次验证真实健康 API 和 Nginx /healthz、检查绑定地址。
7. 验证通过才取消维护状态。失败则切回旧发布链接，启动旧后端并再次验证。数据库新迁移保留，要求迁移采用向后兼容的 expand/contract 方式。

**数据库并不自动回滚覆盖。** 程序升级可能已增加表或字段，旧程序通常兼容；若不兼容，脚本恢复旧程序但保持维护状态，不宣称恢复成功。不要在升级期间从其他主控、数据库客户端或任务系统写入该数据库。不满足独占写入时，先建立合适的写入停机窗口。

### 人工恢复数据库（仅在确认需要、备份已验证、仍处于维护状态时）

检查 backup 目录，使用备份中的 previous-release 选择旧程序。建议恢复到新的专用数据库，而不是删除失败数据库：

```bash
sudo bash
set +x
set -a
source /etc/skyops/backend.env
set +a
systemctl stop skyops-backend.service
install -m 0644 /dev/null /var/www/.skyops-maintenance
read -r -p '完整备份目录路径: ' BACKUP
sha256sum -c "$BACKUP/database.dump.sha256"
pg_restore --list "$BACKUP/database.dump" >/dev/null
RESTORE_DB="skyops_restore_$(date -u +%Y%m%d%H%M%S)"
runuser -u postgres -- createdb --owner=skyops "$RESTORE_DB"
PGPASSWORD="$DB_PASSWORD" pg_restore --exit-on-error --single-transaction \
  --no-owner --no-privileges --host=127.0.0.1 --port=5432 \
  --username=skyops --dbname="$RESTORE_DB" "$BACKUP/database.dump"
printf '已恢复到新数据库：%s\n' "$RESTORE_DB"
unset DB_PASSWORD DATABASE_PASSWORD DATABASE_URL MASTER_KEY JWT_SECRET
exit
```

保留故障数据库以及旧备份；由管理员核对恢复数据库内容后，修改 backend.env 的 DATABASE_URL、DB_NAME、DATABASE_NAME 及实际 config.yaml 数据库名，使它们统一指向恢复库，并保证原 MASTER_KEY/JWT_SECRET 保留。确认服务链接指向备份的旧版本，重启并通过健康检查与功能验证后再移除维护标记。恢复库名变更后也要核对后续升级脚本读取的 DB_NAME/DB_USER。不要在新系统已经接受业务写入后直接恢复旧快照，否则会遗失新数据。

## 6. 真实 PostgreSQL 集成测试

必须使用可丢弃的专用测试数据库，不可提供生产数据库 URL。测试角色需有在该数据库内创建 schema、表、索引、外键的权限。测试使用随机临时 schema，强制 search_path，只清理其自身创建的 schema。

```bash
cd backend
go mod tidy
go test -race ./internal/production
go test -race ./...
go build ./...
```

无 TEST_DATABASE_URL 时，真实数据库测试 t.Skip。提供测试数据库后：

```bash
read -rs -p '测试数据库 URL: ' TEST_DATABASE_URL
printf '\n'
export TEST_DATABASE_URL
go test -race ./internal/bootstrap -run '^TestProductionSmoke$' -count=1 -v
unset TEST_DATABASE_URL
```

烟雾测试不是 mock DB：执行全量真实 SQL，验证二次执行幂等，以及初始化和重置管理员，经实际 NewServer 启动 httptest HTTP 服务，完成登录、分组、凭证、Linux/Windows 资产、批量移组、分组筛选、中转节点、加固模板、删除分组、未分组聚合及审计查询。不会真实连接任何远程设备。

## 7. 验收状态与边界

本次交付是新增文件和 README 追加章节。工作区只有 Batch 9 之前的六文件接口包，不能获取 PR #1 main 源码，也没有可用 Go 编译器和 PostgreSQL。因此实际 Go 编译、真实 SQL 一到十号执行、端到端测试及宿主机安装均需在仓库/测试主机运行，不能视为已通过。发布门槛必须是所有真实 CI 命令、带 TEST_DATABASE_URL 的烟雾测试以及测试 VM 的首次安装和升级故障注入通过。部署程序在配置、迁移、健康或安全检查失败时保留维护状态并停止继续发布。

## 非标准 HTTPS 端口的 WebSocket 代理（Batch 22）

原生安装器使用 nginx-skyops.conf。已有站点升级时请备份并手动编辑 /etc/nginx/conf.d/skyops.conf 或实际启用的站点文件。分别检查 /api/ 和 /ws/ 的 location，每处将 Host 转发指令替换成 `proxy_set_header Host $http_host;`，保留客户端传入的端口。多层代理须逐层保留该值。不要改写 Origin，也不要关闭后端校验。

若公网入口是 18443，请同时核对公网端口映射、证书和 HTTP 跳转目标是否包含所需端口。默认原生模板仍监听 443，此补丁不会变更监听或跳转策略。默认 verify-skyops.sh 的可选 HTTPS 域名检查使用 443。自定义端口请在浏览器中用实际地址重新发起连接，检查 /ws/terminal 和 /ws/rdp 是否返回 101。

```bash
sudo nginx -t && sudo systemctl reload nginx
```
