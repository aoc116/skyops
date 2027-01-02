package hardening

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// All administrative commands resolve only to fakes under TempDir.
func TestLinuxFirewallLifecycle(t *testing.T) {
	for _, mode := range []string{"confirm", "rollback", "partial", "inactive", "persist-failure"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			read := func(name string) string {
				t.Helper()
				b, e := os.ReadFile(filepath.Join(dir, name))
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			for _, name := range strings.Fields("bash python3 cp chmod rm mkdir base64 flock awk sed sort cat grep seq") {
				p, err := exec.LookPath(name)
				if err != nil {
					t.Skipf("missing %s", name)
				}
				if err = os.Symlink(p, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			mock := func(name, body string) { write(name, "#!/bin/bash\nset -eu\n"+body+"\n") }
			mock("id", "echo 0")
			mock("nohup", "exit 0")
			mock("install", "exit 0")
			mock("sshd", `if [[ $1 == -T ]]; then awk '$1=="Port"{print "port",$2}' "$3"; fi`)
			mock("ss", `if grep -q 'Port 8448' config; then echo "LISTEN 0 10 *:8448"; fi`)
			mock("systemctl", `echo "$*" >> calls
[[ "$*" != *socket ]]`)
			mock("chpasswd", `[[ $# == 0 ]]
IFS= read -r line
[[ "$line" == 'root:Change!23-Sample-Key' ]]
echo password >> calls`)
			for _, cmd := range []string{"iptables", "ip6tables"} {
				mock(cmd, `echo "$*" >> calls
case "$2" in -C|-S) exit 1;; esac`)
			}
			mock("firewall-cmd", `echo "$*" >> calls
[[ "$1" != --reload ]] || exit 7
if [[ "$1" == --state ]];then [[ "$MODE" != inactive ]];exit;fi
file=runtime
if [[ "$1" == --permanent ]];then file=permanent;shift;fi
rule="${1#*=}"
case "$1" in
 --query-*) grep -Fqx -- "$rule" "$file";;
 --add-*) echo "$rule" >> "$file";;
 --remove-*) grep -Fvx -- "$rule" "$file" > next || :; cat next > "$file";;
 *) exit 3;;
esac`)
			mock("ufw", `echo "ufw $*" >> calls
case "$1" in
 status) if [[ "$MODE" == inactive ]]; then echo 'Status: inactive';else echo 'Status: active';fi;;
 show) cat ufwrules;;
 allow) [[ "$MODE" != partial ]] || exit 8
 echo "ufw $*" >> ufwrules;;
 --force) [[ "$2" == delete ]]
 grep -Fv -- "from $7 " ufwrules > next || :
 cat next > ufwrules;;
 *) exit 2;;
esac`)
			write("config", "Port 22\n")
			v4 := `rule family="ipv4" source address="192.0.2.0/24" port port="8448" protocol="tcp" accept` + "\n"
			v6 := `rule family="ipv6" source address="2001:db8::/64" port port="8448" protocol="tcp" accept` + "\n"
			prior := "ufw allow from 192.0.2.0/24 to any port 8448 proto tcp comment 'keep me'\n"
			write("runtime", v4)
			write("permanent", v6)
			write("ufwrules", prior)
			write("calls", "")
			replace := strings.NewReplacer("/etc/ssh/sshd_config", "$PWD/config", "/etc/xiagaoxiagmu-hardening", "$PWD/fw", "/var/lib/xiagaoxiagmu-hardening", "$PWD/jobs", "/etc/systemd/system/xiagaoxiagmu-ssh-firewall@.service", "$PWD/unit", "/run/systemd/system", ".", "/usr/sbin/sshd", "$PWD/sshd")
			mgr := replace.Replace(linuxSSHManagerScript)
			stage := strings.ReplaceAll(replace.Replace(linuxSSHScript), "MANAGER_SCRIPT_BASE64", base64.StdEncoding.EncodeToString([]byte(mgr)))
			if strings.Contains(stage, "chpasswd") || !strings.Contains(stage, "9>&- &") {
				t.Fatal("unsafe staging")
			}
			plan, err := BuildLinuxSSHPlan(LinuxSSHOptions{JobID: 7, OriginalPort: 22, TargetPort: 8448, AllowedCIDRs: []string{"192.0.2.0/24", "2001:db8::/64", "198.51.100.3/32"}, PlatformSourceIP: "192.0.2.8", WatchdogSeconds: 240, RunFirewall: true, ChangePassword: true, Password: testLinuxSecret, PasswordLength: 16})
			if err != nil {
				t.Fatal(err)
			}
			run := func(script, action string, in []byte, fail bool) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				port := "8448"
				if action == "" {
					port = "22"
				}
				cmd := exec.CommandContext(ctx, dir+"/bash", "-c", script, "mock", action, "7")
				cmd.Dir = dir
				cmd.Env = []string{"PATH=" + dir, "MODE=" + mode, "SSH_CONNECTION=192.0.2.8 1234 192.0.2.9 " + port}
				cmd.Stdin = strings.NewReader(string(in))
				b, err := cmd.CombinedOutput()
				if ctx.Err() != nil || (err != nil) != fail || strings.Contains(string(b), testLinuxSecret) {
					t.Fatalf("action %s: %v %s", action, err, b)
				}
				return string(b)
			}
			out := run(stage, "", plan.Payload, mode == "partial")
			if mode != "partial" {
				if !hasLinuxMarker(out, "STAGING_READY") || read("permanent") != v6 || strings.Contains(read("calls"), "password") {
					t.Fatal("unsafe stage")
				}
				if mode != "inactive" {
					if !strings.Contains(read("runtime"), v6) || !strings.Contains(read("fw/firewalld-8448.rules"), "runtime\t"+v6) || !strings.Contains(read("fw/ufw-8448.rules"), "2001:db8::/64") {
						t.Fatal("missing staged rules")
					}
				}
				if mode == "confirm" || mode == "persist-failure" {
					input, e := linuxConfirmationInput(testLinuxSecret, false)
					if e != nil {
						t.Fatal(e)
					}
					run(mgr, "--confirm", []byte("bad\n"), true)
					if mode == "persist-failure" {
						mock("chpasswd", "exit 1")
					}
					out = run(mgr, "--confirm", input, mode == "persist-failure")
					if !strings.Contains(read("fw/firewalld-8448.rules"), "permanent\t") || !strings.Contains(read("permanent"), "198.51.100.3/32") {
						t.Fatal("permanent rule missing")
					}
					if mode == "confirm" {
						calls := read("calls")
						if !hasLinuxMarker(out, "CONFIRMED") || !hasLinuxMarker(out, "PASSWORD_CHANGED=YES") || read("config") != "Port 8448\n" || strings.Contains(calls, "--reload") || strings.Index(calls, "enable --now") < 0 || strings.Index(calls, "enable --now") > strings.Index(calls, "password") {
							t.Fatal("confirm order")
						}
						if _, err := os.Stat(dir + "/jobs/7"); !os.IsNotExist(err) {
							t.Fatal("watchdog still armed")
						}
						return
					}
				}
				run(mgr, "--rollback", nil, false)
			}
			if read("runtime") != v4 || read("permanent") != v6 || read("ufwrules") != prior || read("config") != "Port 22\n" {
				t.Fatalf("cleanup failed: %s", read("calls"))
			}
			for _, file := range []string{"fw/ufw-8448.rules", "fw/firewalld-8448.rules", "fw/8448", "jobs/7"} {
				if _, err := os.Stat(dir + "/" + file); !os.IsNotExist(err) {
					t.Fatalf("leftover %s", file)
				}
			}
			if mode == "inactive" && strings.Contains(read("calls"), "ufw allow") {
				t.Fatal("inactive UFW changed")
			}
		})
	}
}
