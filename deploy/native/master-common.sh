#!/usr/bin/env bash
# Sourced only by the two root deployment entrypoints.
set -Eeuo pipefail
umask 077

APP=skyops
APP_USER=skyops
BUILD_USER=skyops-build
ROOT=/www/wwwroot/skyops
STATE=/www/wwwroot/skyops/data
CONFIG_DIR=/etc/skyops
ENV_FILE=$CONFIG_DIR/backend.env
WEB=/www/wwwroot/skyops/current/frontend
MAINTENANCE=/www/wwwroot/skyops/.maintenance
UNIT=skyops-backend.service
BACKEND_PORT=8080
PREVIEW_PORT=8090
DB_NAME=skyops
DB_USER=skyops
PG_SERVICE=${PG_SERVICE:-postgresql}
SKIP_NGINX=${SKIP_NGINX:-false}
STAGING=
SOURCE_DIR=

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
info() { printf '[%s] %s\n' "$(date '+%F %T')" "$*"; }

require_root() {
    [[ $EUID -eq 0 ]] || die "请使用 root 或 sudo 运行"
    [[ -d /run/systemd/system ]] || die "需要原生 systemd 宿主机"
    command -v flock >/dev/null || die "缺少 flock"
    install -d -m 0755 /run/lock
    exec 9>/run/lock/skyops-deploy.lock
    flock -n 9 || die "已有安装或升级任务在运行"
}

clean_staging() {
    if [[ -n $STAGING && $STAGING == /var/tmp/skyops-build.* ]]; then
        rm -rf -- "$STAGING"
    fi
}
trap clean_staging EXIT

check_source() {
    SOURCE_DIR=$(realpath "$1")
    [[ -f $SOURCE_DIR/backend/go.mod && -f $SOURCE_DIR/frontend/package.json ]] ||
        die "源码目录必须包含 backend/go.mod 与 frontend/package.json"
    [[ -f $SOURCE_DIR/backend/cmd/initadmin/main.go ]] || die "缺少 Batch 13 initadmin"
    [[ -d $SOURCE_DIR/backend/migrations ]] || die "缺少迁移目录"
}

install_packages() {
    if command -v apt-get >/dev/null; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update
        apt-get install -y ca-certificates curl openssl tar gzip coreutils util-linux \
            build-essential python3 python3-yaml iproute2
        if ! command -v psql >/dev/null; then
            apt-get install -y postgresql postgresql-client
        fi
        if ! command -v nginx >/dev/null && [[ ! -x /www/server/nginx/sbin/nginx ]]; then
            apt-get install -y nginx
        fi
        if ! command -v go >/dev/null; then apt-get install -y golang-go || true; fi
        if ! command -v node >/dev/null || ! command -v npm >/dev/null; then
            apt-get install -y nodejs npm || true
        fi
    elif command -v dnf >/dev/null || command -v yum >/dev/null; then
        local pm
        pm=$(command -v dnf || command -v yum)
        "$pm" install -y ca-certificates curl openssl tar gzip coreutils util-linux \
            gcc gcc-c++ make python3 python3-pyyaml iproute
        if ! command -v psql >/dev/null; then
            "$pm" install -y postgresql postgresql-server
        fi
        if ! command -v nginx >/dev/null && [[ ! -x /www/server/nginx/sbin/nginx ]]; then
            "$pm" install -y nginx
        fi
        if ! command -v go >/dev/null; then "$pm" install -y golang || true; fi
        if ! command -v node >/dev/null || ! command -v npm >/dev/null; then
            "$pm" install -y nodejs npm || true
        fi
        if command -v getenforce >/dev/null && [[ $(getenforce) != Disabled ]]; then
            "$pm" install -y policycoreutils-python-utils ||
                "$pm" install -y policycoreutils-python
        fi
    else
        die "仅支持 apt、dnf、yum 系统"
    fi
}

