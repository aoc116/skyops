# SkyOps 宝塔部署

宝塔继续管理 Nginx、TLS 和 PostgreSQL。安装与升级脚本只管理 SkyOps 文件、账号和 systemd 单元。不会调用宝塔命令，不会建库、建角色、改 pg_hba.conf、写站点配置或重启这两个服务。下文的数据库迁移和超管初始化是管理员显式调用的应用 CLI。

## 1. 前置条件

使用已应用更名补丁的完整源码。准备 systemd、Go ≥ 1.26、符合 package.json 的 Node.js 20+、npm、Python 3 和 PyYAML、Git、Bash、tar、curl、iproute2、util-linux、编译工具。使用普通系统路径安装 Go 和 Node，确保 skyops-build 非特权账号可以访问。Debian/Ubuntu 可使用 apt 安装 python3-yaml，RPM 系统可安装 python3-pyyaml。脚本不会给宝塔宿主机自动安装这些软件。

在宝塔 PostgreSQL 创建数据库 skyops 和同名独立登录角色，使角色拥有数据库及目标 schema 的建表权限。推荐 127.0.0.1。远程连接使用 verify-full，需在系统上配置信任 CA。禁止将数据库或 8080 端口直接暴露公网。已部署的实例先阅读下方“从旧实例迁移”。

把完整的已更名源码检出到 /www/wwwroot/skyops/src。若从工作站传输，使用已审查的 Git 提交归档，不要上传开发机的 .env 文件。以下均以 root 操作。不要让网站用户或 FTP 账号可修改 src、发布目录、部署脚本和上级目录。检查 /www/wwwroot 的所有者，确保非可信用户不能替换 skyops 目录。不要对整个应用目录递归赋权给 www。

## 2. 首次安装

在宝塔设置站点时先用独立空目录，禁止使用应用根目录。未初始化前不要开放网站。准备阶段不启动服务。首次执行交互输入已有的数据库信息。密钥只写到 /etc/skyops/backend.env，生成后备份到受保护的外部密钥管理位置。

```bash
cd /www/wwwroot/skyops/src
bash deploy/bt/install-skyops-bt.sh --prepare
python3 -I deploy/native/runtime.py check
release=$(readlink -f /www/wwwroot/skyops/prepared)
python3 -I deploy/native/runtime.py admin "$release" --migrate-dir "$release/migrations" --migrate-only
read -rs -p '管理员密码 ' adminpw
printf '\n'
printf '%s\n' "$adminpw" | python3 -I deploy/native/runtime.py admin "$release" --username admin --password-stdin
unset adminpw
bash deploy/bt/install-skyops-bt.sh --activate-prepared
```

前一条命令成功后再执行下一条。若应用数据库和管理员都已就绪，直接运行不带参数的 install-skyops-bt.sh 便可编译、切换、启用并检查服务。脚本关闭自动迁移。CLI 使用 Batch 13 的 --migrate-dir、--migrate-only 和 --password-stdin 参数，以 skyops 用户在 data 下执行。首次失败会保留环境文件和发布版本，不要删除密钥再试。首次启动前检查 data/configs/config.yaml，保留 main 的安全配置。

## 3. 宝塔 Nginx 配置

在面板中设置域名、证书与强制 HTTPS。站点根目录只用 /www/wwwroot/skyops/current/frontend。关闭 PHP、通用伪静态和指向源码的别名。将 nginx-skyops-bt.conf 合并至 HTTPS server 内，替换同名 root、index、location /、同名安全头和 client_max_body_size。保留宝塔的证书续签配置，不要再嵌套 server。检查面板的图片/JS 正则缓存 location 是否覆盖安全头，建议移除冲突位置。若限制符号链接，请只对受信发布路径允许跟随 current，禁止全局关闭保护。检查宝塔是否自动把前端目录改为 www 可写。

```bash
/www/server/nginx/sbin/nginx -t
systemctl is-active skyops-backend
curl --noproxy '*' -fsS http://127.0.0.1:8080/api/v1/health
ss -ltn 'sport = :8080'
stat -c '%U:%G %a %n' /etc/skyops/backend.env
```

通过后在宝塔保存并重载配置。Nginx 的 /healthz 仅允许本机。验证浏览器 HTTPS、MFA、SSH/RDP、110m 上传限制，并确认 /ws/ 不落访问日志。若宝塔已启用真实 IP 还原，应只信任已知上游地址。不要直接信任客户端传入的 X-Forwarded-For。

