#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=master-common.sh
source "$HERE/master-common.sh"

src=$(cd "$HERE/../.." && pwd)
while (($#)); do
    case "$1" in
        --source) (($#>=2)) || die "--source 缺少路径"; src=$2; shift 2 ;;
        -h|--help) echo "Usage: sudo bash deploy/native/upgrade-master.sh [--source DIR]"; exit 0 ;;
        *) die "未知参数 $1" ;;
    esac
done
require_root
check_source "$src"
load_env
[[ -L $ROOT/current && ! -e $MAINTENANCE ]] || die "没有正常运行的安装或已处于维护状态"
old=$(readlink -f "$ROOT/current")
[[ $old == "$ROOT/releases/"* && -x $old/server ]] || die "旧发布目录无效"
systemctl is-active --quiet "$UNIT" || die "旧服务尚未运行"
health_check "http://127.0.0.1:$PREVIEW_PORT/healthz" 3 || die "旧健康检查失败，取消升级"
ensure_toolchains
build_release

backup="$ROOT/backups/$(date -u +%Y%m%dT%H%M%SZ)-$(openssl rand -hex 4)"
install -d -m 0700 "$backup"
printf '%s\n' "$old" >"$backup/previous-release"
install -m 0600 "$old/server" "$backup/server"
install -m 0600 "$old/initadmin" "$backup/initadmin"
install -m 0600 "$ENV_FILE" "$backup/backend.env"
cp -a "$STATE/configs" "$backup/configs"
chmod -R go-rwx "$backup"

# No new public requests while the app, schema and static assets are switching.
# This backend must be the sole writer of its dedicated database during rollout.
maintenance_on
rollback() {
    local rc=$1
    trap - EXIT ERR INT TERM
    set +e
    info "升级失败，恢复旧发布目录与服务（不自动覆盖数据库）"
    systemctl stop "$UNIT"
    if ! activate_release "$old" || [[ $(readlink -f "$ROOT/current") != "$old" ]] ||
       ! systemctl start "$UNIT"; then
        info "旧发布目录或服务启动失败；保留维护状态，备份：$backup"
        clean_staging
        exit 1
    fi
    if health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health" 15 &&
       health_check "http://127.0.0.1:$PREVIEW_PORT/healthz" 10 && check_loopback_listener; then
        maintenance_off
        info "旧服务健康，已恢复访问；新增数据库迁移保留"
    else
        info "旧服务不能在当前数据库 schema 上健康启动，保留维护状态"
        info "请核对备份并按 README 执行数据库恢复，备份目录：$backup"
    fi
    clean_staging
    exit "$((rc == 0 ? 1 : rc))"
}
# EXIT catches explicit exit/die as well as command errors.
trap 'rc=$?; if ((rc != 0)); then rollback "$rc"; else clean_staging; fi' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

systemctl stop "$UNIT"
info "在停止业务写入后备份 PostgreSQL"
PGPASSWORD=$DB_PASSWORD pg_dump -h 127.0.0.1 -p 5432 -U "$DB_USER" \
    -d "$DB_NAME" --format=custom --no-owner --no-privileges \
    --file="$backup/database.dump.partial"
pg_restore --list "$backup/database.dump.partial" >"$backup/database.contents"
mv -T "$backup/database.dump.partial" "$backup/database.dump"
sha256sum "$backup/database.dump" >"$backup/database.dump.sha256"
chmod 0600 "$backup/database.dump" "$backup/database.contents" "$backup/database.dump.sha256"

run_admin "$RELEASE/initadmin" --migrate-dir "$RELEASE/migrations" --migrate-only
activate_release "$RELEASE"
systemctl start "$UNIT"
health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health"
health_check "http://127.0.0.1:$PREVIEW_PORT/healthz"
check_loopback_listener
maintenance_off
trap clean_staging EXIT
trap - INT TERM
info "升级成功；备份目录：$backup"
info "新版本：$RELEASE"
