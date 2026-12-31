#!/usr/bin/env bash

set -Eeuo pipefail

PROGRAM="xiagaoxiagmu-guacd-installer"

GUACAMOLE_VERSION="${GUACAMOLE_VERSION:-1.6.0}"

MODE="local"

GUACD_PORT="4822"

TLS_LISTEN_ADDRESS="0.0.0.0"
TLS_LISTEN_PORT="4823"

TLS_CERT=""
TLS_KEY=""
CLIENT_CA=""
ALLOW_SOURCES="${RELAY_ALLOWED_SOURCES:-}"

INSTALL_DIR="/opt/xiagaoxiagmu/guacd"

CONFIG_DIR="/etc/xiagaoxiagmu/guacd"

TLS_CERT_DIR="/etc/stunnel/certs"

SERVICE_FILE="/etc/systemd/system/guacd.service"

TLS_SERVICE_FILE="/etc/systemd/system/guacd-relay-tls.service"

TLS_CONFIG_FILE="/etc/stunnel/guacd-relay.conf"

LOG_FILE="/var/log/xiagaoxiagmu-guacd-install.log"

OS_ID=""
OS_VERSION=""
PACKAGE_MANAGER=""

GUACD_BINARY=""

log() {
    printf '[%s] %s\n' "$(date '+%F %T')" "$*" | tee -a "$LOG_FILE"
}

fail() {
    log "ERROR: $*"
    exit 1
}

usage() {
    cat <<'EOF'
Usage:

  install-guacd.sh --mode local

  install-guacd.sh \
    --mode relay \
    --tls-cert /etc/ssl/relay/fullchain.pem \
    --tls-key /etc/ssl/relay/privkey.pem

Options:

  --mode local|relay
  --guacd-port PORT
  --listen-address ADDRESS
  --listen-port PORT
  --tls-cert FILE
  --tls-key FILE
  --client-ca FILE
  --allow-sources CIDR[,CIDR...]
  --version VERSION
  --help

Modes:

  local:
    guacd only listens on 127.0.0.1.

  relay:
    guacd listens on 127.0.0.1.
    stunnel provides public TLS ingress.

No container runtime is required.
EOF
}

parse_args() {
    while (($# > 0)); do
        case "$1" in
            --mode)
                MODE="${2:?missing mode}"
                shift 2
                ;;
            --guacd-port)
                GUACD_PORT="${2:?missing guacd port}"
                shift 2
                ;;
            --listen-address)
                TLS_LISTEN_ADDRESS="${2:?missing listen address}"
                shift 2
                ;;
            --listen-port)
                TLS_LISTEN_PORT="${2:?missing listen port}"
                shift 2
                ;;
            --tls-cert)
                TLS_CERT="${2:?missing TLS certificate}"
                shift 2
                ;;
            --tls-key)
                TLS_KEY="${2:?missing TLS private key}"
                shift 2
                ;;
            --client-ca)
                CLIENT_CA="${2:?missing client CA}"
                shift 2
                ;;
            --allow-sources)
                ALLOW_SOURCES="${2:?missing allowlist}"
                shift 2
                ;;
            --version)
                GUACAMOLE_VERSION="${2:?missing version}"
                shift 2
                ;;
            --help|-h)
                usage
                exit 0
                ;;
            *)
                fail "Unknown option: $1"
                ;;
        esac
    done
}

validate_integer() {
    local value="$1"
    local min="$2"
    local max="$3"

    [[ "$value" =~ ^[0-9]+$ ]] || return 1

    ((value >= min && value <= max))
}

