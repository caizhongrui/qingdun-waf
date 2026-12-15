#!/usr/bin/env bash
# Only run on a fresh, disposable CI worker. This uses the real release archive.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} = github-hosted && ${RUNNER_OS:-} = Linux ]] || exit 2
bash tests/docker/launcher-download.sh
python3 tests/docker/launcher-ports.py
export DOCKER_CONFIG="${DOCKER_CONFIG:-$HOME/.docker}"
export HOME="$RUNNER_TEMP/test home" QD_ADMIN_IP=127.0.0.1
mkdir -p "$HOME"
root="$HOME/.qingdun-docker"
compose() { docker compose -p qingdun-docker -f "$root/compose.yaml" "$@"; }
cleanup() {
    if test -f "$root/compose.yaml"; then compose down --volumes; fi
}
trap cleanup EXIT

launch() {
    local log="$RUNNER_TEMP/$1.log"
    sh website/docker.sh >"$log" 2>&1 &
    local pid=$!
    for i in {1..160}; do
        if grep -q '一次性登录码' "$log"; then
            curl -fsS --retry 4 --retry-connrefused http://127.0.0.1:19090/ > /dev/null
            return
        fi
        kill -0 "$pid" 2>/dev/null || break
        sleep 1
    done
    grep -v '登录码' "$log" | tail -15
    return 1
}

# Leave the initial failed container in place. A retry must replace its old
# binding, reuse the volume and save new settings only after a successful up.
python3 - <<'PY'
import socket
import subprocess
with socket.socket() as busy:
    busy.bind(("127.0.0.1", 9090))
    busy.listen()
    attempt = subprocess.run(["sh", "website/docker.sh"], stdin=subprocess.DEVNULL,
                             stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=240)
    if not attempt.returncode or "QD_ADMIN_PORT=19090" not in attempt.stdout:
        raise SystemExit("\n".join(line for line in attempt.stdout.splitlines() if "登录码" not in line))
PY
failed=$(compose ps -a -q waf)
test -n "$failed"
volume=$(docker volume inspect -f '{{.CreatedAt}}' qingdun-docker_data)
if grep -q 'QD_ADMIN_PORT=' "$root/.env"; then exit 1; fi
echo '# preserve' >> "$root/.env"
QD_ADMIN_PORT=19090 QD_CHECK_PORT=19080 launch initial
first=$(compose ps -q waf)
test -n "$first"
test "$failed" != "$first"
test "$(docker volume inspect -f '{{.CreatedAt}}' qingdun-docker_data)" = "$volume"
grep -qx 'QD_ADMIN_PORT=19090' "$root/.env"
grep -qx 'QD_CHECK_PORT=19080' "$root/.env"
docker exec "$first" waf status
curl -fsS http://127.0.0.1:19090/ >"$RUNNER_TEMP/login.html"
sed 's/<[^>]*>//g' "$RUNNER_TEMP/login.html" | grep -F 'docker exec -it qingdun-docker-waf-1 waf console' >/dev/null
# A fresh login code must also work outside the install directory.
(cd "$RUNNER_TEMP" && docker exec qingdun-docker-waf-1 waf console) | grep '一次性登录码' >/dev/null
test "$(docker inspect -f '{{(index (index .NetworkSettings.Ports "9080/tcp") 0).HostIp}}' "$first")" = '127.0.0.1'
test "$(compose port waf 9080)" = '127.0.0.1:19080'
test "$(docker inspect -f '{{len .HostConfig.PortBindings}}' "$first")" = 2
test "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}}{{end}}{{end}}' "$first")" = volume
launch repeat
test "$first" = "$(compose ps -q waf)"
grep -q '# preserve' "$root/.env"

# A bad download must never create an installation or start Compose.
export HOME="$RUNNER_TEMP/bad-archive"
mkdir -p "$HOME/bin"
printf '%s\n' '#!/bin/sh' 'echo broken >bundle.zip' >"$HOME/bin/curl"
chmod +x "$HOME/bin/curl"
if PATH="$HOME/bin:$PATH" sh website/docker.sh >"$RUNNER_TEMP/bad.log" 2>&1; then exit 1; fi
grep -q 'SHA-256' "$RUNNER_TEMP/bad.log"
test ! -e "$HOME/.qingdun-docker"