ensure_toolchains() {
    local goarch nodearch
    case "$(uname -m)" in
        x86_64) goarch=amd64; nodearch=x64 ;;
        aarch64|arm64) goarch=arm64; nodearch=arm64 ;;
        *) die "自动工具链安装仅支持 x86_64 / aarch64" ;;
    esac
    install -d -m 0755 "$ROOT/toolchains"
    export PATH="$ROOT/toolchains/go/bin:$ROOT/toolchains/node/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
    if ! go env GOVERSION 2>/dev/null | grep -Eq '^go(1\.(2[3-9]|[3-9][0-9])|[2-9]\.[0-9]+)\.'; then
        info "安装官方 Go 稳定版并校验 SHA256"
        python3 - "$ROOT/toolchains" "$goarch" <<'PY'
import hashlib, json, os, shutil, subprocess, sys, tempfile, urllib.request
root, arch = sys.argv[1:]
with urllib.request.urlopen("https://go.dev/dl/?mode=json", timeout=60) as fp:
    releases = json.load(fp)
item = next(f for r in releases if r.get("stable")
            for f in r["files"] if f["os"] == "linux" and f["arch"] == arch and f["kind"] == "archive")
with tempfile.TemporaryDirectory(dir=root) as tmp:
    path = os.path.join(tmp, item["filename"])
    subprocess.run(["curl", "--fail", "--silent", "--show-error", "--location",
                    "--proto", "=https", "--retry", "3", "--output", path,
                    "https://go.dev/dl/" + item["filename"]], check=True)
    with open(path, "rb") as fp:
        digest = hashlib.file_digest(fp, "sha256").hexdigest() if hasattr(hashlib, "file_digest") else hashlib.sha256(fp.read()).hexdigest()
    if digest != item["sha256"]:
        raise SystemExit("Go checksum mismatch")
    subprocess.run(["tar", "-xzf", path, "-C", tmp], check=True)
    target = os.path.join(root, "go")
    if os.path.exists(target):
        shutil.rmtree(target)
    os.rename(os.path.join(tmp, "go"), target)
PY
    fi
    if ! node -e 'const [major,minor]=process.versions.node.split(".").map(Number);process.exit(major>22||(major===22&&minor>=12)?0:1)' 2>/dev/null ||
       ! command -v npm >/dev/null; then
        info "安装官方 Node.js LTS 并校验 SHA256"
        python3 - "$ROOT/toolchains" "$nodearch" <<'PY'
import hashlib, json, os, shutil, subprocess, sys, tempfile, urllib.request
root, arch = sys.argv[1:]
with urllib.request.urlopen("https://nodejs.org/dist/index.json", timeout=60) as fp:
    versions = json.load(fp)
release = next(r for r in versions if r.get("lts") and
               int(r["version"].split(".")[0][1:]) >= 22 and "linux-" + arch in r["files"])
version = release["version"]
name = "node-" + version + "-linux-" + arch
base = "https://nodejs.org/dist/" + version + "/"
with tempfile.TemporaryDirectory(dir=root) as tmp:
    file = name + ".tar.gz"
    with urllib.request.urlopen(base + "SHASUMS256.txt", timeout=60) as fp:
        sums = dict((line.split()[1], line.split()[0]) for line in fp.read().decode().splitlines() if len(line.split()) == 2)
    path = os.path.join(tmp, file)
    subprocess.run(["curl", "--fail", "--silent", "--show-error", "--location",
                    "--proto", "=https", "--retry", "3", "--output", path, base + file], check=True)
    with open(path, "rb") as fp:
        digest = hashlib.sha256(fp.read()).hexdigest()
    if digest != sums[file]:
        raise SystemExit("Node.js checksum mismatch")
    subprocess.run(["tar", "-xzf", path, "-C", tmp], check=True)
    target = os.path.join(root, "node")
    if os.path.exists(target):
        shutil.rmtree(target)
    os.rename(os.path.join(tmp, name), target)
PY
    fi
    go version
    node --version
    npm --version
}

