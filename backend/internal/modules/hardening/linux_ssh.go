package hardening

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

var (
	ErrInvalidSSHPort         = errors.New("invalid SSH port")
	ErrInvalidCIDR            = errors.New("invalid CIDR whitelist")
	ErrWhitelistMissingSource = errors.New("whitelist does not contain platform source IP")
	ErrInvalidPassword        = errors.New("generated password does not meet requirements")
)

type LinuxSSHOptions struct {
	JobID int64

	OriginalPort int
	TargetPort   int

	AllowedCIDRs []string

	RepairSSHLogin bool

	ChangePassword bool
	Password       string

	PasswordLength int

	RequireUpper  bool
	RequireLower  bool
	RequireDigit  bool
	RequireSymbol bool

	WatchdogSeconds int

	PlatformSourceIP string

	RunFirewall bool
}

type LinuxSSHPayload struct {
	JobID int64 `json:"job_id"`

	OriginalPort int `json:"original_port"`
	TargetPort   int `json:"target_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	RepairSSHLogin bool `json:"repair_ssh_login"`

	ChangePassword bool `json:"change_password"`

	Password string `json:"password"`

	WatchdogSeconds int `json:"watchdog_seconds"`

	PlatformSourceIP string `json:"platform_source_ip"`

	RunFirewall bool `json:"run_firewall"`
}

type LinuxSSHPlan struct {
	Command       string
	Script        []byte
	Payload       []byte
	ManagerScript []byte
	ScriptHash    string
}

func GenerateStrongPassword(
	length int,
	requireUpper bool,
	requireLower bool,
	requireDigit bool,
	requireSymbol bool,
) (string, error) {
	if length < 16 || length > 128 {
		return "", ErrInvalidPassword
	}

	upper := "ABCDEFGHJKLMNPQRSTUVWXYZ"
	lower := "abcdefghijkmnopqrstuvwxyz"
	digits := "23456789"
	symbols := "!#$%&()*+,-./=?@[]^_{|}~"

	groups := make([]string, 0, 4)

	if requireUpper {
		groups = append(groups, upper)
	}

	if requireLower {
		groups = append(groups, lower)
	}

	if requireDigit {
		groups = append(groups, digits)
	}

	if requireSymbol {
		groups = append(groups, symbols)
	}

	if len(groups) == 0 {
		return "", ErrInvalidPassword
	}

	alphabet := strings.Join(groups, "")

	password := make([]byte, length)

	for i, group := range groups {
		index, err := secureRandomIndex(len(group))
		if err != nil {
			return "", err
		}

		password[i] = group[index]
	}

	for i := len(groups); i < length; i++ {
		index, err := secureRandomIndex(len(alphabet))
		if err != nil {
			return "", err
		}

		password[i] = alphabet[index]
	}

	for i := len(password) - 1; i > 0; i-- {
		index, err := secureRandomIndex(i + 1)
		if err != nil {
			return "", err
		}

		password[i], password[index] = password[index], password[i]
	}

	result := string(password)

	if strings.ContainsAny(result, ":\r\n\x00") {
		return "", ErrInvalidPassword
	}

	return result, nil
}

func secureRandomIndex(max int) (int, error) {
	if max <= 0 {
		return 0, ErrInvalidPassword
	}

	limit := uint64(max)

	var raw [8]byte

	for {
		if _, err := rand.Read(raw[:]); err != nil {
			return 0, err
		}

		value := uint64(raw[0])<<56 |
			uint64(raw[1])<<48 |
			uint64(raw[2])<<40 |
			uint64(raw[3])<<32 |
			uint64(raw[4])<<24 |
			uint64(raw[5])<<16 |
			uint64(raw[6])<<8 |
			uint64(raw[7])

		threshold := -limit % limit

		if value >= threshold {
			return int(value % limit), nil
		}
	}
}

func ValidatePassword(
	password string,
	length int,
	requireUpper bool,
	requireLower bool,
	requireDigit bool,
	requireSymbol bool,
) error {
	if len(password) < length ||
		len(password) > 512 ||
		strings.ContainsAny(password, ":\r\n\x00") {
		return ErrInvalidPassword
	}

	var (
		upper  bool
		lower  bool
		digit  bool
		symbol bool
	)

	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			symbol = true
		}
	}

	if requireUpper && !upper ||
		requireLower && !lower ||
		requireDigit && !digit ||
		requireSymbol && !symbol {
		return ErrInvalidPassword
	}

	return nil
}

func ValidateSSHPort(port int) error {
	if port < 1024 || port > 65535 {
		return ErrInvalidSSHPort
	}

	return nil
}

func ValidateCIDRs(
	cidrs []string,
	sourceIP string,
) ([]string, error) {
	if len(cidrs) == 0 || len(cidrs) > 256 {
		return nil, ErrInvalidCIDR
	}

	normalized := make([]string, 0, len(cidrs))

	networks := make([]netip.Prefix, 0, len(cidrs))

	seen := make(map[string]struct{})

	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)

		if raw == "" ||
			strings.ContainsAny(raw, "\r\n\t ") {
			return nil, ErrInvalidCIDR
		}

		prefix, err := netip.ParsePrefix(raw)

		if err != nil {
			address, addressErr := netip.ParseAddr(raw)

			if addressErr != nil {
				return nil, ErrInvalidCIDR
			}

			prefix = netip.PrefixFrom(
				address,
				address.BitLen(),
			)
		}

		prefix = prefix.Masked()

		if !prefix.IsValid() ||
			prefix.Addr().IsUnspecified() ||
			prefix.Addr().IsMulticast() {
			return nil, ErrInvalidCIDR
		}

		if prefix.Addr().Is6() &&
			prefix.Addr().Is4In6() {
			return nil, ErrInvalidCIDR
		}

		key := prefix.String()

		if _, exists := seen[key]; exists {
			continue
		}

		seen[key] = struct{}{}

		normalized = append(normalized, key)
		networks = append(networks, prefix)
	}

	sourceIP = strings.TrimSpace(sourceIP)

	if sourceIP == "" {
		return nil, ErrWhitelistMissingSource
	}

	source, err := netip.ParseAddr(sourceIP)

	if err != nil {
		return nil, ErrWhitelistMissingSource
	}

	sourceIncluded := false

	for _, network := range networks {
		if network.Contains(source) {
			sourceIncluded = true
			break
		}
	}

	if !sourceIncluded {
		return nil, ErrWhitelistMissingSource
	}

	return normalized, nil
}

func BuildLinuxSSHPlan(
	options LinuxSSHOptions,
) (*LinuxSSHPlan, error) {
	if options.JobID <= 0 {
		return nil, errors.New("invalid hardening job ID")
	}

	if err := ValidateSSHPort(options.TargetPort); err != nil {
		return nil, err
	}

	if options.OriginalPort < 1 ||
		options.OriginalPort > 65535 {
		return nil, ErrInvalidSSHPort
	}

	if options.TargetPort == options.OriginalPort {
		return nil, errors.New("target SSH port must differ from original port")
	}

	if options.WatchdogSeconds == 0 {
		options.WatchdogSeconds = 240
	}

	if options.WatchdogSeconds < 60 ||
		options.WatchdogSeconds > 900 {
		return nil, errors.New("watchdog timeout must be between 60 and 900 seconds")
	}

	normalizedCIDRs, err := ValidateCIDRs(
		options.AllowedCIDRs,
		options.PlatformSourceIP,
	)

	if err != nil {
		return nil, err
	}

	if options.ChangePassword {
		if err := ValidatePassword(
			options.Password,
			options.PasswordLength,
			options.RequireUpper,
			options.RequireLower,
			options.RequireDigit,
			options.RequireSymbol,
		); err != nil {
			return nil, err
		}
	}

	payload := LinuxSSHPayload{
		JobID:            options.JobID,
		OriginalPort:     options.OriginalPort,
		TargetPort:       options.TargetPort,
		AllowedCIDRs:     normalizedCIDRs,
		RepairSSHLogin:   options.RepairSSHLogin,
		ChangePassword:   options.ChangePassword,
		Password:         options.Password,
		WatchdogSeconds:  options.WatchdogSeconds,
		PlatformSourceIP: options.PlatformSourceIP,
		RunFirewall:      options.RunFirewall,
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	payloadEncoded := base64.StdEncoding.EncodeToString(payloadJSON)

	manager := []byte(linuxSSHManagerScript)

	managerEncoded := base64.StdEncoding.EncodeToString(manager)

	scriptText := strings.ReplaceAll(
		linuxSSHScript,
		"MANAGER_SCRIPT_BASE64",
		managerEncoded,
	)

	script := []byte(scriptText)

	scriptEncoded := base64.StdEncoding.EncodeToString(script)

	command := "bash -c \"$(printf '%s' '" +
		scriptEncoded +
		"' | base64 -d)\""

	return &LinuxSSHPlan{
		Command:       command,
		Script:        script,
		Payload:       []byte(payloadEncoded + "\n"),
		ManagerScript: manager,
		ScriptHash:    fmt.Sprintf("%x", sha256.Sum256(script)),
	}, nil
}

func sha256Sum(data []byte) [32]byte {
	return sha256.Sum256(data)
}

func ParseSSHConnectionSource(value string) (string, error) {
	fields := strings.Fields(value)

	if len(fields) != 4 {
		return "", errors.New("invalid SSH_CONNECTION")
	}

	if net.ParseIP(fields[0]) == nil {
		return "", errors.New("invalid SSH client IP")
	}

	if _, err := strconv.Atoi(fields[1]); err != nil {
		return "", errors.New("invalid SSH client port")
	}

	if net.ParseIP(fields[2]) == nil {
		return "", errors.New("invalid SSH server IP")
	}

	if _, err := strconv.Atoi(fields[3]); err != nil {
		return "", errors.New("invalid SSH server port")
	}

	return fields[0], nil
}

const linuxSSHScript = `#!/usr/bin/env bash
set -Eeuo pipefail
set +x
umask 077

BASE="/var/lib/xiagaoxiagmu-hardening"
FW="/etc/xiagaoxiagmu-hardening"
UNIT="/etc/systemd/system/xiagaoxiagmu-ssh-firewall@.service"
SSHD_CONFIG="/etc/ssh/sshd_config"

die() {
    printf '%s\n' "$1" >&2
    exit 1
}

[[ "$(id -u)" -eq 0 ]] || die "root privilege required"

for command_name in systemctl ss flock awk sed sort iptables; do
    command -v "$command_name" >/dev/null 2>&1 ||
        die "missing required command"
done

[[ -d /run/systemd/system ]] || die "systemd is required"

[[ -f "$SSHD_CONFIG" && ! -L "$SSHD_CONFIG" ]] ||
    die "sshd_config must be a regular file"

for socket_unit in ssh.socket sshd.socket; do
    if systemctl is-active --quiet "$socket_unit"; then
        die "SSH socket activation is enabled"
    fi
done

SSHD="$(command -v sshd || true)"
[[ -n "$SSHD" ]] || SSHD="/usr/sbin/sshd"

[[ -x "$SSHD" ]] || die "sshd executable not found"

systemctl is-active --quiet ssh.service ||
systemctl is-active --quiet sshd.service ||
die "no active SSH service"

if systemctl is-active --quiet ssh.service; then
    SSH_SERVICE="ssh"
else
    SSH_SERVICE="sshd"
fi

"$SSHD" -t -f "$SSHD_CONFIG" ||
    die "current sshd configuration is invalid"

CURRENT_PORT="$("$SSHD" -T -f "$SSHD_CONFIG" |
    awk '$1 == "port" && !seen++ { print $2 }')"

