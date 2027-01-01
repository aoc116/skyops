#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=master-common.sh
source "$HERE/master-common.sh"

src=$(cd "$HERE/../.." && pwd)
host=localhost
tls_cert=
tls_key=
admin_username=admin
admin_email=
with_guacd=false
password_stdin=false

usage() {
    cat <<'TXT'
Usage: sudo bash deploy/native/install-master.sh [options]
  --source DIR
  --host DOMAIN --tls-cert FILE --tls-key FILE
  --admin-username NAME --admin-email EMAIL
  --password-stdin
  --with-local-guacd
  --skip-nginx
Without TLS, the management UI listens only at 127.0.0.1:8090.
Use --skip-nginx on BT Panel hosts and configure the site with deploy/bt/README.md.
Set INITADMIN_PASSWORD or use --password-stdin or an interactive hidden prompt.
TXT
}

while (($#)); do
    case "$1" in
        --source|--host|--tls-cert|--tls-key|--admin-username|--admin-email)
            (($# >= 2)) || die "参数 $1 缺少值"
            case "$1" in
                --source) src=$2 ;; --host) host=$2 ;;
                --tls-cert) tls_cert=$2 ;; --tls-key) tls_key=$2 ;;
                --admin-username) admin_username=$2 ;; --admin-email) admin_email=$2 ;;
            esac
            shift 2 ;;
        --with-local-guacd) with_guacd=true; shift ;;
        --skip-nginx) SKIP_NGINX=true; shift ;;
        --password-stdin) password_stdin=true; shift ;;
        --help|-h) usage; exit 0 ;;
        *) usage; die "未知参数 $1" ;;
    esac
done
require_root
check_source "$src"

# Detach password input from build commands and avoid exporting it to children.
admin_password=${INITADMIN_PASSWORD:-}
unset INITADMIN_PASSWORD BOOTSTRAP_ADMIN_PASSWORD
if $password_stdin; then
    IFS= read -r admin_password || [[ -n $admin_password ]] || die "未读取到密码"
fi

initialize_admin() {
    local rc bin=${1:-$ROOT/current/initadmin}
    if run_admin "$bin" --username "$admin_username" --email "$admin_email" \
        </dev/null; then
        return
    else
        rc=$?
    fi
    [[ $rc == 3 ]] || die "管理员初始化失败"
    if [[ -z $admin_password ]]; then
        [[ -r /dev/tty ]] || die "非交互安装需要 --password-stdin 或 INITADMIN_PASSWORD"
        local confirm
        IFS= read -r -s -p "设置管理员密码（至少16字节）: " admin_password </dev/tty
        printf '\n' >/dev/tty
        IFS= read -r -s -p "再次输入密码: " confirm </dev/tty
        printf '\n' >/dev/tty
        [[ $admin_password == "$confirm" ]] || die "两次密码不一致"
        unset confirm
    fi
    printf '%s\n' "$admin_password" |
        run_admin "$bin" --username "$admin_username" --email "$admin_email" --password-stdin
    unset admin_password
}

if [[ -L $ROOT/current && ! -e $MAINTENANCE ]]; then
    load_env
    health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health" 3 ||
        die "现有安装不健康；请检查日志，不自动覆盖"
    initialize_admin
    info "已安装且健康；更新代码请使用 upgrade-master.sh"
    exit 0
fi
[[ ! -L $ROOT/current ]] || die "发现未完成的安装或升级，请按 README 恢复后再运行"

install_packages
ensure_users_dirs
ensure_toolchains
start_postgres
make_env
provision_database
write_config
build_release

# Off-line migrations and administrator initialization before listener starts.
run_admin "$RELEASE/initadmin" --migrate-dir "$RELEASE/migrations" --migrate-only
initialize_admin "$RELEASE/initadmin"
maintenance_on
activate_release "$RELEASE"
ensure_web_link

if $with_guacd; then
    [[ -f $SOURCE_DIR/deploy/native/install-guacd.sh ]] || die "缺少 Batch 9B install-guacd.sh"
    bash "$SOURCE_DIR/deploy/native/install-guacd.sh" --mode local
fi
install -m 0644 "$HERE/skyops-backend.service" "/etc/systemd/system/$UNIT"
systemctl daemon-reload
maintenance_on
install_nginx "$host" "$tls_cert" "$tls_key"
systemctl enable --now "$UNIT"

health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health" ||
    die "后端未就绪；维护状态已保留，请查看 journalctl -u $UNIT"
if ! check_loopback_listener; then
    systemctl stop "$UNIT"
    die "后端未限定环回监听，已停止服务；核对 config.yaml 与环境变量"
fi
if [[ $SKIP_NGINX == true ]]; then
    health_check "http://127.0.0.1:$BACKEND_PORT/api/v1/health" ||
        die "后端健康检查失败；维护状态已保留"
else
    frontend_health_check ||
        die "Nginx 健康检查失败；维护状态已保留"
fi
maintenance_off
info "SkyOps 部署完成，数据库健康"
if [[ $SKIP_NGINX == true ]]; then
    printf '请按 deploy/bt/README.md 将宝塔站点根目录指向 %s\n' "$WEB"
elif [[ -n $tls_cert ]]; then
    printf '管理后台：https://%s/\n' "$host"
else
    printf '管理后台：http://127.0.0.1:%s/（仅本机）\n' "$PREVIEW_PORT"
    printf '远程访问：ssh -L %s:127.0.0.1:%s 用户@服务器\n' "$PREVIEW_PORT" "$PREVIEW_PORT"
fi
if [[ $SKIP_NGINX != true ]]; then
    printf '健康检查：http://127.0.0.1:%s/healthz\n' "$PREVIEW_PORT"
fi
printf '后端健康检查：http://127.0.0.1:%s/api/v1/health\n' "$BACKEND_PORT"