ensure_users_dirs() {
    local nologin
    nologin=$(command -v nologin || printf '/sbin/nologin')
    id "$APP_USER" >/dev/null 2>&1 ||
        useradd --system --user-group --home-dir "$STATE" --shell "$nologin" "$APP_USER"
    id "$BUILD_USER" >/dev/null 2>&1 ||
        useradd --system --user-group --home-dir "$ROOT/build-home" --shell "$nologin" "$BUILD_USER"
    install -d -o root -g root -m 0755 /www /www/wwwroot "$ROOT" "$ROOT/releases" "$ROOT/src"
    install -d -o "$BUILD_USER" -g "$(id -gn "$BUILD_USER")" -m 0700 "$ROOT/build-home"
    install -d -o "$APP_USER" -g "$(id -gn "$APP_USER")" -m 0750 "$STATE"
    install -d -o root -g root -m 0700 "$CONFIG_DIR" "$ROOT/backups"
    install -d -o root -g "$(id -gn "$APP_USER")" -m 0750 "$STATE/configs"
    chmod 0755 "$ROOT" "$ROOT/releases"
}

postgres_ready() {
    runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 -c 'SELECT 1' >/dev/null 2>&1
}

start_postgres() {
    if postgres_ready; then
        :
    else
        local candidate
        for candidate in "$PG_SERVICE" postgresql pgsql postgresql-16 postgresql-15 postgresql-14 postgresql-13; do
            [[ -n $candidate ]] || continue
            if systemctl list-unit-files "$candidate.service" >/dev/null 2>&1 ||
                systemctl status "$candidate.service" >/dev/null 2>&1; then
                if command -v postgresql-setup >/dev/null && [[ $candidate == postgresql ]] &&
                    [[ ! -e /var/lib/pgsql/data/PG_VERSION ]]; then
                    postgresql-setup --initdb || postgresql-setup initdb || true
                fi
                systemctl enable --now "$candidate.service" >/dev/null 2>&1 ||
                    systemctl start "$candidate.service" >/dev/null 2>&1 || true
                postgres_ready && break
            fi
        done
    fi
    postgres_ready || die "无法连接本机 PostgreSQL；请确认宝塔或系统 PostgreSQL 已启动并监听 127.0.0.1:5432"
    local version
    version=$(runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 -c 'SHOW server_version_num')
    [[ $version =~ ^[0-9]+$ && $version -ge 130000 ]] ||
        die "需要 PostgreSQL 13+，请启用受支持的软件源并安装较新版本"
}

load_env() {
    [[ -f $ENV_FILE && ! -L $ENV_FILE ]] || die "缺少 backend.env"
    [[ $(stat -c '%u:%a' "$ENV_FILE") == 0:600 ]] || die "backend.env 必须为 root:0600"
    # Only our root-owned, shell-compatible generated environment is sourced.
    set -a
    # shellcheck disable=SC1090
    source "$ENV_FILE"
    set +a
    : "${DATABASE_URL:?缺少 DATABASE_URL}"
    : "${MASTER_KEY:?缺少 MASTER_KEY}"
    : "${JWT_SECRET:?缺少 JWT_SECRET}"
    : "${DB_PASSWORD:?缺少 DB_PASSWORD}"
}

make_env() {
    if [[ -e $ENV_FILE ]]; then
        load_env
        return
    fi
    local tmp master jwt dbpw
    master=$(openssl rand -base64 32)
    jwt=$(openssl rand -hex 48)
    dbpw=$(openssl rand -hex 32)
    tmp=$(mktemp "$CONFIG_DIR/.backend.env.XXXXXX")
    chmod 0600 "$tmp"
    cat >"$tmp" <<ENV
MASTER_KEY=base64:$master
JWT_SECRET=hex:$jwt
DATABASE_URL=postgres://$DB_USER:$dbpw@127.0.0.1:5432/$DB_NAME?sslmode=disable
DB_HOST=127.0.0.1
DB_PORT=5432
DB_USER=$DB_USER
DB_USERNAME=$DB_USER
DB_PASSWORD=$dbpw
DB_NAME=$DB_NAME
DB_SSLMODE=disable
DATABASE_HOST=127.0.0.1
DATABASE_PORT=5432
DATABASE_USER=$DB_USER
DATABASE_USERNAME=$DB_USER
DATABASE_PASSWORD=$dbpw
DATABASE_NAME=$DB_NAME
DATABASE_SSLMODE=disable
DB_AUTO_MIGRATE=false
DATABASE_AUTO_MIGRATE=false
AUTO_MIGRATE=false
APP_ENV=production
APP_ENVIRONMENT=production
GIN_MODE=release
SERVER_HOST=127.0.0.1
SERVER_PORT=$BACKEND_PORT
CONFIG_PATH=$STATE/configs/config.yaml
CONFIG_FILE=$STATE/configs/config.yaml
MIGRATION_DIR=$ROOT/current/migrations
SSH_KNOWN_HOSTS=$STATE/known_hosts
SSH_HOST_KEY_POLICY=tofu
TRUSTED_PROXIES=127.0.0.1,::1
ENV
    install -o "$APP_USER" -g "$(id -gn "$APP_USER")" -m 0600 /dev/null "$STATE/known_hosts"
    mv -T "$tmp" "$ENV_FILE"
    load_env
}

