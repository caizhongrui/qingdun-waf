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

install_bundle() (
    umask 077
    tmp=$(mktemp -d "$HOME/.qingdun-install.XXXXXXXX") || fail '无法在用户目录创建临时文件。'
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM
    cd "$tmp"
    printf '%s\n' '正在下载轻盾 v0.2-dev 免安装包（58.9 MiB）…'
    curl -q --proto '=https' --proto-redir '=https' -fL --progress-bar --retry 2 --connect-timeout 15 --max-time 600 \
        -o bundle.zip "$url" || fail '下载失败，请检查到 GitHub 的连接，或使用离线包。'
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
    exec ./waf docker-console
}

# Only run once the complete script above has been received.
main
