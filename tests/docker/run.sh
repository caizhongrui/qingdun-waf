#!/bin/sh
# Run against a locally built image in a disposable Compose project.
set -eu
cd "$(dirname "$0")/../.."
export QD_IMAGE="${QD_IMAGE:-qingdun-waf:0.2-dev.5}"
docker image inspect "$QD_IMAGE" >/dev/null
export QD_TEST_DIR=$(mktemp -d "/tmp/qd-docker.XXXXXXXX")
export COMPOSE_PROJECT_NAME="qdtest$(basename "$QD_TEST_DIR"|cut -d. -f2|tr '[:upper:]' '[:lower:]')"
export QD_ADMIN_IP=127.0.0.1 QD_HTTPS_IP=127.0.0.1
export QD_NETWORK="$COMPOSE_PROJECT_NAME-net" QD_EXTERNAL_NETWORK=false
export QD_ADMIN_PORT="${QD_TEST_ADMIN:-19981}" QD_HTTPS_PORT="${QD_TEST_TLS:-19983}"
export QD_ADMIN_HOST= QD_ADMIN_CERT= QD_ADMIN_KEY=
export COMPOSE_FILE="$PWD/compose.yaml"
export QD_FIXTURE="$COMPOSE_PROJECT_NAME-app"
cleanup(){
 for name in orders catalog holder holder2; do
  docker rm -f "$COMPOSE_PROJECT_NAME-$name" >/dev/null 2>&1 || true
 done
 docker compose down -v >/dev/null
 docker image rm "$QD_FIXTURE" >/dev/null 2>&1 || true
 rm -rf "$QD_TEST_DIR"
}
trap cleanup EXIT
mkdir "$QD_TEST_DIR/build"
GOOS=linux GOARCH=$(docker image inspect "$QD_IMAGE" --format '{{.Architecture}}') CGO_ENABLED=0 go build -o "$QD_TEST_DIR/build/backend" tests/docker/backend.go
printf 'FROM scratch\nCOPY backend /backend\nUSER 65532:65532\nENTRYPOINT ["/backend"]\n' > "$QD_TEST_DIR/build/Dockerfile"
docker build -q -t "$QD_FIXTURE" "$QD_TEST_DIR/build"
docker compose up --no-build -d
node tests/docker/traffic.cjs
if [ -n "${QD_CAPTURE:-}" ];then
 mkdir -p "$QD_CAPTURE"
 cp "$QD_TEST_DIR"/*.png "$QD_CAPTURE/"
fi