provision_database() {
    # SCRAM verifier is constructed locally: the clear DB password is not
    # embedded in psql arguments or administrative SQL statements.
    local verifier
    verifier=$(python3 - <<'PY'
import base64, hashlib, hmac, os
enc = lambda b: base64.b64encode(b).decode()
salt = os.urandom(16)
p = hashlib.pbkdf2_hmac("sha256", os.environ["DB_PASSWORD"].encode(), salt, 4096)
client = hmac.new(p, b"Client Key", "sha256").digest()
stored = hashlib.sha256(client).digest()
server = hmac.new(p, b"Server Key", "sha256").digest()
print("SCRAM-SHA-256$4096:" + enc(salt) + "$" + enc(stored) + ":" + enc(server))
PY
)
    # Database and role names are fixed constants; verifier is base64/SCRAM.
    runuser -u postgres -- psql -Xq -d postgres -v ON_ERROR_STOP=1 <<SQL
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD %L',
              '$DB_USER', '$verifier')
 WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='$DB_USER') \gexec
SELECT format('CREATE DATABASE %I OWNER %I ENCODING ''UTF8''', '$DB_NAME', '$DB_USER')
 WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname='$DB_NAME') \gexec
SQL
    # Never adopt a privileged service role or reset a pre-existing role password.
    runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 \
        -c "SELECT NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls) AND rolcanlogin FROM pg_roles WHERE rolname='$DB_USER'" |
        grep -Fxq t || die "数据库角色权限不符合最小权限要求"
    # Never adopt a DB with a different owner.
    runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 \
        -c "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname='$DB_NAME'" |
        grep -Fxq "$DB_USER" || die "数据库所有者与预期不一致"
    if ! db_login_check; then
        info "为平台专用数据库和角色增加仅环回 SCRAM 认证规则"
        configure_scoped_hba
    fi
}

db_login_check() {
    PGPASSWORD=$DB_PASSWORD psql -XAtq -h 127.0.0.1 -p 5432 \
        -U "$DB_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 -c 'SELECT 1' >/dev/null
}

configure_scoped_hba() {
    local hba saved tmp errors
    hba=$(runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 -c 'SHOW hba_file')
    hba=$(realpath "$hba")
    [[ -f $hba ]] || die "无法定位 pg_hba.conf"
    if grep -Fq '# skyops-managed' "$hba"; then
        die "专用 SCRAM 认证规则已存在；请核对数据库密码和监听"
    fi
    saved=$(mktemp "$CONFIG_DIR/pg_hba.before.XXXXXX")
    cp -- "$hba" "$saved"
    chmod 0600 "$saved"
    tmp=$(mktemp "$(dirname "$hba")/.skyops-hba.XXXXXX")
    {
        printf '# skyops-managed\nhost %s %s 127.0.0.1/32 scram-sha-256\n' "$DB_NAME" "$DB_USER"
        cat -- "$hba"
    } >"$tmp"
    chown --reference="$hba" "$tmp"
    chmod --reference="$hba" "$tmp"
    mv -Tf "$tmp" "$hba"
    if command -v restorecon >/dev/null; then restorecon "$hba"; fi
    errors=$(runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 \
        -c "SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL") || errors=unknown
    if [[ $errors == 0 ]] &&
       runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 -c 'SELECT pg_reload_conf()' | grep -Fxq t; then
        sleep 1
        if db_login_check; then return; fi
    fi
    # Restore the original rules if the dedicated authentication still fails.
    cat -- "$saved" >"$hba"
    runuser -u postgres -- psql -XAtq -d postgres -v ON_ERROR_STOP=1 -c 'SELECT pg_reload_conf()' >/dev/null
    die "数据库鉴权失败，已恢复原 pg_hba.conf；请核对现有角色密码与监听"
}

