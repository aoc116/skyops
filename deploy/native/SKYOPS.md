# SkyOps 原生部署

适用于由系统包管理器管理 Nginx 和 PostgreSQL 的独立主机。宝塔机器请使用 ../bt/README.md。原生部署同样以 /www/wwwroot/skyops 为根目录。发布前将代码放到 src，提前准备 /etc/skyops/tls/fullchain.pem 与 /etc/skyops/tls/privkey.pem，目录 root:root 0700，私钥 0600。脚本不签发证书。需要 root、systemd、有效域名和可用 80、443、8080 端口。若系统仓库的 Go 或 Node 版本过低，先部署可信且可供非特权系统用户访问的 Go 1.26+ 和符合项目 engine 的 Node.js 20+。本批不从第三方站点下载工具链。请确保 PostgreSQL 对应用角色 localhost TCP 连接允许密码认证，脚本不放宽 pg_hba.conf。

```bash
cd /www/wwwroot/skyops/src
read -rp '站点域名 ' domain
bash deploy/native/install-master.sh --domain "$domain"
systemctl status skyops-backend --no-pager
nginx -t
curl -fsS --resolve "$domain:443:127.0.0.1" "https://$domain/healthz"
```

支持 apt-get 和 dnf/yum 包名，RPM 默认集群用 postgresql-setup。非默认 PostgreSQL 版本服务可指定 PG_SERVICE。首次全新安装只创建默认 skyops 数据库和角色，检测已存在同名对象会停止。已有环境文件时直接使用其连接信息。安装前验证默认 PostgreSQL 集群和角色认证策略是否适用。使用 CLI 迁移并初始化 admin。生产站点由 nginx-skyops.conf 生成，已有 /etc/nginx/conf.d/skyops.conf 时不会覆盖，手动核查。SELinux 开启时需为发布的静态目录配置正确的 httpd_sys_content_t 和代理访问策略，不要关闭 SELinux。

升级时先更新 src 到已审查提交，然后执行以下命令。

```bash
cd /www/wwwroot/skyops/src
bash deploy/native/upgrade-master.sh
systemctl is-active skyops-backend
curl --noproxy '*' -fsS http://127.0.0.1:8080/api/v1/health
```

原生升级先构建，再停旧服务、执行 pg_dump -Fc、pg_restore --list、迁移并切换。升级脚本不覆盖原生站点本地定制，若 Nginx 模板有变更，请用实际域名合并后 nginx -t 再重载。任一发布阶段失败，尝试切回旧发布及单元并重启。新迁移保留，数据库不自动恢复。密钥环境文件仅放在 /etc/skyops，不在 Web 路径的备份中。备份数据库包含敏感数据，权限 0600，安排加密离机备份。清理旧发布前先检查 current、prepared、backups/*/previous-release 指向。guacd 仍可独立使用原 install-guacd.sh --mode local。

从旧 `/opt/xiagaoxiagmu` 实例迁移时，先备份数据库、密钥和 known_hosts，停止旧服务，再执行 `python3 -I deploy/native/runtime.py import-old`。该命令保留原 MASTER_KEY、JWT_SECRET、数据库连接和 SSH 指纹，并把运行路径改到 `/www/wwwroot/skyops` 与 `/etc/skyops`。JWT issuer 与凭证/TOTP AAD 保持历史值 `xiagaoxiagmu`，避免已签发会话和已存密文失效。健康检查以 `/api/v1/health` 返回 `code=0` 且 `data.status=healthy` 为准。
