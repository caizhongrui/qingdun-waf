#!/bin/sh
# Qingdun Docker launcher. Run as the account that manages the local Docker engine.
set -eu

fail() {
    printf '轻盾 · %s\n' "$*" >&2
    exit 1
}

# Probe once, before downloading. Do not retry a failed up with another CLI.
compose_supported() {
    version=$("$@" version --short 2>/dev/null) || return 1
    printf '%s\n' "$version" | grep -Eq '^(Docker Compose version )?v?([2-9]|[1-9][0-9]+)\.[0-9]+\.[0-9]+([-+][a-zA-Z0-9.+_-]+)?$'
}

compose() {
    if [ "$compose_mode" = plugin ]; then
        docker compose "$@"
    else
        docker-compose "$@"
    fi
}

verify() {
    if command -v sha256sum >/dev/null 2>&1; then
        result=$(sha256sum "$1")
    elif command -v shasum >/dev/null 2>&1; then
        result=$(shasum -a 256 "$1")
    else
        fail '需要 sha256sum 或 shasum 来校验安装包。'
    fi
    [ "${result%% *}" = "$digest" ] || fail '安装包 SHA-256 校验失败，已停止，未执行下载的程序。'
}

# Keep an interrupted transfer across invocations, but never reuse an unverified
# archive as an installation. Each run works in its own private staging directory.
cleanup() {
    if [ "$downloading" = yes ] && [ -s "$tmp/bundle.zip" ] && [ ! -e "$partial" ] && [ ! -L "$partial" ]; then
        mv "$tmp/bundle.zip" "$partial" && printf '%s\n' '已保留下载进度。用同一账号重新运行命令即可续传。' >&2
    fi
    rm -rf "$tmp"
}

download_bundle() (
    mode=${QD_GITHUB_PROXY:-}
    if [ -z "$mode" ] && [ -t 2 ] && ( : </dev/tty ) 2>/dev/null; then
        # stdin can be the installer itself (curl ... | sh).
        printf '%s\n' '加速仅用于下载公开安装包，先试 gh-proxy.com，再试 ghproxy.net，连接失败后回到 GitHub。' >&2
        printf '是否使用第三方 GitHub 代理加速下载？[y/N] ' >&2
        IFS= read -r mode </dev/tty || mode=n
    fi
    case "$mode" in
        1|[Yy]|[Yy][Ee][Ss]|是) accelerated=yes ;;
        *) accelerated=no ;;
    esac
    set -- -q --globoff --proto '=https' --proto-redir '=https' -fL --progress-bar \
        --connect-timeout 15 --speed-limit 1024 --speed-time 90 --max-time 3600 \
        --max-filesize "$bytes" --write-out '%{http_code}' -o bundle.zip
    attempt=1
    while :; do
        case "$accelerated:$attempt" in
            yes:1) host=gh-proxy.com ;;
            yes:2) host=ghproxy.net ;;
            *) host=github.com ;;
        esac
        source_url=$url
        if [ "$host" != github.com ]; then source_url="https://$host/$url"; fi
        printf '下载来源 · %s\n' "$host"
        if [ -s bundle.zip ]; then
            size=$(wc -c <bundle.zip)
            # The last byte may have arrived before the connection closed.
            [ "$size" -lt "$bytes" ] || break
            printf '从 %s%% 继续下载…\n' "$((size * 100 / bytes))"
        fi
        if status=$(curl "$@" -C - "$source_url"); then
            break
        else
            rc=$?
        fi
        case "$rc:$status" in
            33:*|22:416)
                [ -s bundle.zip ] || fail '下载源拒绝了请求，请重试或使用离线包。'
                if [ "$host" = github.com ]; then
                    printf '%s\n' '下载源不支持续传，将重新下载。' >&2
                    rm -f bundle.zip
                fi ;;
            16:*|92:*) set -- "$@" --http1.1 ;;
            5:*|6:*|7:*|18:*|28:*|35:*|52:*|55:*|56:*|22:408|22:429|22:5??) ;;
            *) [ "$host" != github.com ] || fail '下载失败，请检查网络，或使用离线包。' ;;
        esac
        [ "$attempt" -lt 4 ] || fail '下载多次中断，请重试或使用离线包。'
        printf '下载中断，%s 秒后重试…\n' "$attempt" >&2
        sleep "$attempt"
        attempt=$((attempt + 1))
    done
)

