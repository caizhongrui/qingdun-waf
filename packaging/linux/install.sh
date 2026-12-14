#!/bin/sh
set -eu
cd "$(dirname "$0")"
test "$(id -u)" = 0 || { echo '请使用 sudo sh install.sh'; exit 1; }
test "$(uname -m)" = x86_64 || { echo '需要 Linux x86-64'; exit 1; }
test -d /run/systemd/system || { echo '需要 systemd，或直接运行 ./waf console'; exit 1; }
for path in /usr/bin/waf /etc/systemd/system/qingdun-waf.service /var/lib/waf /etc/waf; do
 if [ -e "$path" ] || [ -L "$path" ]; then echo "已有 $path，未更改既有安装。"; exit 1; fi
done
if id qingdun >/dev/null 2>&1; then echo '已有 qingdun 账号，请先核对既有安装。'; exit 1; fi
useradd --system --user-group --no-create-home --home-dir /var/lib/waf --shell /usr/sbin/nologin qingdun
install -d -m 0755 /etc/waf
install -d -m 0700 -o qingdun -g qingdun /var/lib/waf /etc/waf/keys
install -m 0755 waf /usr/bin/waf
install -m 0644 qingdun-waf.service /etc/systemd/system/qingdun-waf.service
systemctl daemon-reload
systemctl enable --now qingdun-waf.service
echo '控制台默认监听所有网卡的 9090 端口。执行 sudo waf console -data /var/lib/waf 获取登录码。'
