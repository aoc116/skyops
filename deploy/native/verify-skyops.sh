#!/usr/bin/env bash
set -Eeuo pipefail
app=/www/wwwroot/skyops
unit=skyops-backend.service
[[ $EUID == 0 ]]
[[ -L $app/current ]]
rel=$(readlink -f "$app/current")
[[ $(dirname "$rel") == "$app/releases" ]]
for item in server initadmin rewrap; do
    [[ -x $rel/$item && ! -L $rel/$item ]]
    [[ $(stat -c '%U:%G:%a' "$rel/$item") == root:skyops:750 ]]
done
[[ -d $rel/migrations && -s $rel/frontend/index.html ]]
[[ $(stat -c '%U:%G:%a' /etc/skyops/backend.env) == root:root:600 ]]
[[ $(stat -c '%U:%G:%a' "$app/data/known_hosts") == skyops:skyops:600 ]]
[[ -s $app/data/configs/config.yaml ]]
python3 -I "$app/src/deploy/native/runtime.py" check
systemd-analyze verify "/etc/systemd/system/$unit"
systemctl is-enabled --quiet "$unit"
systemctl is-active --quiet "$unit"
[[ $(systemctl show "$unit" -p User --value) == skyops ]]
pid=$(systemctl show "$unit" -p MainPID --value)
[[ $pid =~ ^[1-9][0-9]*$ && $(readlink -f "/proc/$pid/exe") == "$rel/server" ]]
ss -H -ltnp 'sport = :8080' | awk -v pid="$pid" 'NF && ($4!="127.0.0.1:8080" || !index($0,"pid=" pid ",")){exit 1} END{if(!NR)exit 1}'
curl --noproxy '*' -fsS --max-time 5 http://127.0.0.1:8080/api/v1/health |
  python3 -c 'import json,sys;d=json.load(sys.stdin);v=d.get("data") or {};sys.exit(0 if d.get("code")==0 and v.get("status")=="healthy" else 1)'
if (($#)); then
    host=$1
    [[ $host =~ ^[a-zA-Z0-9.-]+$ ]]
    req=(curl --noproxy '*' -sS --max-time 8 --resolve "$host:443:127.0.0.1")
    headers=$("${req[@]}" -fI "https://$host/")
    grep -qi '^strict-transport-security:' <<<"$headers"
    grep -qi '^content-security-policy:' <<<"$headers"
    "${req[@]}" -f "https://$host/healthz" >/dev/null
    for path in /data/configs/config.yaml /src/backend/go.mod /backups/ /current/server /backend.env /.git/config; do
        code=$("${req[@]}" -o /dev/null -w '%{http_code}' "https://$host$path")
        [[ $code == 403 || $code == 404 ]] || { echo "请复核 $path HTTP $code"; exit 1; }
    done
fi
echo "SkyOps 校验通过 $rel"