install_bundle() (
    umask 077
    tmp=$(mktemp -d "$HOME/.qingdun-install.XXXXXXXX") || fail '无法在用户目录创建临时文件。'
    partial="$HOME/.qingdun-$digest.zip.part"
    downloading=no
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    cd "$tmp"
    if [ -n "${QD_BUNDLE:-}" ]; then
        case "$QD_BUNDLE" in /*) ;; *) fail '离线包请指定完整路径。' ;; esac
        [ -f "$QD_BUNDLE" ] && [ ! -L "$QD_BUNDLE" ] || fail '请检查离线安装包。'
        printf '%s\n' '正在校验本地离线包…'
        cp "$QD_BUNDLE" bundle.zip
    else
        downloading=yes
        printf '%s\n' '准备下载轻盾 v0.2-dev.5 免安装包（59.5 MiB）…'
        [ ! -L "$partial" ] || fail '下载缓存不能是符号链接。'
        if [ -f "$partial" ]; then mv "$partial" bundle.zip; fi
        download_bundle
        downloading=no
    fi
    verify bundle.zip
    printf '%s\n' '校验通过，正在准备 Docker 文件…'
    if command -v unzip >/dev/null 2>&1; then
        unzip -qo bundle.zip || fail '解压失败，请检查可用空间。'
    elif command -v bsdtar >/dev/null 2>&1; then
        bsdtar -xf bundle.zip
    elif command -v python3 >/dev/null 2>&1; then
        python3 -m zipfile -e bundle.zip .
    else
        fail '请先安装 unzip，或使用离线包。'
    fi
    chmod 700 qingdun
    chmod 755 qingdun/waf qingdun/artifacts/*/waf
    if [ -f qingdun/artifacts/ca-certificates.crt ]; then chmod 644 qingdun/artifacts/ca-certificates.crt; fi
    if [ "${1:-}" = upgrade ]; then
        DOCKER_BUILDKIT=1 qingdun/waf upgrade --docker --bundle "$tmp/bundle.zip" --sha256 "$digest"
        exit 0
    fi
    printf '%s\n' 'COMPOSE_PROJECT_NAME=qingdun-docker' 'QD_NETWORK=qingdun-docker-apps' \
        'QD_IMAGE=qingdun-docker:0.2-dev.5' >qingdun/.env
    printf '%s\n' "$digest" >qingdun/.bundle-sha256
    [ ! -e "$root" ] && [ ! -L "$root" ] || fail '安装目录已存在，请勿同时运行多个启动器。'
    mv qingdun "$root"
)

# Read only the two numeric settings. Never execute a Compose .env as shell code.
saved_port() {
    awk -v key="$1" -v default_port="$2" '
        $0 ~ "^[ \t]*(export[ \t]+)?" key "[ \t]*=" {
            sub(/^[^=]*=[ \t]*/, ""); sub(/[ \t]+#.*/, ""); sub(/[ \t\r]+$/, "")
            gsub(/^["\047]|["\047]$/, "")
            port = $0
        }
        END { print length(port) ? port : default_port }
    ' .env
}

valid_port() {
    case "$1" in ''|0*|*[!0-9]*|??????*) return 1 ;; esac
    [ "$1" -le 65535 ]
}

choose_port() {
    label=$1 current=$2 other=$3 suggestion=$4 key=$5
    if [ "$current" -ge "$suggestion" ] && [ "$current" -lt 65535 ]; then suggestion=$((current + 1)); fi
    while [ "$suggestion" = "$current" ] || [ "$suggestion" = "$other" ]; do
        suggestion=$((suggestion + 1))
        if [ "$suggestion" -gt 65535 ]; then suggestion=$4; fi
    done
    printf '轻盾 · %s %s 已被占用。\n' "$label" "$current" >&2
    if ! { [ -t 2 ] && ( : </dev/tty ) 2>/dev/null; }; then
        if [ "$key" = QD_ADMIN_PORT ]; then admin=$suggestion; else check=$suggestion; fi
        fail "请指定新的${label}后重试，例如 curl -fsSL https://caizhongrui.github.io/qingdun-waf/docker.sh | QD_ADMIN_PORT=$admin QD_CHECK_PORT=$check sh"
    fi
    while :; do
        printf '输入新的%s，回车使用 %s，输入 q 退出：' "$label" "$suggestion" >&2
        IFS= read -r reply </dev/tty || exit 1
        case "$reply" in q|Q) exit 1 ;; '') reply=$suggestion ;; esac
        valid_port "$reply" || { printf '%s\n' '请输入 1 到 65535 之间的整数。' >&2; continue; }
        if [ "$reply" = "$current" ] || [ "$reply" = "$other" ]; then
            printf '%s\n' '该端口已占用或与另一端口重复，请换一个。' >&2
        elif [ "$key" = QD_ADMIN_PORT ] && { [ "$reply" = 9080 ] || [ "$reply" = 8443 ]; }; then
            printf '%s\n' '容器内已使用 9080 和 8443，请换一个管理端口。' >&2
        else
            return 0
        fi
    done
}

