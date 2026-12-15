#!/bin/sh
set -eu
cd "$(dirname "$0")"
test "$(id -u)" = 0 || { echo '请使用 sudo sh install.sh'; exit 1; }
test "$(uname -m)" = x86_64 || { echo '需要 Linux x86-64'; exit 1; }
test -d /run/systemd/system || { echo '需要 systemd，或直接运行 ./waf console'; exit 1; }
install_timer() {
 for unit in qingdun-update.service qingdun-update.timer; do
  install -m 0644 "$unit" "/etc/systemd/system/$unit"
 done
 systemctl daemon-reload
 systemctl enable --now qingdun-update.timer
 /usr/bin/waf panel-helper --setup || echo '宝塔助手未能启动，轻盾仍在运行。请检查本机服务。' >&2
 echo '在「系统管理 → 软件升级」开启自动升级。也可执行 sudo waf upgrade 立即升级。'
}
if [ -f /usr/bin/waf ] && [ ! -L /usr/bin/waf ] && [ -f /etc/systemd/system/qingdun-waf.service ] && [ -f /var/lib/waf/config.db ]; then
 systemctl is-active --quiet qingdun-waf.service || { echo '请先启动原来的轻盾服务。'; exit 1; }
 ./waf upgrade --from-installer
 install_timer
 exit 0
fi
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
install_timer
echo '控制台默认监听所有网卡的 9090 端口。执行 sudo waf console -data /var/lib/waf 获取登录码。'