write_config() {
    local target=$STATE/configs/config.yaml
    [[ -e $target ]] && return
    local example=$SOURCE_DIR/backend/configs/config.example.yaml
    [[ -f $example ]] || die "缺少 config.example.yaml"
    # The actual app config file is outside /etc (root-only directory).
    # Keep secrets in the EnvironmentFile; set the existing YAML keys only.
    python3 - "$example" "$target" "$BACKEND_PORT" <<'PY'
import sys, yaml
src, dst, port = sys.argv[1:]
with open(src, encoding="utf-8") as f:
    cfg = yaml.safe_load(f)
if not isinstance(cfg, dict):
    raise SystemExit("Invalid config.example.yaml")
app = cfg.setdefault("app", {})
app["name"] = "skyops"
app["environment"] = "production"
migration = cfg.setdefault("migration", {})
migration["directory"] = "/www/wwwroot/skyops/current/migrations"
server = cfg.setdefault("server", {})
server["host"] = "127.0.0.1"
server["port"] = int(port)
if "address" in server:
    server["address"] = "127.0.0.1:" + port
db = cfg.setdefault("database", {})
aliases = {"host":"127.0.0.1", "port":5432, "user":"skyops",
           "username":"skyops", "name":"skyops",
           "dbname":"skyops", "db_name":"skyops",
           "database":"skyops", "sslmode":"disable", "ssl_mode":"disable",
           "auto_migrate":False, "migrations_dir":"/www/wwwroot/skyops/current/migrations"}
for key, value in aliases.items():
    if key in db or key == "auto_migrate":
        db[key] = value
for key in ("password", "dsn", "url", "database_url"):
    if key in db:
        db[key] = ""
with open(dst, "x", encoding="utf-8") as f:
    yaml.safe_dump(cfg, f, allow_unicode=True, sort_keys=False)
PY
    chown root:"$(id -gn "$APP_USER")" "$target"
    chmod 0640 "$target"
}

build_release() {
    STAGING=$(mktemp -d /var/tmp/skyops-build.XXXXXX)
    chmod 0700 "$STAGING"
    install -d -m 0700 "$STAGING/src" "$STAGING/out"
    # Copy only the build inputs. Do not use app secrets or the app user for builds.
    tar -C "$SOURCE_DIR" --exclude=node_modules --exclude=.git --exclude=dist \
        --exclude='.env' --exclude='.env.*' --exclude='config.yaml' \
        -cf - backend frontend | tar -C "$STAGING/src" -xf -
    chown -R "$BUILD_USER:$(id -gn "$BUILD_USER")" "$STAGING"
    local build_path=$PATH
    runuser -u "$BUILD_USER" -- env -i HOME="$ROOT/build-home" PATH="$build_path" \
        GOTOOLCHAIN=local CI=1 bash -euo pipefail -c '
        cd "$1/src/backend"
        go build -trimpath -mod=readonly -o "$1/out/server" ./cmd/server
        go build -trimpath -mod=readonly -o "$1/out/initadmin" ./cmd/initadmin
        go build -trimpath -mod=readonly -o "$1/out/rewrap" ./cmd/rewrap
        cd "$1/src/frontend"
        if [[ -f package-lock.json ]]; then npm ci --no-audit --no-fund
        else npm install --no-audit --no-fund; fi
        npm run build
        test -f dist/index.html
    ' bash "$STAGING"
    RELEASE="$ROOT/releases/$(date -u +%Y%m%dT%H%M%SZ)-$(openssl rand -hex 4)"
    install -d -m 0755 "$RELEASE" "$RELEASE/frontend" "$RELEASE/migrations"
    install -m 0755 "$STAGING/out/server" "$STAGING/out/initadmin" "$STAGING/out/rewrap" "$RELEASE/"
    cp -a "$STAGING/src/frontend/dist/." "$RELEASE/frontend/"
    # Do not accept symlinks in published static files or migration inputs.
    if find "$RELEASE/frontend" "$STAGING/src/backend/migrations" -type l -print -quit | grep -q .; then
        die "静态产物或迁移目录中存在符号链接"
    fi
    find "$STAGING/src/backend/migrations" -maxdepth 1 -type f -name '*.sql' \
        -exec install -m 0644 -t "$RELEASE/migrations" {} +
    chown -R root:root "$RELEASE"
    find "$RELEASE/frontend" -type d -exec chmod 0755 {} +
    find "$RELEASE/frontend" -type f -exec chmod 0644 {} +
    if command -v getenforce >/dev/null && [[ $(getenforce) != Disabled ]]; then
        semanage fcontext -a -t httpd_sys_content_t "$ROOT/releases/[^/]+/frontend(/.*)?" 2>/dev/null ||
            semanage fcontext -m -t httpd_sys_content_t "$ROOT/releases/[^/]+/frontend(/.*)?"
        restorecon -R "$RELEASE/frontend"
        setsebool -P httpd_can_network_connect 1
    fi
}