start_service() (
    # Match the local-only Docker check in waf docker-console before starting anything.
    endpoint=${DOCKER_HOST:-}
    if [ -z "$endpoint" ] || [ -n "${DOCKER_CONTEXT:-}" ]; then
        endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}') || fail '无法查询本机 Docker。'
    fi
    case "$endpoint" in unix:///*|npipe:////./pipe/*) ;; *) fail '请使用本机 Docker。' ;; esac
    [ ! -L .env ] || fail '配置文件 .env 不能是符号链接。'
    old_admin=$(saved_port QD_ADMIN_PORT 9090)
    old_check=$(saved_port QD_CHECK_PORT 9080)
    admin=${QD_ADMIN_PORT:-$old_admin}
    check=${QD_CHECK_PORT:-$old_check}
    valid_port "$admin" || fail '管理端口 QD_ADMIN_PORT 需为 1 到 65535 之间的整数。'
    valid_port "$check" || fail '检测端口 QD_CHECK_PORT 需为 1 到 65535 之间的整数。'
    [ "$admin" != 9080 ] && [ "$admin" != 8443 ] || fail '管理端口不能使用容器内的 9080 或 8443。'
    [ "$admin" != "$check" ] || fail '管理端口和检测端口不能相同。'
    running=$(compose ps --status running -q waf) || fail '无法查询轻盾容器，请检查 Docker 和 .env。'
    if [ -n "$running" ]; then
        printf '%s\n' '轻盾已在运行，沿用现有端口。'
        exit 0
    fi

    # Compose must be able to replace a failed container with stale bindings.
    build=--build
    while :; do
        printf '正在启动轻盾，管理端口 %s，本机检测端口 %s…\n' "$admin" "$check"
        if report=$(QD_ADMIN_PORT="$admin" QD_CHECK_PORT="$check" compose up -d "$build" waf 2>&1); then break; fi
        conflict=$(printf '%s\n' "$report" | grep -Ei 'port is already allocated|address already in use|ports are not available|forbidden by its access permissions' || :)
        if printf '%s\n' "$conflict" | grep -Eq "[: ]$admin([^0-9]|$)"; then
            choose_port 管理端口 "$admin" "$check" 19090 QD_ADMIN_PORT
            admin=$reply
        elif printf '%s\n' "$conflict" | grep -Eq "[: ]$check([^0-9]|$)"; then
            choose_port 检测端口 "$check" "$admin" 19080 QD_CHECK_PORT
            check=$reply
        else
            printf '%s\n' "$report" >&2
            fail '启动失败，请检查上方 Docker 错误。'
        fi
        build=--no-build
    done

    if [ "$admin" != "$old_admin" ] || [ "$check" != "$old_check" ]; then
        umask 077
        tmp=$(mktemp .env.XXXXXXXX) || fail '已启动，但无法保存端口。'
        trap 'rm -f "$tmp"' EXIT
        awk -v a="$admin" -v c="$check" -v oa="$old_admin" -v oc="$old_check" '
            a != oa && /^[ \t]*(export[ \t]+)?QD_ADMIN_PORT[ \t]*=/ {next}
            c != oc && /^[ \t]*(export[ \t]+)?QD_CHECK_PORT[ \t]*=/ {next}
            {print}
            END {
                if (a != oa) print "QD_ADMIN_PORT=" a
                if (c != oc) print "QD_CHECK_PORT=" c
            }
        ' .env >"$tmp" && mv -f "$tmp" .env || fail '已启动，但无法保存端口，请检查 .env 权限。'
        printf '%s\n' '新端口已保存，下次启动将自动沿用。'
    fi
)

