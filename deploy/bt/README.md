# SkyOps 宝塔面板部署

将 SkyOps 运行在宝塔默认站点根目录 `/www/wwwroot/skyops`。全程使用宿主机原生服务，不使用 Docker。

## 目录约定

| 路径 | 用途 |
| --- | --- |
| `/www/wwwroot/skyops` | 应用根目录 |
| `/www/wwwroot/skyops/src` | 源码 |
| `/www/wwwroot/skyops/releases` | 已编译版本 |
| `/www/wwwroot/skyops/current` | 当前发布链接（`server`、`initadmin`、`rewrap`、`frontend/`、`migrations/`） |
| `/www/wwwroot/skyops/data` | 可写运行数据（`configs/config.yaml`、`known_hosts`） |
| `/www/wwwroot/skyops/backups` | 升级备份 |
| `/www/wwwroot/skyops/.maintenance` | 维护标记 |
| `/etc/skyops/backend.env` | 仅 root 可读的密钥（`root:root`，`0600`） |

密钥必须放在 `/etc/skyops/backend.env`，不要放进 `/www/wwwroot/skyops/current/frontend` 或其他会被网站公开访问的目录。

## 1. 准备软件

在宝塔中安装：

- Nginx
- PostgreSQL 14+（面板软件商店中的 PostgreSQL 即可）
- 如需编译：Go 1.23+、Node.js 22.12+

确认 PostgreSQL 已在本机 `127.0.0.1:5432` 监听。服务名可以是 `postgresql`、`pgsql` 或其他宝塔命名，安装脚本会优先检测已运行的数据库。

## 2. 放置源码

```bash
mkdir -p /www/wwwroot/skyops/src
# 将仓库内容放到 /www/wwwroot/skyops/src
cd /www/wwwroot/skyops/src
```

## 3. 安装主控

宝塔已经管理 Nginx 站点时，跳过脚本内置 Nginx 写入：

```bash
chmod +x deploy/native/install-master.sh deploy/native/upgrade-master.sh
sudo bash deploy/native/install-master.sh \
  --source /www/wwwroot/skyops/src \
  --admin-username admin \
  --admin-email admin@example.com \
  --skip-nginx
```

安装完成后应存在：

- 系统用户 `skyops`
- systemd 服务 `skyops-backend.service`
- `/etc/skyops/backend.env`
- `/www/wwwroot/skyops/current`
- `/www/wwwroot/skyops/data/configs/config.yaml`

## 4. 创建宝塔网站

1. 宝塔 → 网站 → 添加站点。
2. 根目录填写：`/www/wwwroot/skyops/current/frontend`
3. 不要把站点根目录设为 `/www/wwwroot/skyops`，避免暴露 `data`、`backups`、`src`。
4. 打开站点设置 → 配置文件，用 `deploy/native/nginx-skyops.conf` 中的反向代理、WebSocket、HSTS、CSP 规则替换或合并。
5. 将 `server_name`、证书路径改成宝塔实际域名和证书。
6. 确认：
   - `root /www/wwwroot/skyops/current/frontend;`
   - `client_max_body_size 110m;`
   - `/api/`、`/ws/terminal`、`/ws/rdp` 反代到 `http://127.0.0.1:8080`
   - `X-Forwarded-For $remote_addr`
   - `/ws/terminal` 与 `/ws/rdp` 设置 `access_log off;`
7. 保存后重载 Nginx。

公开访问必须使用 HTTPS。后端只监听 `127.0.0.1:8080`。

## 5. 健康检查

```bash
sudo systemctl status skyops-backend --no-pager
curl -fsS http://127.0.0.1:8080/api/v1/health
sudo ss -lntp | grep 8080
```

浏览器打开站点登录页，标题应为 **SkyOps**。

## 6. 升级

```bash
sudo bash /www/wwwroot/skyops/src/deploy/native/upgrade-master.sh \
  --source /www/wwwroot/skyops/src
```

升级会写入 `/www/wwwroot/skyops/.maintenance`，完成后删除该标记。

## 7. 权限注意

- `/etc/skyops` 与 `backend.env` 仅 root 可读写。
- `/www/wwwroot/skyops/data` 由 `skyops` 用户写入。
- Nginx / 宝塔只需读取 `current/frontend` 中的静态文件。
- 不要把 `backend.env`、`config.yaml` 中的数据库密码或 `MASTER_KEY` 放到网站目录。