activate_release() {
    local target=$1
    [[ $target == "$ROOT/releases/"* && -x $target/server ]] || die "无效发布目录"
    local link="$ROOT/.current.$$"
    ln -s "$target" "$link"
    mv -Tf "$link" "$ROOT/current"
}

ensure_web_link() {
    [[ -d $ROOT/current/frontend && -f $ROOT/current/frontend/index.html ]] ||
        die "当前发布缺少前端静态文件：$ROOT/current/frontend"
}

run_admin() {
    local bin=$1
    shift
    # Do not put DATABASE_URL or password into command arguments.
    runuser -u "$APP_USER" -- "$bin" "$@"
}

health_check() {
    local url=$1 tries=${2:-45} body i
    for ((i=0; i<tries; i++)); do
        if body=$(curl --noproxy '*' -fsS --connect-timeout 2 --max-time 4 "$url" 2>/dev/null) &&
            printf '%s' "$body" | python3 -c 'import json,sys; d=json.load(sys.stdin); v=d.get("data") or {}; sys.exit(0 if d.get("code")==0 and v.get("status")=="healthy" else 1)' 2>/dev/null; then
            return 0
        fi
        sleep 2
    done
    return 1
}

check_loopback_listener() {
    local rows endpoint
    rows=$(ss -H -ltn "sport = :$BACKEND_PORT")
    [[ -n $rows ]] || return 1
    while IFS= read -r endpoint; do
        [[ $endpoint == "127.0.0.1:$BACKEND_PORT" || $endpoint == "[::1]:$BACKEND_PORT" ]] || return 1
    done < <(printf '%s\n' "$rows" | awk '{print $4}')
}

maintenance_on() {
    install -m 0644 /dev/null "$MAINTENANCE"
    if command -v getenforce >/dev/null && [[ $(getenforce) != Disabled ]]; then
        restorecon "$MAINTENANCE"
    fi
}
maintenance_off() { rm -f -- "$MAINTENANCE"; }

nginx_bin() {
    if command -v nginx >/dev/null; then
        command -v nginx
    elif [[ -x /www/server/nginx/sbin/nginx ]]; then
        printf '%s\n' /www/server/nginx/sbin/nginx
    else
        return 1
    fi
}

reload_nginx() {
    local bin
    bin=$(nginx_bin) || return 1
    "$bin" -t || return 1
    if systemctl is-active --quiet nginx; then
        systemctl reload nginx || "$bin" -s reload
    elif [[ -x /etc/init.d/nginx ]]; then
        /etc/init.d/nginx reload || /etc/init.d/nginx start
    else
        "$bin" -s reload || "$bin"
    fi
}

frontend_health_check() {
    local tries=${1:-45}
    if health_check "http://127.0.0.1:$PREVIEW_PORT/healthz" 2; then
        return 0
    fi
    health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health" "$tries"
}