main() {
    release='v0.2-dev.5'
    url='https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev.5/qingdun-waf.zip'
    digest='e8367c87862eef3ddc038fb5ed80635ae2ad53394ea67da4fc7f688b00e86210'
    bytes=62432809
    case "$(uname -s)-$(uname -m)" in
        Linux-x86_64|Linux-aarch64|Linux-arm64|Darwin-arm64) ;;
        *) fail '支持 Linux x86-64、Linux ARM64 和 Apple 芯片 Mac。Windows 请使用 qingdun-docker.cmd。' ;;
    esac
    case "${HOME:-}" in /*) ;; *) fail '未找到当前用户的主目录。' ;; esac
    root="$HOME/.qingdun-docker"
    # Never inherit a Compose project from the caller's working directory.
    unset COMPOSE_FILE COMPOSE_PROJECT_NAME COMPOSE_ENV_FILES COMPOSE_DISABLE_ENV_FILE
    unset QD_IMAGE QD_NETWORK QD_EXTERNAL_NETWORK
    cd "$HOME"
    command -v docker >/dev/null 2>&1 || fail '请先安装并启动 Docker。'
    if compose_supported docker compose; then
        compose_mode=plugin
    elif command -v docker-compose >/dev/null 2>&1 && compose_supported docker-compose; then
        compose_mode=standalone
        printf '%s\n' '已识别独立版 Docker Compose，将使用 docker-compose。'
    else
        fail '未检测到可用的 Docker Compose v2 或更高版本。请检查 docker compose version 或 docker-compose version。'
    fi
    os=$(docker info --format '{{.OSType}}') || fail '无法连接 Docker，请启动服务并检查当前用户的权限。'
    [ "$os" = linux ] || fail '请将 Docker 切换到 Linux 容器模式。'
    if [ ! -e "$root" ] && [ ! -L "$root" ]; then
        install_bundle
    fi
    [ ! -L "$root" ] && [ -f "$root/.bundle-sha256" ] &&
        [ -f "$root/compose.yaml" ] && [ -f "$root/.env" ] && [ -x "$root/waf" ] ||
        fail "目录 $root 不属于当前版本或文件不完整，未覆盖已有文件。"
    # A new release's verified executable can upgrade older launchers that
    # predate the upgrade command. Never replace files just to reopen the UI.
    installed=$(cat "$root/.bundle-sha256")
    case "$installed" in ''|*[!0-9a-f]*) fail '无法识别安装记录，未覆盖已有文件。' ;; esac
    [ "${#installed}" = 64 ] || fail '无法识别安装记录，未覆盖已有文件。'
    if [ "$installed" != "$digest" ]; then
        current=$("$root/waf" version) || fail '无法读取原程序版本。'
        case "$current" in
            "轻盾 WAF $release "*) ;;
            *)
                reply=${QD_UPGRADE:-}
                if [ -z "$reply" ] && [ -t 2 ] && ( : </dev/tty ) 2>/dev/null; then
                    printf '%s\n' "$current" >&2
                    printf '官网版本 %s。是否原地升级？将短暂重启轻盾，保留端口和数据。[y/N] ' "$release" >&2
                    IFS= read -r reply </dev/tty || reply=n
                fi
                case "$reply" in
                    1|[Yy]|[Yy][Ee][Ss]|是) install_bundle upgrade ;;
                    *) printf '%s\n' '沿用原安装，未升级。' ;;
                esac ;;
        esac
    fi
    cd "$root"
    export COMPOSE_FILE="$root/compose.yaml" COMPOSE_PROJECT_NAME=qingdun-docker
    printf '%s\n' "部署目录 $root" '管理端口请仅允许可信设备访问。原有 80 和 443 保持不变。'
    unset QD_GITHUB_PROXY
    start_service
    unset QD_ADMIN_PORT QD_CHECK_PORT
    if [ "$(uname -s)" = Linux ] && [ -x /www/server/nginx/sbin/nginx ] && [ -d /www/server/panel/vhost/nginx ]; then
        if [ "$(cat "$root/.bundle-sha256")" = "$digest" ]; then
            ./waf panel-helper --setup --docker || printf '%s\n' '宝塔助手未启用，轻盾仍在运行。请检查权限和 systemd。' >&2
        else
            printf '%s\n' '检测到宝塔。请更新到本次发行版后再启用自动检测。' >&2
        fi
    fi
    printf '%s\n' '以后获取新登录码，在这台服务器的任意目录执行以下命令即可。' 'docker exec -it qingdun-docker-waf-1 waf console'
    if [ "${QD_SETUP_ONLY:-}" = 1 ]; then return 0; fi
    exec ./waf docker-console
}

# Only run once the complete script above has been received.
main