[[ "$CURRENT_PORT" =~ ^[0-9]+$ ]] ||
    die "cannot determine current SSH port"

read -r CLIENT_IP CLIENT_PORT SERVER_IP SERVER_PORT \
    <<< "${SSH_CONNECTION:-}"

[[ -n "$CLIENT_IP" ]] ||
    die "SSH_CONNECTION is unavailable"

IFS= read -r PAYLOAD_B64 ||
    die "missing hardening payload"

[[ "$PAYLOAD_B64" =~ ^[A-Za-z0-9+/=]+$ ]] ||
    die "invalid hardening payload"

PAYLOAD="$(printf '%s' "$PAYLOAD_B64" | base64 -d)" ||
    die "cannot decode hardening payload"

command -v python3 >/dev/null ||
    die "python3 is required"

eval "$(
python3 -c '
import json,sys,shlex
d=json.loads(sys.stdin.read())
required=["job_id","target_port","original_port","watchdog_seconds"]
for k in required:
    if k not in d: raise SystemExit(1)
for k in required:
    print(k.upper()+"="+shlex.quote(str(d[k])))
for k in ["repair_ssh_login","change_password","run_firewall"]:
    print(k.upper()+"="+("yes" if d.get(k) else "no"))
print("NEW_PASSWORD="+shlex.quote(str(d.get("password",""))))
print("PLATFORM_SOURCE="+shlex.quote(str(d.get("platform_source_ip",""))))
print("ALLOWED_CIDRS_B64="+shlex.quote(__import__("base64").b64encode(json.dumps(d.get("allowed_cidrs",[])).encode()).decode()))
' <<< "$PAYLOAD"
)" || die "invalid hardening payload"

