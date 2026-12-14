#!/bin/sh
# Test only. Use a disposable EL8/9/10 Docker image, its matching official
# nginx RPM and the unpacked qingdun directory. No host ports or writes.
set -eu
image=$1
rpm_file=$2
package=$3
arch=$(docker image inspect "$image" --format '{{.Architecture}}')
root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
docker run --rm -i --platform "linux/$arch" \
  -v "$root/internal/connect/keys/nginx_signing.key:/tmp/vendor.asc:ro" \
  -v "$rpm_file:/tmp/nginx.rpm:ro" \
  -v "$package/artifacts/$arch/waf:/tmp/waf:ro" --entrypoint sh "$image" -eu <<'END'
cat /etc/redhat-release
rpm --import /tmp/vendor.asc
rpmkeys -Kv /tmp/nginx.rpm > /tmp/result
grep -q 'Signature.*: OK' /tmp/result
grep -q 'Payload SHA256 digest: OK' /tmp/result
# Minimal test images may omit service management utilities. Start nginx
# directly. Only the fixture installation skips service dependencies.
rpm -i --nodeps /tmp/nginx.rpm >/dev/null
cat >/etc/nginx/nginx.conf <<'NGINX'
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
NGINX
nginx
fingerprint=$(sha256sum </etc/nginx/nginx.conf)
set -- connect -site shop.example.test -adapter nginx -external -detector 127.0.0.1:19080
/tmp/waf "$@"
test "$fingerprint" = "$(sha256sum </etc/nginx/nginx.conf)"
/tmp/waf "$@" -apply -install-njs
/tmp/waf "$@" -apply -install-njs
nginx -t
set -- /etc/nginx/.qingdun-*.bak
test "$#" -eq 1
test "$fingerprint" = "$(sha256sum <"$1")"
test "$(grep -c '^load_module ' /etc/nginx/nginx.conf)" -eq 1
test -f /etc/nginx/qingdun-*/ngx_http_js_module.so
END
