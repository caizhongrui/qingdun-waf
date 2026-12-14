#!/bin/sh
# QD_PACKAGE is the absolute path to an unpacked portable qingdun folder.
# Runs the same browser path against the host and containerized console.
set -eu
cd "$(dirname "$0")/../.."
base=$PWD
work=$(mktemp -d /tmp/qd-dockerui.XXXXXXXX)
tag=$(basename "$work" | tr '[:upper:]' '[:lower:]' | tr -d '.')
export QD_ADMIN_IP=127.0.0.1 QD_ADMIN_PORT=${QD_UI_PORT:-19964} QD_CHECK_PORT=19965
export COMPOSE_PROJECT_NAME="$tag" QD_NETWORK="$tag" QD_EXTERNAL_NETWORK=true QD_IMAGE="qd-docker-ui:$tag"
export QD_UI_WORK="$work" QD_UI_HOST=${QD_UI_HOST:-0}
real=$(command -v docker)
proc=""
cleanup(){
 if [ -n "$proc" ];then kill "$proc" 2>/dev/null || true; fi
 if [ "$QD_UI_HOST" = 0 ];then
  (cd "$QD_PACKAGE"; "$real" compose down -v >/dev/null 2>&1 || true)
  "$real" image rm "$QD_IMAGE" >/dev/null 2>&1 || true
 fi
 "$real" rm -f "$tag" >/dev/null 2>&1 || true
 "$real" network rm "$tag" >/dev/null 2>&1 || true
 rm -rf "$work"
}
test -f "$QD_PACKAGE/waf"
"$real" network create "$QD_NETWORK" >/dev/null
trap cleanup EXIT
mkdir "$work/etc" "$work/bin" "$work/cache"
cat >"$work/etc/nginx.conf" <<'CONF'
worker_processes 1;
events {worker_connections 128;}
http {
 server {listen 18080; server_name shop.example.test; location / {proxy_pass http://127.0.0.1:18081;}}
 server {listen 127.0.0.1:18081; location / {return 200 "works";}}
}
CONF
cp "$work/etc/nginx.conf" "$work/original"
if [ -n "${QD_TEST_NJS_DEB:-}" ];then
 arch=$("$real" image inspect --format '{{.Architecture}}' nginx:1.30.8)
 cp "$QD_TEST_NJS_DEB" "$work/cache/nginx-module-njs_1.30.8+1.0.2-1~trixie_${arch}.deb"
fi
export QD_UI_ID=$("$real" run -d --name "$tag" --network "$QD_NETWORK" -v "$work/etc:/etc/nginx" -v "$work/cache:/var/cache/apt/archives" \
 -p 127.0.0.1::18080 --entrypoint sh nginx:1.30.8 -ec 'mv /usr/lib/nginx/modules/ngx_http_js_module.so /tmp/reference; exec nginx -g "daemon off;"')
export QD_UI_APP=$("$real" port "$QD_UI_ID" 18080/tcp)
# Limit discovery to the new fixture even on a host running other proxies.
if [ "${QD_JOIN_TEST:-0}" = 1 ];then
 export QD_NETWORK="$tag-waf" QD_EXTERNAL_NETWORK=false
fi
export TEST_DOCKER="$real"
cat >"$work/bin/docker" <<'WRAP'
#!/bin/sh
if [ "$1" = ps ];then exec "$TEST_DOCKER" "$@" --filter id="$QD_UI_ID";fi
exec "$TEST_DOCKER" "$@"
WRAP
chmod +x "$work/bin/docker"
export PATH="$work/bin:$PATH"
cd "$QD_PACKAGE"
if [ "$QD_UI_HOST" = 1 ];then
 ./waf console -data "$work/state" -admin-bind 127.0.0.1 -admin-port "$QD_ADMIN_PORT" -proxy-port "$QD_CHECK_PORT" >"$work/login" 2>"$work/err" &
else
 ./waf docker-console >"$work/login" 2>"$work/err" &
fi
proc=$!
cd "$base"
for i in $(seq 1 120);do
 if grep -q '一次性登录码' "$work/login";then break;fi
 if ! kill -0 "$proc" 2>/dev/null;then tail -12 "$work/err";exit 1;fi
 sleep 0.5
done
grep -q '一次性登录码' "$work/login" || { tail -10 "$work/err"; exit 1; }
node tests/proxies/docker_ui.cjs
"$real" exec "$QD_UI_ID" nginx -t
test -f "$work/etc/nginx.conf"
cmp "$work/original" "$work"/etc/.qingdun-*.bak
if [ "$QD_UI_HOST" = 0 ];then
 cd "$QD_PACKAGE"
 docker compose stop --timeout 3 waf
else
 kill "$proc"
 wait "$proc" || true
 proc=""
fi
curl -sSf --max-time 5 "http://$QD_UI_APP/"|grep works
echo "PASS Docker UI, exact backup and fail-open (host=$QD_UI_HOST)"