unset PAYLOAD PAYLOAD_B64

JOB_DIR="$BASE/$JOB_ID"
PENDING="$BASE/pending"

[[ "$TARGET_PORT" =~ ^[0-9]+$ ]] ||
    die "invalid target port"

((TARGET_PORT >= 1024 && TARGET_PORT <= 65535)) ||
    die "target port out of range"

[[ "$ORIGINAL_PORT" == "$CURRENT_PORT" ]] ||
    die "original SSH port changed since planning"

((WATCHDOG_SECONDS >= 60 && WATCHDOG_SECONDS <= 900)) ||
    die "invalid watchdog timeout"

[[ "$PLATFORM_SOURCE" == "$CLIENT_IP" ]] ||
    die "platform source address mismatch"

mkdir -p "$BASE"
chmod 0700 "$BASE"

exec 9>"$BASE/lock"
flock -x 9

[[ ! -e "$JOB_DIR" ]] ||
    die "hardening job already exists"

mkdir -m 0700 "$JOB_DIR"

cp -p "$SSHD_CONFIG" "$JOB_DIR/backup" ||
    die "cannot backup sshd_config"

cleanup_on_failure() {
    local rc=$?
    if ((rc != 0)); then
        if [[ -f "$JOB_DIR/backup" ]]; then
            cp -p "$JOB_DIR/backup" "$SSHD_CONFIG" || true
            "$SSHD" -t -f "$SSHD_CONFIG" || true
            systemctl reload "$SSH_SERVICE" || true
        fi
    fi
}
trap cleanup_on_failure EXIT