validate_args() {
    [[ "$MODE" == "local" || "$MODE" == "relay" ]] ||
        fail "Invalid mode: $MODE"

    validate_integer "$GUACD_PORT" 1 65535 ||
        fail "Invalid guacd port"

    validate_integer "$TLS_LISTEN_PORT" 1 65535 ||
        fail "Invalid TLS listener port"

    [[ "$GUACAMOLE_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] ||
        fail "Invalid Guacamole version"

    if [[ "$MODE" == "relay" ]]; then
        [[ -f "$TLS_CERT" ]] ||
            fail "TLS certificate does not exist"

        [[ -f "$TLS_KEY" ]] ||
            fail "TLS private key does not exist"

        openssl x509 -in "$TLS_CERT" -noout >/dev/null 2>&1 ||
            fail "Invalid TLS certificate"

        openssl pkey -in "$TLS_KEY" -noout >/dev/null 2>&1 ||
            fail "Invalid TLS private key"

        if [[ "$TLS_LISTEN_ADDRESS" == "127.0.0.1" ||
              "$TLS_LISTEN_ADDRESS" == "::1" ]]; then
            fail "Relay TLS listener must not be loopback-only"
        fi

        [[ -n "$ALLOW_SOURCES" ]] ||
            fail "Relay mode requires --allow-sources or RELAY_ALLOWED_SOURCES"
    fi
}

detect_os() {
    [[ -f /etc/os-release ]] ||
        fail "Cannot identify operating system"

    . /etc/os-release

    OS_ID="${ID:-unknown}"
    OS_VERSION="${VERSION_ID:-unknown}"

    case "$OS_ID" in
        ubuntu|debian)
            PACKAGE_MANAGER="apt"
            ;;
        rocky|rhel|centos|almalinux|ol)
            if command -v dnf >/dev/null 2>&1; then
                PACKAGE_MANAGER="dnf"
            elif command -v yum >/dev/null 2>&1; then
                PACKAGE_MANAGER="yum"
            else
                fail "Neither dnf nor yum is available"
            fi
            ;;
        *)
            fail "Unsupported operating system: $OS_ID"
            ;;
    esac

    log "Operating system: $OS_ID $OS_VERSION"
    log "Package manager: $PACKAGE_MANAGER"
}

require_root() {
    [[ "$(id -u)" -eq 0 ]] ||
        fail "Run this script as root"
}

prepare_system() {
    mkdir -p "$(dirname "$LOG_FILE")"
    touch "$LOG_FILE"
    chmod 0600 "$LOG_FILE"

    export DEBIAN_FRONTEND=noninteractive
}

install_debian_dependencies() {
    apt-get update

    apt-get install -y \
        ca-certificates \
        curl \
        wget \
        tar \
        gzip \
        xz-utils \
        build-essential \
        pkg-config \
        autoconf \
        automake \
        libtool \
        libtool-bin \
        uuid-dev \
        libssl-dev \
        libcairo2-dev \
        libjpeg62-turbo-dev \
        libpng-dev \
        libwebp-dev \
        libpango1.0-dev \
        libssh2-1-dev \
        libtelnet-dev \
        libvncserver-dev \
        libwebsockets-dev \
        libpulse-dev \
        libavcodec-dev \
        libavformat-dev \
        libavutil-dev \
        libswscale-dev \
        libfreerdp-dev \
        freerdp2-dev \
        stunnel4 \
        openssl \
        curl

    log "Debian build dependencies installed"
}

install_rhel_dependencies() {
    "$PACKAGE_MANAGER" install -y \
        ca-certificates \
        curl \
        wget \
        tar \
        gzip \
        xz \
        gcc \
        gcc-c++ \
        make \
        autoconf \
        automake \
        libtool \
        pkgconf-pkg-config \
        uuid-devel \
        openssl-devel \
        cairo-devel \
        libjpeg-turbo-devel \
        libpng-devel \
        libwebp-devel \
        pango-devel \
        libssh2-devel \
        libtelnet-devel \
        libvncserver-devel \
        libwebsockets-devel \
        pulseaudio-libs-devel \
        freerdp-devel \
        stunnel \
        openssl

    log "RHEL build dependencies installed"
}

install_dependencies() {
    if [[ "$PACKAGE_MANAGER" == "apt" ]]; then
        install_debian_dependencies
    else
        if [[ "$PACKAGE_MANAGER" == "dnf" ]]; then
            "$PACKAGE_MANAGER" install -y epel-release || true
        fi

        install_rhel_dependencies
    fi
}

