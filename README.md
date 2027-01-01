# SkyOps

SkyOps 运维中控：统一管理 Linux 服务器、第三方面板及 CDN 系统。

## 技术栈

### Backend

- Go 1.23+
- Gin
- PostgreSQL
- GORM
- REST API
- WebSocket
- slog

### Frontend

- Vue 3
- TypeScript
- Vite
- Element Plus
- xterm.js

### Deployment

- Linux
- systemd
- Nginx
- PostgreSQL
- 宝塔面板（BT Panel）站点目录 `/www/wwwroot/skyops`

本项目采用原生部署，不依赖 Docker 或 Docker Compose。

## Project Structure

```text
skyops/
├── backend/
├── frontend/
├── deploy/
│   ├── native/
│   └── bt/
├── .env.example
├── Makefile
└── README.md
```

## **Requirements**

- Go 1.23+
- Node.js 20+
- npm
- PostgreSQL 14+
- Nginx

## **Backend Development**

进入后端目录：

```bash
cd backend
```

安装依赖：

```bash
go mod tidy
```

配置环境变量：

```bash
cp ../.env.example .env
```

实际运行时，请将环境变量导入当前 Shell，或者通过 systemd
的 EnvironmentFile 配置。

创建 PostgreSQL 数据库：

```sql
CREATE USER skyops WITH PASSWORD 'CHANGE_THIS_PASSWORD';

CREATE DATABASE skyops
    OWNER skyops;
```

启动：

```bash
go run ./cmd/server
```

默认监听：

```plaintext
http://127.0.0.1:8080
```

健康检查：

```bash
curl http://127.0.0.1:8080/api/v1/health
```

版本信息：

```bash
curl http://127.0.0.1:8080/api/v1/version
```

## **Frontend Development**

进入前端目录：

```bash
cd frontend
```

安装依赖：

```bash
npm install
```

启动开发服务器：

```bash
npm run dev
```

默认地址：

```plaintext
http://127.0.0.1:5173
```

Vite 会将以下请求代理到 Go 后端：

- /api
- /ws

## **Build**

在项目根目录执行：

```bash
make tidy
make test
make build
make frontend-build
```

后端二进制：

```plaintext
bin/skyops
```

前端静态文件：

```plaintext
frontend/dist/
```

## **Database Migration**

SQL 迁移文件位于：

```plaintext
backend/migrations/
```

迁移记录保存在 PostgreSQL：

```plaintext
schema_migrations
```

程序启动时按文件名顺序执行尚未执行的 SQL 迁移。

迁移文件使用版本号命名：

```plaintext
000001_init.sql
000002_xxx.sql
000003_xxx.sql
```

已成功执行的迁移不会重复执行。

生产环境的数据库变更必须遵循向前兼容和备份原则。

## **Configuration**

支持 YAML 配置和环境变量。

默认配置文件：

```plaintext
backend/configs/config.yaml
```

可以通过环境变量指定：

```bash
CONFIG_FILE=/www/wwwroot/skyops/data/configs/config.yaml
```

环境变量优先级高于 YAML 配置。

生产密钥保存在：

```plaintext
/etc/skyops/backend.env
```

该文件权限为 `root:root`、`0600`，不得放入 `/www/wwwroot/skyops/current/frontend`。

## **Production Deployment**

生产环境采用：

1. PostgreSQL 原生服务。
2. Go 单二进制。
3. systemd 管理后端进程。
4. Nginx 托管前端静态文件。
5. Nginx 反向代理 /api 和 /ws。

应用根目录：

```plaintext
/www/wwwroot/skyops
```

宝塔面板部署步骤见 `deploy/bt/README.md`。原生安装脚本见 `deploy/native/`。

禁止依赖 Docker 或 Docker Compose。

## **API**

API 前缀：

```plaintext
/api/v1
```

当前基础接口：

```plaintext
GET /api/v1/health
GET /api/v1/version
```

## **Development Rules**

- Handler 不直接操作数据库。
- 业务逻辑放在 Service。
- 数据访问通过 Repository。
- 外部服务通过 Provider 接口适配。
- 敏感凭证禁止明文存储。
- 所有敏感操作必须进行权限检查和审计。
- 数据库迁移必须使用版本化 SQL 文件。