python3 - "$ALLOWED_CIDRS_B64" "$CLIENT_IP" <<'PY'
import base64
import ipaddress
import json
import sys

cidrs=json.loads(base64.b64decode(sys.argv[1]))
source=ipaddress.ip_address(sys.argv[2])
if not cidrs:
    raise SystemExit("empty whitelist")
networks=[ipaddress.ip_network(item,strict=False) for item in cidrs]
if not any(source in network for network in networks):
    raise SystemExit("platform source IP is not whitelisted")
PY

if ss -H -ltn | awk -v p="$TARGET_PORT" '
{
  endpoint=$4
  sub(/^.*:/,"",endpoint)
  if (endpoint == p) found=1
}
END { exit !found }
'; then
    die "target SSH port is occupied"
fi

python3 - "$JOB_DIR/backup" "$JOB_DIR/stage" "$JOB_DIR/final" \
    "$ORIGINAL_PORT" "$TARGET_PORT" "$REPAIR_SSH_LOGIN" <<'PY'
import sys

source,stage,final,old,new,repair=sys.argv[1:]
old=int(old)
new=int(new)

with open(source,encoding="utf-8") as f:
    lines=f.readlines()

result=[]
in_match=False

for line in lines:
    stripped=line.lstrip()

    if stripped.lower().startswith("match "):
        in_match=True

    if not in_match and stripped.lower().startswith("port "):
        continue

    result.append(line)

header=[]
if repair=="yes":
    header.extend([
        "PermitRootLogin yes\n",
        "PasswordAuthentication yes\n"
    ])

header.extend([
    "Port "+str(old)+"\n",
    "Port "+str(new)+"\n"
])

with open(stage,"w",encoding="utf-8") as f:
    f.writelines(header+result)

header=[]
if repair=="yes":
    header.extend([
        "PermitRootLogin yes\n",
        "PasswordAuthentication yes\n"
    ])

header.append("Port "+str(new)+"\n")

with open(final,"w",encoding="utf-8") as f:
    f.writelines(header+result)
PY

"$SSHD" -t -f "$JOB_DIR/stage" ||
    die "staging configuration syntax invalid"

"$SSHD" -t -f "$JOB_DIR/final" ||
    die "final configuration syntax invalid"

STAGE_PORTS="$("$SSHD" -T -f "$JOB_DIR/stage" |
    awk '$1=="port"{print $2}' | sort -nu)"