## 4. 升级

先用宝塔或独立数据库工具在受保护位置备份 PostgreSQL，并验证可恢复。更新 src 到已审查提交。无新增迁移可直接运行 bash deploy/bt/upgrade-skyops-bt.sh。存在新增迁移时可按下列流程操作。不要在准备和激活之间换提交。

```bash
cd /www/wwwroot/skyops/src
bash deploy/bt/upgrade-skyops-bt.sh --prepare
release=$(readlink -f /www/wwwroot/skyops/prepared)
python3 -I deploy/native/runtime.py admin "$release" --migrate-dir "$release/migrations" --migrate-only
bash deploy/bt/upgrade-skyops-bt.sh --activate-prepared
```

以上流程用于旧进程可以兼容的新表结构。破坏性变更另安排维护窗口、停写和人工恢复方案。旧发布与备份在 releases 和 backups 下，首次安装和升级失败时检查 journalctl -u skyops-backend -n 100。升级自动恢复旧单元和 current，复查健康，不自动覆盖数据库。Bash 的 EXIT trap 无法处理断电、内核崩溃或 SIGKILL。不要把系统自动回滚当作数据库备份。

## 5. 从旧实例迁移

只改源码和目录名称不会自动迁移原有数据库或密钥。新建站点的数据库默认名与默认用户为 skyops。迁移现有站点时优先保留原 PostgreSQL 连接，避免连接空库，已有数据库和角色不会自动更名。应用名改为 skyops，网页及 TOTP 显示为 SkyOps。已录入身份验证器的标签可能仍显示旧名称，无须重置 TOTP 种子。JWT issuer、凭证/TOTP AAD、盐值及历史迁移保持原值。

1. 先完成独立数据库备份、密钥托管备份和旧服务恢复演练。确认服务器 8080 的当前占用进程、旧 PostgreSQL 连接方式、配置路径、已有 SSH 指纹和旧版 SEC 参数。不要将 backend.env 连同源码归档。
2. 把新源码部署到 /www/wwwroot/skyops/src。审查旧站点和原 systemd 服务，在维护窗口停旧服务，停止流量与计划任务。确认不要让两个巡检调度器同时服务同一数据库。
3. 原环境文件位于 /etc/xiagaoxiagmu/backend.env 时，可以使用下列命令。工具只读取 root:root 0600 旧文件，复制密钥、数据库字段、其他安全字段和旧 known_hosts，改写应用与运行路径，拒绝覆盖已存在的新环境。原数据目录不会删除。旧文件须符合 KEY=value 或 KEY="value" 格式，包含带前缀密钥、DATABASE_URL 和 DB_HOST、DB_PORT、DB_USER、DB_NAME、DB_PASSWORD、DB_SSLMODE。遇到格式错误先人工核对，禁止在原生产库上生成替代密钥。

```bash
cd /www/wwwroot/skyops/src
install -d -o root -g root -m 0711 /www/wwwroot/skyops
install -d -o root -g root -m 0700 /etc/skyops /www/wwwroot/skyops/data
python3 -I deploy/native/runtime.py import-old
python3 -I deploy/native/runtime.py check
```

4. 首次改路径属于新服务安装，仍使用 install 入口。宝塔按本文执行 --prepare。对照旧 YAML，把额外配置合并到 data/configs/config.yaml，保留新路径和环回监听。确认原有业务库已迁移，可跳过重新初始化用户。完成激活后再改站点。若使用旧自定义 YAML，安装前复制替换其中的路径并保证新运行账号可读。自定义目录、用户上传数据、额外 CA、密钥版本文件和外置存储需按实际部署单独迁移。
5. 验证老用户登录、TOTP、旧凭证解密、已知主机指纹、SSH/RDP、审计和备份恢复。确认后再禁用旧服务与旧站点。跨名称首次切换失败时，先停止新服务，将站点指向旧静态目录，在确认数据库兼容后恢复旧服务。新服务的自动回滚只适用于已有 SkyOps current 的后续升级。

