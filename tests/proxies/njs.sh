#!/bin/sh
# Disposable, loopback-only login. Requires an image built from this revision,
# Docker, Node, playwright-core, Chrome and OpenSSL. The online test downloads
# one exact NGINX package. QD_TEST_NJS_DEB can supply that .deb instead.
set -eu
cd "$(dirname "$0")/../.."
work=$(mktemp -d /tmp/qd-njs.XXXXXXXX)
ct=$(basename "$work" | tr '[:upper:]' '[:lower:]')
img=${QD_IMAGE:-qingdun-waf:0.2-dev.4}
port=${QD_NJS_ADMIN:-19962}
src=""
cleanup(){
 if [ -n "$src" ]; then docker rm -fv "$src" >/dev/null 2>&1 || true;fi
 docker rm -fv "$ct" >/dev/null 2>&1 || true
 rm -rf "$work"
}
trap cleanup EXIT
cat >"$work/nginx.conf" <<'CONF'
worker_processes 1;
events {worker_connections 256;}
http {
  server {
    listen 18080;
    server_name shop.example.test;
    location / { proxy_pass http://127.0.0.1:18081; }
  }
  server {
    listen 127.0.0.1:18081;
    location / { return 200 "works"; }
  }
}
CONF
cp "$work/nginx.conf" "$work/before"
openssl req -x509 -newkey rsa:2048 -keyout "$work/key" -out "$work/cert" -nodes -days 1 -subj "/CN=localhost" >/dev/null 2>&1
src=$(docker create "$img")
docker cp "$src:/usr/local/bin/waf" "$work/waf"
docker run -d --name "$ct" -e QD_NGINX_CONFIG=/tmp/qd/nginx.conf \
 -e QD_NJS_CACHE=/tmp/qd-cache -v "$work:/tmp/qd" \
 -p "127.0.0.1:$port:$port" -p 127.0.0.1::18080 --entrypoint sh nginx:1.30.8 \
 -c 'set -eu; mv /usr/lib/nginx/modules/ngx_http_js_module.so /tmp/reference; exec nginx -c /tmp/qd/nginx.conf -g "daemon off;"' >/dev/null
docker cp "$work/waf" "$ct:/waf"
docker exec -d "$ct" sh -c 'echo $$ > /tmp/qd/waf.pid; exec /waf serve -data /tmp/qddata -admin-port "$1" -admin-cert /tmp/qd/cert -admin-key /tmp/qd/key' sh "$port"
export QD_NJS_CT="$ct" QD_NJS_TEST="$work" QD_NJS_PORT="$port"
export QD_NJS_APP="$(docker port "$ct" 18080/tcp)"
docker exec "$ct" mkdir /tmp/qd-cache
arch=$(docker image inspect "$img" --format '{{.Architecture}}')
export QD_NJS_ARCHIVE="/tmp/qd-cache/nginx-module-njs_1.30.8+1.0.2-1~trixie_${arch}.deb"
docker exec "$ct" sh -c 'printf invalid > "$1"' sh "$QD_NJS_ARCHIVE"
sleep 1
node tests/proxies/njs.cjs
docker exec "$ct" sh -c 'test ! -e /usr/lib/nginx/modules/ngx_http_js_module.so && cmp /tmp/reference /tmp/qd/qingdun-*/ngx_http_js_module.so && nginx -t -c /tmp/qd/nginx.conf'
cmp "$work/before" "$work"/.qingdun-*.bak
echo 'Verified installed module, untouched system directory and original backup'
