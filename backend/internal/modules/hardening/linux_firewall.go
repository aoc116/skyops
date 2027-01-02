package hardening

// Shared by staging, rollback, confirmation and the boot service.
const linuxFirewall = `remove_chains() {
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

load_chains() {
    local port="$1"
    local binary
    local cidr
    local family
    local chain="SKYSSH31_${port}"


    for binary in iptables ip6tables; do
        if ! command -v "$binary" >/dev/null 2>&1; then
            if [[ "$binary" == "ip6tables" ]] &&
               [[ ! -e /proc/net/if_inet6 ]]; then
                continue
            fi
            return 1
        fi

        if "$binary" -w -C INPUT -p tcp --dport "$port" -j "$chain" 2>/dev/null; then
            continue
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
        done < "$FW/$port"

        "$binary" -w -A "$chain" -j DROP || return 1

        "$binary" -w -I INPUT 1 \
            -p tcp --dport "$port" \
            -j "$chain" || return 1
    done
}

# Both stage and the installed manager use this implementation. Keep separate
# ownership records for runtime and permanent even when the rule text matches.
managed_rules() {
    local fire=no ubuntu=no
    if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
        fire=yes
    fi
    if command -v ufw >/dev/null 2>&1 &&
       LC_ALL=C ufw status 2>/dev/null | sed -n '1p' | grep -Eqi '^Status:[[:space:]]+active[[:space:]]*$'; then
        ubuntu=yes
    fi
    LC_ALL=C python3 - "$FW" "$1" "$2" "$fire" "$ubuntu" <<'PY'
import ipaddress, os, shlex, subprocess, sys

directory, action, port, fire, ubuntu = sys.argv[1:]
fw = os.path.join(directory, "firewalld-"+port+".rules")
uf = os.path.join(directory, "ufw-"+port+".rules")
tag = "skyops-ssh-"+port

def entries(path):
    if not os.path.exists(path):
        return []
    with open(path) as f:
        return f.read().splitlines()

def remember(path, line):
    with open(path, "a") as f:
        f.write(line+"\n")
        f.flush()
        os.fsync(f.fileno())

def rich(scope, rule, adding):
    cmd = ["firewall-cmd"] + (["--permanent"] if scope == "permanent" else [])
    status = subprocess.call(cmd+["--query-rich-rule="+rule], stdout=subprocess.DEVNULL)
    if status not in (0, 1):
        raise RuntimeError("firewalld query failed")
    if (status == 0) == adding:
        return
    op = "--add-rich-rule=" if adding else "--remove-rich-rule="
    subprocess.check_call(cmd+[op+rule], stdout=subprocess.DEVNULL)
    if adding:
        remember(fw, scope+"\t"+rule)

def ufw_rules():
    # UFW rewrites comments on a duplicate allow. Compare parsed rules first.
    rules = {}
    text = subprocess.check_output(["ufw","show","added"]).decode("utf-8","replace")
    for line in text.splitlines():
        if not line.startswith("ufw "):
            continue
        args = shlex.split(line)[1:]
        comment = None
        if "comment" in args:
            i = args.index("comment")
            comment, args = args[i+1], args[:i]
        if not args or args[0] not in ("allow","deny","reject","limit") or "out" in args or "on" in args:
            continue
        if "from" not in args or "port" not in args:
            continue
        dest = args[args.index("port")+1]
        if dest != port+"/tcp" and not (dest == port and "tcp" in args):
            continue
        src = args[args.index("from")+1]
        if src == "any":
            continue
        key = str(ipaddress.ip_network(src, strict=False))
        rules[key] = (args[0],comment)
    return rules

def ufw_args(src):
    return ["allow","proto","tcp","from",src,"to","any","port",port]

def remove(path, active, fn):
    if not os.path.exists(path):
        return True
    if active != "yes":
        return False
    ok = True
    for line in reversed(entries(path)):
        try:
            fn(line)
        except Exception:
            ok = False
    if ok:
        os.unlink(path)
    return ok

def delete_ufw(src):
    if ufw_rules().get(src) == ("allow",tag):
        subprocess.check_call(["ufw","--force","delete"]+ufw_args(src), stdout=subprocess.DEVNULL)

if action == "remove":
    a = remove(fw, fire, lambda line: rich(*line.split("\t",1), adding=False))
    b = remove(uf, ubuntu, delete_ufw)
    if not (a and b):
        sys.exit("incomplete firewall cleanup; retained ownership records")
elif action == "persist":
    if os.path.exists(fw) and fire != "yes":
        sys.exit("firewalld unavailable")
    for line in entries(fw):
        scope, rule = line.split("\t",1)
        if scope == "runtime":
            rich("permanent", rule, True)
else:
    known = ufw_rules() if ubuntu == "yes" else {}
    for item in entries(os.path.join(directory,port)):
        network = ipaddress.ip_network(item, strict=False)
        src = str(network)
        if fire == "yes":
            rule = 'rule family="ipv%d" source address="%s" port port="%s" protocol="tcp" accept' % (network.version,src,port)
            rich("runtime",rule,True)
        if ubuntu == "yes" and src not in known:
            subprocess.check_call(["ufw"]+ufw_args(src)+["comment",tag], stdout=subprocess.DEVNULL)
            remember(uf,src)
            known[src] = ("allow",tag)
PY
}

firewall_remove() {
    local failed=0
    managed_rules remove "$1" || failed=1
    remove_chains "$1" || failed=1
    return "$failed"
}

firewall_load() {
    [[ -s "$FW/$1" ]] || return 1
    load_chains "$1" || return 1
    managed_rules load "$1"
}
`
