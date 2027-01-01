#!/usr/bin/env bash

set -Eeuo pipefail

# ACME deploy hook for relay TLS certificates.
# Install with certbot, for example:
#   certbot renew --deploy-hook /www/wwwroot/skyops/src/deploy/native/acme-deploy-hook.sh
#
# Required environment:
#   RELAY_TLS_CERT  renewed fullchain path
#   RELAY_TLS_KEY   renewed private key path

CERT_DIR="/etc/stunnel/certs"
INSTALLED_CERT="${CERT_DIR}/relay-fullchain.pem"
INSTALLED_KEY="${CERT_DIR}/relay-privkey.pem"

fail() {
    printf 'ERROR: %s\n' "$*" >&2
    exit 1
}

[[ "$(id -u)" -eq 0 ]] || fail "run as root"

TLS_CERT="${RELAY_TLS_CERT:-${RENEWED_LINEAGE:+$RENEWED_LINEAGE/fullchain.pem}}"
TLS_KEY="${RELAY_TLS_KEY:-${RENEWED_LINEAGE:+$RENEWED_LINEAGE/privkey.pem}}"

[[ -n "$TLS_CERT" && -f "$TLS_CERT" ]] || fail "renewed certificate not found"
[[ -n "$TLS_KEY" && -f "$TLS_KEY" ]] || fail "renewed private key not found"

id guacd >/dev/null 2>&1 || fail "guacd user does not exist"

install -d -o root -g guacd -m 0750 "$CERT_DIR"

install -o root -g guacd -m 0644 "$TLS_CERT" "$INSTALLED_CERT"
install -o root -g guacd -m 0640 "$TLS_KEY" "$INSTALLED_KEY"

if systemctl is-enabled --quiet guacd-relay-tls.service; then
    systemctl restart guacd-relay-tls.service
fi
