#!/bin/sh
# Qingdun Docker launcher. Run as the account that manages the local Docker engine.
set -eu

fail() {
    printf '轻盾 · %s\n' "$*" >&2
    exit 1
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
    downloading=yes
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    cd "$tmp"
    printf '%s\n' '准备下载轻盾 v0.2-dev 免安装包（58.9 MiB）…'
    [ ! -L "$partial" ] || fail '下载缓存不能是符号链接。'
    if [ -f "$partial" ]; then mv "$partial" bundle.zip; fi
    download_bundle
    downloading=no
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
    printf '%s\n' 'COMPOSE_PROJECT_NAME=qingdun-docker' 'QD_NETWORK=qingdun-docker-apps' \
        'QD_IMAGE=qingdun-docker:0.2-dev' >qingdun/.env
    printf '%s\n' "$digest" >qingdun/.bundle-sha256
    [ ! -e "$root" ] && [ ! -L "$root" ] || fail '安装目录已存在，请勿同时运行多个启动器。'
    mv qingdun "$root"
)

main() {
    url='https://github.com/caizhongrui/qingdun-waf/releases/download/v0.2-dev/qingdun-waf.zip'
    digest='b14d4cb9924104df47d9da71c0f39c6e85386f6f8f5e03a3bd636ad16fbb92b6'
    bytes=61783867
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
    docker compose version >/dev/null 2>&1 || fail '请先安装 Docker Compose v2。'
    os=$(docker info --format '{{.OSType}}') || fail '无法连接 Docker，请启动服务并检查当前用户的权限。'
    [ "$os" = linux ] || fail '请将 Docker 切换到 Linux 容器模式。'
    if [ ! -e "$root" ] && [ ! -L "$root" ]; then
        install_bundle
    fi
    [ ! -L "$root" ] && [ -f "$root/.bundle-sha256" ] && [ "$(cat "$root/.bundle-sha256")" = "$digest" ] &&
        [ -f "$root/compose.yaml" ] && [ -f "$root/.env" ] && [ -x "$root/waf" ] ||
        fail "目录 $root 不属于当前版本或文件不完整，未覆盖已有文件。"
    cd "$root"
    export COMPOSE_FILE="$root/compose.yaml" COMPOSE_PROJECT_NAME=qingdun-docker
    printf '%s\n' "部署目录 $root" '默认管理端口 9090，请仅允许可信设备访问。原有 80 和 443 保持不变。'
    unset QD_GITHUB_PROXY
    exec ./waf docker-console
}

# Only run once the complete script above has been received.
main
