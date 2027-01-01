#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
repo=$(cd "${1:?Usage: export-skyops.sh REPO OUTPUT_DIR}" && pwd -P)
mkdir -p "${2:?需要输出目录}"
out=$(cd "$2" && pwd -P)
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
[[ $out != "$repo" && $out != "$repo/"* ]] || { echo '输出须在源码目录外'; exit 1; }
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
git -C "$repo" archive HEAD | tar -x -C "$work"
cd "$work"
git init -q
git add -f .
git -c user.name=SkyOps -c user.email=build@localhost -c commit.gpgsign=false commit -qm baseline
python3 -B "$here/apply-skyops.py" "$work" --apply
python3 -B "$here/apply-skyops.py" "$work" --check
git add -f .
git diff --cached --binary >"$out/skyops-main.patch"
git diff --cached --name-status >"$out/skyops-files.txt"
python3 - "$out" <<'PY'
import subprocess,sys,zipfile
from pathlib import Path
files=subprocess.check_output(['git','diff','--cached','--name-only','--diff-filter=ACMR','-z']).decode().split('\0')
with zipfile.ZipFile(Path(sys.argv[1])/'skyops-main-files.zip','w',zipfile.ZIP_DEFLATED) as z:
    for name in files:
        if name:z.write(name)
PY
git reset --hard -q HEAD
if [[ -s $out/skyops-main.patch ]]; then git apply --check "$out/skyops-main.patch"; fi
echo "已按本地 HEAD 导出替换文件、精确清单和 Git 补丁到 $out"
