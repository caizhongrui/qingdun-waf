#!/usr/bin/env bash
# Only run on a fresh, disposable CI worker. This uses the real release archive.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} = github-hosted && ${RUNNER_OS:-} = Linux ]] || exit 2
bash tests/docker/launcher-download.sh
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
            curl -fsS --retry 4 --retry-connrefused http://127.0.0.1:9090/ > /dev/null
            return
        fi
        kill -0 "$pid" 2>/dev/null || break
        sleep 1
    done
    grep -v '登录码' "$log" | tail -15
    return 1
}

launch initial
first=$(compose ps -q waf)
test -n "$first"
docker exec "$first" waf status
test "$(docker inspect -f '{{(index (index .NetworkSettings.Ports "9080/tcp") 0).HostIp}}' "$first")" = '127.0.0.1'
test "$(docker inspect -f '{{len .HostConfig.PortBindings}}' "$first")" = 2
test "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}}{{end}}{{end}}' "$first")" = volume
echo '# preserve' >> "$root/.env"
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