install_native_packages() {
    if [[ "$PACKAGE_MANAGER" == "apt" ]]; then
        apt-get install -y guacd libguac-client-rdp0 || true
    else
        "$PACKAGE_MANAGER" install -y \
            guacd \
            libguac-client-rdp \
            guacamole-server || true
    fi

    if command -v guacd >/dev/null 2>&1; then
        GUACD_BINARY="$(command -v guacd)"
    fi
}

build_guacamole_from_source() {
    log "Native package unavailable or incomplete. Building official source."

    local workdir
    workdir="$(mktemp -d /tmp/xiagaoxiagmu-guacd.XXXXXX)"

    trap 'rm -rf "$workdir"' RETURN

    local archive
    archive="guacamole-server-${GUACAMOLE_VERSION}.tar.gz"

    local url
    url="https://downloads.apache.org/guacamole/${GUACAMOLE_VERSION}/source/${archive}"

    log "Downloading ${archive}"

    curl \
        --fail \
        --location \
        --retry 3 \
        --connect-timeout 15 \
        --output "${workdir}/${archive}" \
        "$url"

    tar -xzf "${workdir}/${archive}" -C "$workdir"

    cd "${workdir}/guacamole-server-${GUACAMOLE_VERSION}"

    ./configure \
        --prefix=/usr/local \
        --disable-guacenc \
        --disable-guaclog

    make -j"$(nproc)"

    make install

    ldconfig

    GUACD_BINARY="/usr/local/sbin/guacd"

    [[ -x "$GUACD_BINARY" ]] ||
        fail "Source build did not produce guacd"

    log "Guacamole server built successfully"
}

check_rdp_plugin() {
    local found=""

    for path in \
        /usr/lib/guacamole/libguac-client-rdp.so \
        /usr/lib64/guacamole/libguac-client-rdp.so \
        /usr/local/lib/guacamole/libguac-client-rdp.so \
        /usr/lib/x86_64-linux-gnu/guacamole/libguac-client-rdp.so
    do
        if [[ -f "$path" ]]; then
            found="$path"
            break
        fi
    done

    if [[ -z "$found" ]]; then
        log "RDP plugin not found in standard paths"

        local plugin
        plugin="$(find \
            /usr/lib \
            /usr/lib64 \
            /usr/local/lib \
            -name 'libguac-client-rdp.so' \
            -print -quit 2>/dev/null || true)"

        [[ -n "$plugin" ]] ||
            fail "Guacamole RDP plugin is missing"

        found="$plugin"
    fi

    log "RDP plugin found: $found"
}

create_service_user() {
    if ! id guacd >/dev/null 2>&1; then
        useradd \
            --system \
            --home-dir /var/lib/guacd \
            --create-home \
            --shell /usr/sbin/nologin \
            guacd
    fi

    install -d -o guacd -g guacd -m 0750 \
        /var/lib/guacd \
        /var/log/guacd

    install -d -o root -g root -m 0755 \
        "$INSTALL_DIR" \
        "$CONFIG_DIR"
}

install_guacd_binary() {
    if [[ -z "$GUACD_BINARY" ]]; then
        GUACD_BINARY="$(command -v guacd || true)"
    fi

    if [[ -z "$GUACD_BINARY" ]]; then
        fail "guacd binary not found"
    fi

    if [[ "$GUACD_BINARY" != "/usr/sbin/guacd" ]]; then
        ln -sfn "$GUACD_BINARY" /usr/sbin/guacd
    fi

    /usr/sbin/guacd --version || true
}

install_guacd_unit() {
    cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=Apache Guacamole Proxy Daemon
Documentation=https://guacamole.apache.org/
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=guacd
Group=guacd

RuntimeDirectory=guacd
RuntimeDirectoryMode=0750

StateDirectory=guacd
StateDirectoryMode=0750

ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -p ${GUACD_PORT} -L info

Restart=on-failure
RestartSec=3s

NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
LockPersonality=true

LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

    chmod 0644 "$SERVICE_FILE"
}