printf '%s\n' "$STAGE_PORTS" | grep -qx "$ORIGINAL_PORT" ||
    die "staging config does not retain original port"

printf '%s\n' "$STAGE_PORTS" | grep -qx "$TARGET_PORT" ||
    die "staging config does not enable target port"

firewall_remove() {
    local port="$1"
    local binary
    local chain="SKYSSH31_${port}"

    for binary in iptables ip6tables; do
        command -v "$binary" >/dev/null 2>&1 || continue

        while "$binary" -w -C INPUT \
            -p tcp --dport "$port" -j "$chain" \
            2>/dev/null; do
            "$binary" -w -D INPUT \
                -p tcp --dport "$port" -j "$chain" || return 1
        done

        if "$binary" -w -S "$chain" >/dev/null 2>&1; then
            "$binary" -w -F "$chain" &&
            "$binary" -w -X "$chain" || return 1
        fi
    done
}

firewall_load() {
    local port="$1"
    local binary
    local cidr
    local family
    local chain="SKYSSH31_${port}"

    firewall_remove "$port" || return 1

    for binary in iptables ip6tables; do
        if ! command -v "$binary" >/dev/null 2>&1; then
            if [[ "$binary" == "ip6tables" ]] &&
               [[ ! -e /proc/net/if_inet6 ]]; then
                continue
            fi
            return 1
        fi

        "$binary" -w -N "$chain" || return 1

        if [[ "$binary" == "iptables" ]]; then
            family=4
        else
            family=6
        fi

        while IFS= read -r cidr; do
            [[ -n "$cidr" ]] || continue

            if [[ "$family" == "4" && "$cidr" == *:* ]]; then
                continue
            fi

            if [[ "$family" == "6" && "$cidr" != *:* ]]; then
                continue
            fi

            "$binary" -w -A "$chain" \
                -s "$cidr" -j ACCEPT || return 1
        done < "$JOB_DIR/cidrs"

        "$binary" -w -A "$chain" -j DROP || return 1

        "$binary" -w -I INPUT 1 \
            -p tcp --dport "$port" \
            -j "$chain" || return 1
    done
}

python3 - "$ALLOWED_CIDRS_B64" "$JOB_DIR/cidrs" <<'PY'
import base64,json,sys
items=json.loads(base64.b64decode(sys.argv[1]))
with open(sys.argv[2],"w",encoding="utf-8") as f:
    for item in items:
        f.write(item+"\n")
PY

SEL_NEW=no

if command -v getenforce >/dev/null 2>&1 &&
   [[ "$(getenforce)" == "Enforcing" ]]; then
    command -v semanage >/dev/null ||
        die "SELinux enabled but semanage unavailable"

    if semanage port -a -t ssh_port_t -p tcp "$TARGET_PORT" 2>/dev/null; then
        SEL_NEW=yes
    else
        semanage port -l |
            awk -v p="$TARGET_PORT" '
            $1=="ssh_port_t" && $2=="tcp" {
                for (i=3;i<=NF;i++) {
                    gsub(/,/,"",$i)
                    if ($i==p) found=1
                }
            }
            END { exit !found }
            ' || die "SELinux port mapping conflict"
    fi
fi

FW_NEW=no

if [[ "$RUN_FIREWALL" == "yes" ]]; then
    firewall_load "$TARGET_PORT" ||
        die "cannot install target port firewall rules"

    FW_NEW=yes

    mkdir -p "$FW"

    cp "$JOB_DIR/cidrs" "$FW/$TARGET_PORT"
    chmod 0600 "$FW/$TARGET_PORT"

    cat > "$UNIT" <<'EOF'
[Unit]
Description=Xiagaoxiagmu SSH hardening firewall for port %i
After=network-pre.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/bash /usr/local/sbin/xiagaoxiagmu-hardening --firewall-start %i
ExecStop=/bin/bash /usr/local/sbin/xiagaoxiagmu-hardening --firewall-stop %i

[Install]
WantedBy=multi-user.target
EOF
fi

cat > "$JOB_DIR/state" <<EOF
JOB_ID=$JOB_ID
TARGET_PORT=$TARGET_PORT
ORIGINAL_PORT=$ORIGINAL_PORT
WATCHDOG_SECONDS=$WATCHDOG_SECONDS
SSH_SERVICE=$SSH_SERVICE
FW_NEW=$FW_NEW
SEL_NEW=$SEL_NEW
EOF

