#!/bin/sh
# Disposable integration test. Only the Nginx container owns the network namespace.
set -eu
cd "$(dirname "$0")/../.."
export QD_IMAGE="${QD_IMAGE:-qingdun-waf:0.2-dev.1}"
docker image inspect "$QD_IMAGE" >/dev/null
work=$(mktemp -d /tmp/qd-nginx.XXXXXXXX)
id=$(basename "$work" | tr '[:upper:]' '[:lower:]')
export QD_TEST_WAF="$id-waf"
cleanup(){
 docker logs --tail=12 "$id" 2>&1 | cut -c1-300
 docker unpause "$QD_TEST_WAF" >/dev/null 2>&1 || true
 docker rm -fv "$QD_TEST_WAF" "$id-app" "$id" >/dev/null 2>&1 || true
 docker image rm "$id-app" >/dev/null 2>&1 || true
 rm -rf "$work"
}
trap cleanup EXIT
GOOS=linux GOARCH=$(docker image inspect "$QD_IMAGE" --format '{{.Architecture}}') CGO_ENABLED=0 go build -o "$work/backend" tests/docker/backend.go
printf 'FROM scratch\nCOPY backend /backend\nUSER 65532:65532\nENTRYPOINT ["/backend","echo"]\n' > "$work/Dockerfile"
docker build -q -t "$id-app" "$work"
docker run -d --name "$id" -p 127.0.0.1::18081 -p 127.0.0.1:19971:19971 \
 -v "$PWD/packaging/nginx:/etc/nginx/qingdun:ro" -v "$PWD/tests/nginx/nginx.conf:/etc/nginx/nginx.conf:ro" \
 --entrypoint nginx "${QD_NGINX_IMAGE:-nginx:1.30.8}" -g 'daemon off;'
docker exec "$id" nginx -t
docker run -d --name "$id-app" --network "container:$id" --read-only --cap-drop=ALL "$id-app"
docker run -d --name "$QD_TEST_WAF" --network "container:$id" --cap-drop=ALL --tmpfs /tmp:rw,nosuid,noexec,size=64m,mode=1777 "$QD_IMAGE" serve -docker -bind 0.0.0.0 -https-port 8443 -admin-port 19971
export QD_TEST_ADMIN=$(docker port "$id" 19971/tcp)
export QD_TEST_APP=$(docker port "$id" 18081/tcp)
node tests/nginx/check.cjs