若旧路径与上述不符，手工将旧环境文件安全复制到 /etc/skyops/backend.env，设置 root:root 0600。使用原文件的密钥及数据库参数，同时更新 APP_NAME、CONFIG_FILE、CONFIG_PATH、SSH_KNOWN_HOSTS、SERVER_HOST、SERVER_PORT、SSH_HOST_KEY_POLICY、TRUSTED_PROXIES、三项 AUTO_MIGRATE。同步放置原 known_hosts，运行 runtime.py check。不要 source 环境文件，不要在命令行传递真实密码。

## 6. 修复 /assets 刷新 404 与纯 IP HTTPS

Vite 现在输出到 dist/static/。旧发布的 assets/ 静态文件与新发布的 static/ 文件共用扩展名缓存规则。切换发布版本不会自动保留旧哈希文件。如需兼容升级前已打开的页面，保留对应旧资源或让用户刷新页面。

1. 在宝塔站点配置及其 include 中删除旧的 location /assets/ 或 location ^~ /assets/ 整段，检查是否已有 /static/ 和重复的精确匹配。移除拦截这两个目录的通用 JS、CSS、图片缓存规则，或将新静态正则放在它们前面。保留敏感路径拒绝规则。
2. 将 deploy/bt/nginx-skyops-bt.conf 中从 SkyOps SPA 注释开始到 location / 前的三个 location 合并进现有 HTTPS server。保留原 API、WebSocket、证书和 SPA 兜底配置。不要重复添加整个 server。已安装站点不会因更新仓库自动改变。
3. 纯 IP、自签证书且没有正式域名时，移除站点及静态 location 中的所有 add_header Strict-Transport-Security 行。若上游另发该头，检查响应并按需在相应代理 location 加入 proxy_hide_header Strict-Transport-Security。继续启用 HTTPS、CSP 和其他安全头。证书应含实际 IP 的 IP SAN，客户端需信任签发证书。正式域名配可信证书时保留 HSTS。
4. 先测试 Nginx 配置，再在宝塔重载。更新前端静态发布后验证以下路径。自签 HTTPS 测试可用 curl --cacert 指定受信 CA 文件。使用实际站点地址，不要在末尾加斜杠。

```bash
/www/server/nginx/sbin/nginx -t
read -rp '站点地址（含 https://） ' base
for route in /assets /assets/ /assets/1/terminal /assets/1/rdp /assets/1/files /assets/missing.js /static/missing.css; do
  curl -sS -o /dev/null -w "%{http_code} %{content_type} $route\\n" "$base$route"
done
```

前五项应返回 200 和 HTML，无 301 或 302。后两项应返回 404。浏览器没有有效登录态时，SPA 加载后仍可能由登录守卫跳转到登录页。expires 7d 自动产生 max-age=604800，附加 public 后按 HTTP 合并语义生效。静态块重新声明安全头，避免局部 add_header 使上级安全头失效。

## 非 443 HTTPS 端口与 SSH / RDP 握手（Batch 22）

宝塔不会自动把仓库模板同步到现有站点。先备份站点配置，在“网站 → SkyOps 对应站点 → 设置 → 配置文件”中找到实际监听 HTTPS 端口的 server。分别在 `location ^~ /api/` 和 `location ^~ /ws/` 中将原有的 Host 指令替换为以下一行，每个块仅保留一次。

```nginx
proxy_set_header Host $http_host;
```

例如浏览器访问 `https://203.88.123.244:18443`，后端应收到 `Host: 203.88.123.244:18443` 和 `Origin: https://203.88.123.244:18443`。不要使用会丢失端口的 `$host`，也不要拼接可能与公网端口不同的 `$server_port`。如有多层反代，每层均须保留原始 Host，不能改写 Origin。若单独配置了 /ws/terminal 或 /ws/rdp，请检查真正命中的 location。

保留证书、监听端口、Upgrade、Connection、`access_log off`、CSP 及转发 IP 设置。不要把整个模板覆盖到现有站点。保存后执行以下命令，或通过宝塔检查并重载 Nginx。

```bash
/www/server/nginx/sbin/nginx -t && /www/server/nginx/sbin/nginx -s reload
```

重开终端或远程桌面，在浏览器开发者工具的网络 → WS 中确认握手为 101。101 仅代表升级成功，后续连接还需要有效票据和可用的远端服务。请勿复制或公开携带票据的请求地址。配置检查失败时恢复备份，不要强制重载。