install_stunnel_unit() {
    local binary

    binary="$(command -v stunnel || command -v stunnel4 || true)"

    [[ -n "$binary" ]] ||
        fail "stunnel binary not found"

    mkdir -p /etc/stunnel
    chmod 0750 /etc/stunnel

    local installed_cert="${TLS_CERT_DIR}/relay-fullchain.pem"
    local installed_key="${TLS_CERT_DIR}/relay-privkey.pem"

    install -d -o root -g guacd -m 0750 "$TLS_CERT_DIR"

    install \
        -o root \
        -g guacd \
        -m 0644 \
        "$TLS_CERT" \
        "$installed_cert"

    install \
        -o root \
        -g guacd \
        -m 0640 \
        "$TLS_KEY" \
        "$installed_key"

    local client_ca_file="${TLS_CERT_DIR}/client-ca.pem"
    if [[ -n "$CLIENT_CA" ]]; then
        install -o root -g guacd -m 0644 "$CLIENT_CA" "$client_ca_file"
    elif [[ ! -f "$client_ca_file" ]]; then
        openssl req -x509 -newkey rsa:3072 -sha256 -days 825 -nodes \
            -subj "/CN=xiagaoxiagmu-relay-client-ca" \
            -keyout "${TLS_CERT_DIR}/client-ca.key" \
            -out "$client_ca_file"
        chmod 0640 "${TLS_CERT_DIR}/client-ca.key"
        openssl req -newkey rsa:3072 -nodes -sha256 \
            -subj "/CN=xiagaoxiagmu-control-plane" \
            -keyout "${TLS_CERT_DIR}/client.key" \
            -out "${TLS_CERT_DIR}/client.csr"
        openssl x509 -req -in "${TLS_CERT_DIR}/client.csr" \
            -CA "$client_ca_file" -CAkey "${TLS_CERT_DIR}/client-ca.key" \
            -CAcreateserial -days 825 -sha256 \
            -out "${TLS_CERT_DIR}/client.pem"
        chmod 0640 "${TLS_CERT_DIR}/client.key"
        log "Generated relay mTLS client materials in ${TLS_CERT_DIR}"
    fi

    cat > "$TLS_CONFIG_FILE" <<EOF
foreground = yes
pid = /run/guacd-relay-tls.pid

socket = l:TCP_NODELAY=1
socket = r:TCP_NODELAY=1

[guacd-relay]
accept = ${TLS_LISTEN_ADDRESS}:${TLS_LISTEN_PORT}
connect = 127.0.0.1:${GUACD_PORT}

cert = ${installed_cert}
key = ${installed_key}
CAfile = ${client_ca_file}
verify = 2
sslVersionMin = TLSv1.2
TIMEOUTclose = 0
EOF

    IFS=',' read -r -a sources <<< "$ALLOW_SOURCES"
    if command -v iptables >/dev/null 2>&1; then
        iptables -C INPUT -p tcp --dport "$TLS_LISTEN_PORT" -j XIAG_RELAY 2>/dev/null ||
            iptables -N XIAG_RELAY 2>/dev/null || true
        iptables -F XIAG_RELAY 2>/dev/null || true
        for cidr in "${sources[@]}"; do
            [[ -n "$cidr" ]] || continue
            iptables -A XIAG_RELAY -s "$cidr" -j ACCEPT
        done
        iptables -A XIAG_RELAY -j DROP
        iptables -C INPUT -p tcp --dport "$TLS_LISTEN_PORT" -j XIAG_RELAY 2>/dev/null ||
            iptables -I INPUT -p tcp --dport "$TLS_LISTEN_PORT" -j XIAG_RELAY
    fi

    chmod 0640 "$TLS_CONFIG_FILE"

    cat > "$TLS_SERVICE_FILE" <<EOF
[Unit]
Description=Guacamole Relay TLS Gateway
After=network-online.target guacd.service
Wants=network-online.target
Requires=guacd.service

[Service]
Type=simple
User=guacd
Group=guacd

RuntimeDirectory=guacd-relay
RuntimeDirectoryMode=0750

ExecStart=${binary} ${TLS_CONFIG_FILE}

Restart=on-failure
RestartSec=3s

NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true

LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

    chmod 0644 "$TLS_SERVICE_FILE"

    log "TLS listener configured: ${TLS_LISTEN_ADDRESS}:${TLS_LISTEN_PORT}"
    log "TLS certificate copy: ${installed_cert}"
    log "After ACME renewal, run deploy/native/acme-deploy-hook.sh"
}