chmod 0600 "$JOB_DIR/state"

printf '%s' 'MANAGER_SCRIPT_BASE64' |
    base64 -d > "$JOB_DIR/manager.sh"

chmod 0700 "$JOB_DIR/manager.sh"

install -o root -g root -m 0700 \
    "$JOB_DIR/manager.sh" \
    /usr/local/sbin/xiagaoxiagmu-hardening

nohup setsid bash -c '
    exec "$1" --watchdog "$2"
' _ "$JOB_DIR/manager.sh" "$JOB_ID" \
    >/dev/null 2>&1 </dev/null &

cat "$JOB_DIR/stage" > "$SSHD_CONFIG"

"$SSHD" -t -f "$SSHD_CONFIG" ||
    die "stage sshd validation failed"

systemctl reload "$SSH_SERVICE" ||
    systemctl restart "$SSH_SERVICE" ||
    die "SSH reload failed"

LISTENING=no

for attempt in $(seq 1 40); do
    if ss -H -ltn | awk -v p="$TARGET_PORT" '
    {
        endpoint=$4
        sub(/^.*:/,"",endpoint)
        if (endpoint==p) found=1
    }
    END { exit !found }
    '; then
        LISTENING=yes
        break
    fi

    sleep 0.5
done

[[ "$LISTENING" == "yes" ]] ||
    die "target port did not start listening"

if [[ "$CHANGE_PASSWORD" == "yes" ]]; then
    printf 'root:%s\n' "$NEW_PASSWORD" | chpasswd ||
        die "root password update failed"

    unset NEW_PASSWORD

    printf '%s\n' \
        "PASSWORD_CHANGED=YES" \
        > "$JOB_DIR/password-state"

    chmod 0600 "$JOB_DIR/password-state"
fi

trap - EXIT

printf '%s\n' "STAGING_READY"
printf '%s\n' "JOB_ID=$JOB_ID"
printf '%s\n' "ORIGINAL_PORT=$ORIGINAL_PORT"
printf '%s\n' "TARGET_PORT=$TARGET_PORT"
printf '%s\n' "WATCHDOG_SECONDS=$WATCHDOG_SECONDS"
printf '%s\n' "PASSWORD_CHANGED=$CHANGE_PASSWORD"
`

const linuxSSHManagerScript = `#!/usr/bin/env bash
set -Eeuo pipefail
set +x
umask 077

BASE="/var/lib/xiagaoxiagmu-hardening"
FW="/etc/xiagaoxiagmu-hardening"
UNIT="/etc/systemd/system/xiagaoxiagmu-ssh-firewall@.service"
SSHD_CONFIG="/etc/ssh/sshd_config"

die() {
    printf '%s\n' "$1" >&2
    exit 1
}

firewall_remove() {
    local port="$1"
    local binary
    local chain="SKYSSH31_${port}"

    for binary in iptables ip6tables; do
        command -v "$binary" >/dev/null 2>&1 || continue

        while "$binary" -w -C INPUT \
            -p tcp --dport "$port" -j "$chain" \
            2>/dev/null; do
            "$binary" -w -D INPUT \
                -p tcp --dport "$port" -j "$chain" || return 1
        done

        if "$binary" -w -S "$chain" >/dev/null 2>&1; then
            "$binary" -w -F "$chain"
            "$binary" -w -X "$chain"
        fi
    done
}

firewall_load() {
    local port="$1"
    local binary
    local cidr
    local chain="SKYSSH31_${port}"

    [[ -f "$FW/$port" ]] || return 1

    firewall_remove "$port" || return 1

    for binary in iptables ip6tables; do
        if ! command -v "$binary" >/dev/null 2>&1; then
            if [[ "$binary" == "ip6tables" ]] &&
               [[ ! -e /proc/net/if_inet6 ]]; then
                continue
            fi
            return 1
        fi

        "$binary" -w -N "$chain" || return 1

        while IFS= read -r cidr; do
            [[ -n "$cidr" ]] || continue

            if [[ "$binary" == "iptables" && "$cidr" == *:* ]]; then
                continue
            fi

            if [[ "$binary" == "ip6tables" && "$cidr" != *:* ]]; then
                continue
            fi

            "$binary" -w -A "$chain" \
                -s "$cidr" -j ACCEPT || return 1
        done < "$FW/$port"

        "$binary" -w -A "$chain" -j DROP || return 1

        "$binary" -w -I INPUT 1 \
            -p tcp --dport "$port" -j "$chain" || return 1
    done
}

