#!/usr/bin/env bash
# Exercise the published shell entry point with a tiny archive, without Docker or network access.
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export HOME="$work/test user" PATH="$work/bin:$PATH"
mkdir -p "$HOME" "$work/bin"
unset QD_GITHUB_PROXY
expected_version=$(python3 -c 'import json; print(json.load(open("website/updates.json"))["version"])')
export expected_version
python3 - "$work" <<'PY'
import hashlib
import pathlib
import re
import sys
import zipfile
base = pathlib.Path(sys.argv[1])
with zipfile.ZipFile(base / "fixture.zip", "w") as f:
    f.writestr("qingdun/waf", '#!/bin/sh\ncase "$1" in version) echo "轻盾 WAF v0.2-dev · test" ;; upgrade) test "$2" = --docker && test -s "$4" && echo UPGRADE-OK ;; docker-console) echo TEST-OK ;; esac\n')
    f.writestr("qingdun/artifacts/linux/waf", "")
    f.writestr("qingdun/compose.yaml", "")
archive = (base / "fixture.zip").read_bytes()
script = pathlib.Path("website/docker.sh").read_text()
script = re.sub("digest='[a-f0-9]{64}'", f"digest='{hashlib.sha256(archive).hexdigest()}'", script)
(base / "docker.sh").write_text(re.sub("bytes=[0-9]+", f"bytes={len(archive)}", script))
PY
export fixture="$work/fixture.zip"
cat >"$work/bin/docker" <<'SH'
#!/bin/sh
case "$1 $2" in
    "info "*) echo linux ;;
    "context inspect") echo unix:///var/run/docker.sock ;;
    "compose version") echo '2.40.2-desktop.1' ;;
    "compose ps") echo running ;;
    *) exit 1 ;;
esac
SH
printf '%s\n' '#!/bin/sh' 'exit 0' >"$work/bin/sleep"
cat >"$work/bin/curl" <<'SH'
#!/bin/sh
set -eu
case " $* " in *" -C - "*) ;; *) exit 99;; esac
for url in "$@"; do :; done
release=https://github.com/caizhongrui/qingdun-waf/releases/download/$expected_version/qingdun-waf.zip
echo "$url" >>"$HOME/sources"
case "$scenario" in
    timeout) head -c 40 "$fixture" >bundle.zip; exit 28 ;;
    recover)
        test "$(wc -c <bundle.zip)" -eq 40
        case "$url" in
            https://gh-proxy.com/"$release") exit 16 ;;
            https://ghproxy.net/"$release") exit 28 ;;
            "$release") case " $* " in *" --http1.1 "*) ;; *) exit 99;; esac ;;
            *) exit 99 ;;
        esac
        tail -c +41 "$fixture" >>bundle.zip ;;
    range)
        test "$url" = "$release"
        if test -s bundle.zip; then printf 416; exit 22; fi
        cp "$fixture" bundle.zip ;;
    broken) echo damaged >bundle.zip ;;
    *) exit 99 ;;
esac
SH
chmod +x "$work/bin/"*
reject() {
    if sh "$work/docker.sh" >"$work/log" 2>&1; then exit 1; fi
    grep -qi "$1" "$work/log"
    test ! -e "$HOME/.qingdun-docker"
}
scenario=broken reject 'SHA-256'
scenario=timeout reject '已保留下载进度'
if grep -v '^https://github.com/' "$HOME/sources"; then exit 1; fi
: >"$HOME/sources"
scenario=recover QD_GITHUB_PROXY=1 sh "$work/docker.sh" >"$work/ok"
test "$(cut -d/ -f3 "$HOME/sources" | paste -sd, -)" = 'gh-proxy.com,ghproxy.net,github.com'
grep -q TEST-OK "$work/ok"
grep -Fq 'docker exec -it qingdun-docker-waf-1 waf console' "$work/ok"
root="$HOME/.qingdun-docker"
previous=b14d4cb9924104df47d9da71c0f39c6e85386f6f8f5e03a3bd636ad16fbb92b6
echo "$previous" >"$root/.bundle-sha256"
cp "$root/.env" "$work/settings"
sh "$work/docker.sh" >"$work/old"
grep -q TEST-OK "$work/old"
cmp "$root/.env" "$work/settings"
test "$(cat "$root/.bundle-sha256")" = "$previous"
scenario=range QD_UPGRADE=1 QD_GITHUB_PROXY=0 sh "$work/docker.sh" >"$work/update"
grep -q UPGRADE-OK "$work/update"
echo unknown >"$root/.bundle-sha256"
if sh "$work/docker.sh" >"$work/unknown" 2>&1; then exit 1; fi
grep -q '未覆盖' "$work/unknown"
export HOME="$work/other"
mkdir "$HOME"
scenario=timeout reject '已保留下载进度'
scenario=range QD_GITHUB_PROXY=0 sh "$work/docker.sh" >"$work/ok"
grep -q TEST-OK "$work/ok"
export HOME="$work/offline"
mkdir "$HOME"
QD_BUNDLE="$fixture" QD_SETUP_ONLY=1 sh "$work/docker.sh" >"$work/offline-run"
test -s "$HOME/.qingdun-docker/.bundle-sha256"
test ! -e "$HOME/sources"
if grep -q 'TEST-OK' "$work/offline-run"; then exit 1; fi
echo 'Launcher download checks passed.'