disable_old_tls_service() {
    systemctl disable --now guacd-relay-tls.service >/dev/null 2>&1 || true

    rm -f "$TLS_SERVICE_FILE"
    rm -f "$TLS_CONFIG_FILE"
}

start_services() {
    systemctl daemon-reload

    systemctl enable guacd.service
    systemctl restart guacd.service

    if [[ "$MODE" == "relay" ]]; then
        systemctl enable guacd-relay-tls.service
        systemctl restart guacd-relay-tls.service
    else
        disable_old_tls_service
        systemctl daemon-reload
    fi

    sleep 2

    systemctl is-active --quiet guacd.service ||
        fail "guacd service failed"

    if [[ "$MODE" == "relay" ]]; then
        systemctl is-active --quiet guacd-relay-tls.service ||
            fail "TLS relay service failed"
    fi
}

verify_listener() {
    if ! command -v ss >/dev/null 2>&1; then
        log "ss command unavailable; skip listener check"
        return
    fi

    ss -lntp | grep -E ":${GUACD_PORT}[[:space:]]" ||
        fail "guacd loopback listener not found"

    if [[ "$MODE" == "relay" ]]; then
        ss -lntp | grep -E ":${TLS_LISTEN_PORT}[[:space:]]" ||
            fail "TLS listener not found"
    fi
}

print_result() {
    cat <<EOF

====================================================
 Guacamole native installation completed
====================================================

Mode:                 ${MODE}
Guacamole version:    ${GUACAMOLE_VERSION}
RDP plugin:           installed
guacd bind:           127.0.0.1:${GUACD_PORT}

EOF

    if [[ "$MODE" == "relay" ]]; then
        cat <<EOF
TLS listener:         ${TLS_LISTEN_ADDRESS}:${TLS_LISTEN_PORT}
TLS certificate:      ${TLS_CERT_DIR}/relay-fullchain.pem
TLS private key:      ${TLS_CERT_DIR}/relay-privkey.pem

Remote relay endpoint:
  ${TLS_LISTEN_ADDRESS}:${TLS_LISTEN_PORT}

Renewal:
  RELAY_TLS_CERT=/path/fullchain.pem RELAY_TLS_KEY=/path/privkey.pem \\
    deploy/native/acme-deploy-hook.sh

EOF
    fi

    cat <<EOF
Services:

  systemctl status guacd
  journalctl -u guacd -f

EOF

    if [[ "$MODE" == "relay" ]]; then
        cat <<EOF
  systemctl status guacd-relay-tls
  journalctl -u guacd-relay-tls -f

EOF
    fi

    cat <<EOF
guacd local port is never exposed publicly.

====================================================
EOF
}

main() {
    parse_args "$@"
    require_root
    prepare_system
    validate_args
    detect_os
    install_dependencies
    install_native_packages

    if [[ -z "$GUACD_BINARY" ]] ||
       ! check_rdp_plugin >/dev/null 2>&1
    then
        build_guacamole_from_source
    fi

    check_rdp_plugin
    create_service_user
    install_guacd_binary
    install_guacd_unit

    if [[ "$MODE" == "relay" ]]; then
        install_stunnel_unit
    else
        disable_old_tls_service
    fi

    start_services
    verify_listener
    print_result

    log "Installation completed"
}

main "$@"