load_state() {
    local job_id="$1"

    [[ "$job_id" =~ ^[0-9]+$ ]] || die "invalid job ID"

    JOB_DIR="$BASE/$job_id"

    [[ -f "$JOB_DIR/state" ]] || die "hardening transaction not found"

    source "$JOB_DIR/state"

    [[ "$JOB_ID" == "$job_id" ]] || die "transaction ID mismatch"

    [[ "$TARGET_PORT" =~ ^[0-9]+$ ]] || die "invalid target port"
    [[ "$ORIGINAL_PORT" =~ ^[0-9]+$ ]] || die "invalid original port"
}

rollback() {
    local job_id="$1"

    load_state "$job_id"

    cp -p "$JOB_DIR/backup" "$SSHD_CONFIG" ||
        die "cannot restore original SSH configuration"

    if [[ "$FW_NEW" == "yes" ]]; then
        systemctl disable --now \
            "xiagaoxiagmu-ssh-firewall@${TARGET_PORT}.service" \
            2>/dev/null || true

        firewall_remove "$TARGET_PORT" || true

        rm -f "$FW/$TARGET_PORT"
    fi

    if [[ "$SEL_NEW" == "yes" ]]; then
        if command -v semanage >/dev/null 2>&1; then
            semanage port -d -p tcp "$TARGET_PORT" || true
        fi
    fi

    systemctl reload "$SSH_SERVICE" ||
        systemctl restart "$SSH_SERVICE" ||
        die "SSH rollback reload failed"

    rm -rf "$JOB_DIR"

    printf '%s\n' "ROLLED_BACK"
    printf '%s\n' "PASSWORD_ROLLBACK=NO"
}

confirm() {
    local job_id="$1"

    load_state "$job_id"

    local login_port="${SSH_CONNECTION##* }"

    [[ "$login_port" == "$TARGET_PORT" ]] ||
        die "confirmation must be executed through the new SSH port"

    local sshd
    sshd="$(command -v sshd || true)"

    [[ -n "$sshd" ]] || sshd="/usr/sbin/sshd"

    "$sshd" -t -f "$JOB_DIR/final" ||
        die "final SSH configuration validation failed"

    cp "$JOB_DIR/final" "$SSHD_CONFIG" ||
        die "cannot install final SSH configuration"

    "$sshd" -t -f "$SSHD_CONFIG" ||
        die "final SSH configuration is invalid"

    systemctl reload "$SSH_SERVICE" ||
        systemctl restart "$SSH_SERVICE" ||
        die "final SSH reload failed"

    if [[ "$FW_NEW" == "yes" ]]; then
        systemctl daemon-reload

        systemctl enable --now \
            "xiagaoxiagmu-ssh-firewall@${TARGET_PORT}.service" ||
            die "cannot persist SSH firewall service"
    fi

    rm -rf "$JOB_DIR"

    printf '%s\n' "CONFIRMED"
}

case "${1:-}" in
    --firewall-start)
        [[ "${2:-}" =~ ^[0-9]+$ ]] || exit 2
        firewall_load "$2"
        exit $?
        ;;

    --firewall-stop)
        [[ "${2:-}" =~ ^[0-9]+$ ]] || exit 2
        firewall_remove "$2"
        exit $?
        ;;

    --confirm)
        [[ -n "${2:-}" ]] || exit 2
        mkdir -p "$BASE"
        exec 9>"$BASE/lock"
        flock -x 9
        confirm "$2"
        ;;

    --rollback)
        [[ -n "${2:-}" ]] || exit 2
        mkdir -p "$BASE"
        exec 9>"$BASE/lock"
        flock -x 9
        rollback "$2"
        ;;

    --watchdog)
        [[ -n "${2:-}" ]] || exit 2
        job_id="$2"

        load_state "$job_id"

        sleep "$WATCHDOG_SECONDS"

        exec 9>"$BASE/lock"
        flock -x 9

        if [[ -f "$BASE/$job_id/state" ]]; then
            rollback "$job_id"
        fi
        ;;

    *)
        die "unsupported manager operation"
        ;;
esac
`
