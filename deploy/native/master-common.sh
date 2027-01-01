#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
APP=/www/wwwroot/skyops
SRC=$APP/src
DATA=$APP/data
RELS=$APP/releases
BACK=$APP/backups
CURRENT=$APP/current
ENVFILE=/etc/skyops/backend.env
UNIT=skyops-backend.service
UNITFILE=/etc/systemd/system/$UNIT
COMMON=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
runtime() { python3 -I "$COMMON/runtime.py" "$@"; }
die() { printf 'SkyOps 错误 %s\n' "$*" >&2; exit 1; }
prerequisites() {
    [[ $EUID == 0 ]] || die '需要 root 权限'
    local c
    for c in python3 go node npm runuser flock systemctl curl ss tar; do
        command -v "$c" >/dev/null || die "缺少 $c"
    done
    python3 -I -c 'import yaml' || die '请先安装 python3-yaml 或 python3-pyyaml'
    [[ $(readlink -f "$SRC") == "$SRC" && -f $SRC/backend/go.mod ]] || die "请先将完整源码放入 $SRC"
    grep -Eq '^module[[:space:]]+github\.com/aoc116/xiagaoxiagmu/backend[[:space:]]*$' "$SRC/backend/go.mod" || die 'Go module 不符'
    grep -Eq '^go[[:space:]]+1\.26\.0[[:space:]]*$' "$SRC/backend/go.mod" || die 'go.mod 版本不符'
    local gov
    gov=$(cd / && GOTOOLCHAIN=local go env GOVERSION)
    [[ $gov =~ ^go1\.([0-9]+) && ${BASH_REMATCH[1]} -ge 26 ]] || die '需要 Go 1.26 或更高版本'
    node -e 'if (+process.versions.node.split(".")[0]<20)process.exit(1)' || die '请使用符合项目 engine 的 Node.js 20 或更高版本'
    [[ -e $SRC/frontend/package-lock.json || -e $SRC/frontend/npm-shrinkwrap.json ]] || echo '未发现锁文件，首次构建使用 npm install'
}
layout() {
    local d account
    for d in /www /www/wwwroot "$APP" "$RELS" "$DATA" "$DATA/configs" "$BACK" /etc/skyops "$CURRENT"; do
        [[ $d == "$CURRENT" || ! -L $d ]] || die "目录不能是链接 $d"
    done
    for account in skyops skyops-build; do
        getent group "$account" >/dev/null || groupadd --system "$account"
        id "$account" >/dev/null 2>&1 || useradd --system --gid "$account" --home-dir /nonexistent --no-create-home --shell /usr/sbin/nologin "$account"
        [[ $(id -u "$account") != 0 && $(id -gn "$account") == "$account" ]] || die '系统账号冲突'
    done
    install -d -o root -g root -m 0711 "$APP" "$RELS"
    [[ ! -L $DATA/configs/config.yaml ]] || die '配置文件不能为链接'
    chown root:root "$SRC"
    chmod 0700 "$SRC"
    install -d -o root -g root -m 0700 "$BACK" /etc/skyops
    install -d -o root -g skyops -m 1770 "$DATA"
    install -d -o root -g skyops -m 0750 "$DATA/configs"
    [[ ! -L $DATA/known_hosts ]] || die 'known_hosts 不能是链接'
    if [[ ! -e $DATA/known_hosts && ( -L $CURRENT || -e $ENVFILE ) ]]; then
        die '已有运行配置缺失 known_hosts，请先从可信备份恢复原文件'
    fi
    if [[ ! -e $DATA/known_hosts ]]; then
        runuser -u skyops -- touch "$DATA/known_hosts"
    fi
    [[ -f $DATA/known_hosts && $(stat -c '%h' "$DATA/known_hosts") == 1 ]] || die 'known_hosts 文件异常'
    chown --no-dereference skyops:skyops "$DATA/known_hosts"
    runuser -u skyops -- chmod 0600 "$DATA/known_hosts"
}
build_release() {
    local name
    name=$(date -u +%Y%m%dT%H%M%SZ)-$(python3 -c 'import secrets;print(secrets.token_hex(5))')
    RELEASE=$RELS/$name
    STAGE=$(mktemp -d "$APP/.build.XXXXXXXX")
    chown skyops-build:skyops-build "$STAGE"
    # Only the two build trees, never production keys or runtime data.
    tar -C "$SRC" --exclude=.git --exclude=node_modules --exclude=dist --exclude='.env*' --exclude=config.yaml -cf - backend frontend |
        runuser -u skyops-build -- tar -C "$STAGE" --no-same-owner -xf -
    runuser -u skyops-build -- env -i HOME="$STAGE" PATH="$PATH" GOTOOLCHAIN=local CI=true bash -eu -c '
        cd "$HOME"
        mkdir out
        cd backend
        for exe in server initadmin rewrap; do
            go build -mod=readonly -trimpath -o "$HOME/out/$exe" "./cmd/$exe"
        done
        cd ../frontend
        if [[ -f package-lock.json || -f npm-shrinkwrap.json ]]; then npm ci --no-audit --no-fund
        else npm install --no-audit --no-fund; fi
        npm run build
        test -s dist/index.html
    '
    [[ -d $STAGE/out && -d $STAGE/frontend/dist && -d $STAGE/backend/migrations ]] || die '缺少构建输出'
    [[ ! -L $STAGE/out && ! -L $STAGE/frontend && ! -L $STAGE/backend ]] || die '构建目录存在链接'
    [[ -z $(find "$STAGE/out" "$STAGE/frontend/dist" "$STAGE/backend/migrations" ! -type f ! -type d -print -quit) ]] || die '发布文件包含链接或特殊文件'
    install -d -m 0711 "$RELEASE"
    install -o root -g skyops -m 0750 "$STAGE/out/"{server,initadmin,rewrap} "$RELEASE/"
    cp -R "$STAGE/frontend/dist" "$RELEASE/frontend"
    cp -R "$STAGE/backend/migrations" "$RELEASE/migrations"
    chown -R root:root "$RELEASE/frontend"
    chmod -R u=rwX,go=rX "$RELEASE/frontend"
    chown -R root:skyops "$RELEASE/migrations"
    chmod -R u=rwX,g=rX,o= "$RELEASE/migrations"
    compgen -G "$RELEASE/migrations/000012_*.sql" >/dev/null || die '缺失 000012 迁移'
    rm -rf -- "$STAGE"
    STAGE=
}
activate() {
    local tmp=$APP/.current-$$
    [[ -d $1 && -x $1/server && -s $1/frontend/index.html && $(dirname "$(readlink -f "$1")") == "$RELS" ]] || return 1
    ln -s -- "$1" "$tmp" && mv -Tf -- "$tmp" "$CURRENT"
}
health() {
    local i body rows pid
    for ((i=0;i<${1:-35};i++)); do
        if systemctl is-active --quiet "$UNIT" &&
           body=$(curl --noproxy '*' -fsS --max-time 3 http://127.0.0.1:8080/api/v1/health 2>/dev/null) &&
           python3 -c 'import json,sys;d=json.load(sys.stdin);v=d.get("data") or {};sys.exit(0 if d.get("code")==0 and v.get("status")=="healthy" else 1)' <<<"$body" 2>/dev/null; then
            pid=$(systemctl show "$UNIT" -p MainPID --value) || return 1
            [[ $pid =~ ^[1-9][0-9]*$ && $(readlink -f "/proc/$pid/exe") == "$(readlink -f "$CURRENT/server")" ]] || return 1
            rows=$(ss -H -ltnp 'sport = :8080') || return 1
            [[ -n $rows ]] && awk -v pid="$pid" 'NF && ($4!="127.0.0.1:8080" || !index($0,"pid=" pid ",")){exit 1} END{if(!NR)exit 1}' <<<"$rows" && return 0
        fi
        sleep 1
    done
    return 1
}
native_packages() {
    if command -v apt-get >/dev/null; then
        apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get install -y postgresql postgresql-client nginx python3-yaml curl iproute2 ca-certificates tar git util-linux
        command -v go >/dev/null || apt-get install -y golang-go
        if ! command -v node >/dev/null || ! command -v npm >/dev/null; then apt-get install -y nodejs npm; fi
    else
        local pm
        pm=$(command -v dnf || command -v yum) || die '不支持的包管理器'
        "$pm" install -y postgresql-server postgresql nginx python3-pyyaml curl iproute ca-certificates tar git util-linux
        command -v go >/dev/null || "$pm" install -y golang
        if ! command -v node >/dev/null || ! command -v npm >/dev/null; then "$pm" install -y nodejs npm; fi
        if [[ ! -f /var/lib/pgsql/data/PG_VERSION && ! -d /var/lib/pgsql/data/base ]] && ! systemctl is-active --quiet postgresql; then
            postgresql-setup --initdb
        fi
    fi
    systemctl enable --now "${PG_SERVICE:-postgresql}"
}
native_site() {
    local site=/etc/nginx/conf.d/skyops.conf
    [[ $DOMAIN =~ ^[A-Za-z0-9][A-Za-z0-9.-]+[A-Za-z0-9]$ && $DOMAIN != *..* ]] || die '请提供有效站点域名'
    [[ -s /etc/skyops/tls/fullchain.pem && -s /etc/skyops/tls/privkey.pem ]] || die '请先放置 TLS 证书'
    [[ ! -e $site && ! -L $site ]] || die '已存在原生站点配置，请核实后手动部署'
    sed "s/skyops\.example\.com/$DOMAIN/g" "$COMMON/nginx-skyops.conf" > "$site"
    if ! nginx -t || ! systemctl enable --now nginx || ! systemctl reload nginx; then
        rm -f -- "$site"
        nginx -t && systemctl reload nginx || true
        die 'Nginx 检查或重载失败'
    fi
}
finish() {
    local rc=$?
    trap - EXIT INT TERM HUP
    set +e
    if [[ -n $STAGE && $STAGE == "$APP"/.build.* ]]; then rm -rf -- "$STAGE"; fi
    rm -f -- "$APP/.current-$$"
    if ((rc!=0 && ROLLBACK)); then
        printf '发布失败，恢复上一发布和服务单元。数据库保持现状。\n' >&2
        systemctl stop "$UNIT"
        if [[ -f $SNAP/unit ]]; then
            install -m 0644 "$SNAP/unit" "$UNITFILE"
        else
            systemctl disable "$UNIT"
            rm -f -- "$UNITFILE"
        fi
        systemctl daemon-reload
        if [[ -n $OLD ]]; then
            if activate "$OLD" && systemctl start "$UNIT" && health 25; then
                printf '旧版本已恢复且健康检查通过。\n' >&2
            else
                printf '旧版本未恢复健康，请检查日志及数据库兼容性。备份 %s\n' "$SNAP" >&2
            fi
        elif [[ -L $CURRENT && $(readlink "$CURRENT") == "$RELEASE" ]]; then
            unlink "$CURRENT"
        fi
    fi
    exit "$rc"
}
deploy() {
    local mode=$1 action=$2
    shift 2
    local prepare=0 prepared=0
    DOMAIN=
    while (($#)); do
        case "$1" in
            --prepare) prepare=1; shift ;;
            --activate-prepared) prepared=1; shift ;;
            --domain) DOMAIN=${2:?缺少域名}; shift 2 ;;
            --help|-h) echo 'BT: [--prepare | --activate-prepared]  Native install: --domain FQDN'; return ;;
            *) die "未知参数 $1" ;;
        esac
    done
    [[ $EUID == 0 ]] || die '需要 root'
    ((prepare+prepared<2)) || die '参数冲突'
    [[ $mode == bt || $((prepare+prepared)) == 0 ]] || die '仅宝塔支持分阶段操作'
    exec 9>/run/skyops-deploy.lock
    flock -n 9 || die '另一发布正在进行'
    if [[ $mode == native && $action == install ]]; then
        [[ -s /etc/skyops/tls/fullchain.pem && -s /etc/skyops/tls/privkey.pem ]] || die '缺少原生站点 TLS 证书'
        [[ ! -e /etc/nginx/conf.d/skyops.conf && ! -L /etc/nginx/conf.d/skyops.conf ]] || die '原生站点已存在'
        [[ -n $DOMAIN ]] || die '需要 --domain 域名'
        [[ ! -d /www/server/panel ]] || die '检测到宝塔，请使用 deploy/bt 安装'
        native_packages
    fi
    if [[ $mode == native && -d /www/server/panel ]]; then die '请使用宝塔升级脚本'; fi
    prerequisites
    layout
    OLD= STAGE= SNAP= RELEASE= ROLLBACK=0
    trap finish EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM HUP
    if [[ $action == upgrade ]]; then
        [[ -L $CURRENT && -f $UNITFILE ]] || die '缺少旧版本或服务单元'
        OLD=$(readlink -f "$CURRENT")
        [[ $(dirname "$OLD") == "$RELS" && -x $OLD/server && -f $DATA/configs/config.yaml ]] || die '旧版本不完整'
        runtime check
        health 3 || die '旧服务不健康，未开始升级'
    else
        [[ ! -e $CURRENT && ! -L $CURRENT ]] || die '已安装，请使用升级脚本'
        [[ -z $(ss -H -ltn 'sport = :8080') ]] || die '8080 已被占用'
        if [[ $mode == native && ! -e $ENVFILE ]]; then
            [[ ! -f /etc/xiagaoxiagmu/backend.env ]] || die '已有旧服务，请先执行 import-old'
            local used
            used=$(cd / && runuser -u postgres -- psql -XAt -d postgres -c "SELECT EXISTS(SELECT FROM pg_roles WHERE rolname='skyops') OR EXISTS(SELECT FROM pg_database WHERE datname='skyops')")
            [[ $used == f ]] || die '已有同名数据库或角色，拒绝接管'
            runtime init native
            runtime provision | (cd / && runuser -u postgres -- psql -X -v ON_ERROR_STOP=1 -d postgres)
        else
            runtime init "$mode"
        fi
    fi
    if ((prepared)); then
        [[ -L $APP/prepared ]] || die '找不到待发布版本'
        RELEASE=$(readlink -f "$APP/prepared")
        [[ $(dirname "$RELEASE") == "$RELS" && -x $RELEASE/server && $RELEASE != "$OLD" ]] || die '待发布目标无效'
    else
        build_release
        if ((prepare)); then
            ln -sfnT "$RELEASE" "$APP/prepared"
            echo "已构建 $RELEASE，尚未切换或重启服务"
            return 0
        fi
    fi
    SNAP=$BACK/$(date -u +%Y%m%dT%H%M%SZ)-$$
    install -d -m 0700 "$SNAP"
    if [[ -f $UNITFILE ]]; then install -m 0600 "$UNITFILE" "$SNAP/unit"; fi
    printf '%s\n' "$OLD" > "$SNAP/previous-release"
    if [[ -n $OLD ]]; then
        install -m 0600 "$OLD/server" "$SNAP/server"
        install -m 0600 "$DATA/configs/config.yaml" "$SNAP/config.yaml"
    fi
    ROLLBACK=1
    if [[ -n $OLD ]]; then systemctl stop "$UNIT"; fi
    if [[ $mode == native ]]; then
        if [[ -n $OLD ]]; then
            runtime dump > "$SNAP/database.dump.partial"
            pg_restore --list "$SNAP/database.dump.partial" > "$SNAP/contents"
            mv "$SNAP/database.dump.partial" "$SNAP/database.dump"
            sha256sum "$SNAP/database.dump" > "$SNAP/database.dump.sha256"
        fi
        runtime admin "$RELEASE" --migrate-dir "$RELEASE/migrations" --migrate-only
        if [[ $action == install ]]; then
            local password
            IFS= read -r -s -p '首次管理员密码 ' password </dev/tty
            echo
            printf '%s\n' "$password" | runtime admin "$RELEASE" --username admin --password-stdin
            unset password
        fi
    fi
    install -o root -g root -m 0644 "$COMMON/../$mode/$UNIT" "$UNITFILE"
    systemctl daemon-reload
    activate "$RELEASE"
    systemctl enable --now "$UNIT"
    health || die '健康检查失败，请检查 journalctl -u skyops-backend'
    if [[ $mode == native && $action == install ]]; then native_site; fi
    ROLLBACK=0
    if ((prepared)); then unlink "$APP/prepared"; fi
    printf 'SkyOps 健康检查通过。发布 %s，备份 %s\n' "$RELEASE" "$SNAP"
}