install_nginx() {
    local host=$1 cert=$2 key=$3
    if [[ $SKIP_NGINX == true ]]; then
        info "已跳过 Nginx 写入；请按 deploy/bt/README.md 将站点根目录指向 $WEB"
        return
    fi
    local conf_dir=/etc/nginx/conf.d
    if [[ -d /www/server/panel/vhost/nginx ]]; then
        conf_dir=/www/server/panel/vhost/nginx
    elif [[ ! -d $conf_dir ]]; then
        install -d -m 0755 "$conf_dir"
    fi
    local file=$conf_dir/skyops.conf tmp
    [[ $host =~ ^[A-Za-z0-9.-]+$ ]] || die "非法 Nginx 主机名"
    if [[ -n $cert || -n $key ]]; then
        [[ -n $cert && -n $key && -f $cert && -f $key ]] || die "必须同时提供 TLS 证书和私钥"
        [[ $cert =~ ^/[A-Za-z0-9_./-]+$ && $key =~ ^/[A-Za-z0-9_./-]+$ ]] || die "非法 TLS 路径"
    fi
    tmp=$(mktemp "$conf_dir/.skyops.XXXXXX")
    cat >"$tmp" <<NGINX
map \$http_upgrade \$skyops_connection_upgrade {
    default upgrade;
    '' close;
}
server {
    listen 127.0.0.1:$PREVIEW_PORT;
    server_name localhost;
    root $WEB;
    index index.html;
    include /etc/nginx/skyops-locations.inc;
}
NGINX
    if [[ -n $cert ]]; then
        cat >>"$tmp" <<NGINX
server {
    listen 443 ssl;
    server_name $host;
    ssl_certificate $cert;
    ssl_certificate_key $key;
    ssl_protocols TLSv1.2 TLSv1.3;
    root $WEB;
    index index.html;
    include /etc/nginx/skyops-locations.inc;
}
NGINX
    fi
    local inc=/etc/nginx/skyops-locations.inc
    if command -v getenforce >/dev/null && [[ $(getenforce) != Disabled ]]; then
        if ! semanage port -a -t http_port_t -p tcp "$PREVIEW_PORT" 2>/dev/null; then
            info "SELinux 预览端口已存在；若 Nginx 无法监听，请核对其端口类型"
        fi
    fi
    [[ ! -e $file && ! -e $inc ]] || die "已有本站点配置；请先人工核对，脚本不覆盖"
    cat >"$inc" <<NGINX
client_max_body_size 110m;
location = /healthz {
    allow 127.0.0.1;
    deny all;
    proxy_pass http://127.0.0.1:$BACKEND_PORT/api/v1/health;
}
location /api/ {
    if (-f $MAINTENANCE) { return 503; }
    proxy_pass http://127.0.0.1:$BACKEND_PORT;
    proxy_http_version 1.1;
    proxy_set_header Host \$host;
    proxy_set_header X-Real-IP \$remote_addr;
    proxy_set_header X-Forwarded-For \$remote_addr;
    proxy_set_header X-Forwarded-Proto \$scheme;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header Content-Security-Policy "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self' ws: wss:; frame-ancestors 'none'" always;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_read_timeout 900s;
    proxy_send_timeout 900s;
}
location ~ ^/ws/(terminal|rdp)$ {
    if (-f $MAINTENANCE) { return 503; }
    access_log off;
    proxy_pass http://127.0.0.1:$BACKEND_PORT;
    proxy_http_version 1.1;
    proxy_set_header Upgrade \$http_upgrade;
    proxy_set_header Connection \$skyops_connection_upgrade;
    proxy_set_header Host \$host;
    proxy_set_header X-Real-IP \$remote_addr;
    proxy_set_header X-Forwarded-For \$remote_addr;
    proxy_set_header X-Forwarded-Proto \$scheme;
    proxy_buffering off;
    proxy_read_timeout 3600s;
    proxy_send_timeout 3600s;
}
location / {
    if (-f $MAINTENANCE) { return 503; }
    try_files \$uri \$uri/ /index.html;
}
NGINX
    chmod 0644 "$tmp" "$inc"
    mv -T "$tmp" "$file"
    if ! reload_nginx; then
        rm -f -- "$file" "$inc"
        die "Nginx 配置检查失败，未重载现有站点"
    fi
    systemctl enable nginx >/dev/null 2>&1 || true
}
