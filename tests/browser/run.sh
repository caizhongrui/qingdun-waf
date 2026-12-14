#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
work=$(mktemp -d "/tmp/waf-browser.XXXXXXXX")
export QD_TEST_HOME="$work/browser-test"
mkdir "$QD_TEST_HOME"
app="$QD_TEST_HOME/waf"
path="$QD_TEST_HOME/data"
cleanup(){
 if [ -n "${server:-}" ]; then
  kill -TERM "$server" 2>/dev/null || true
  wait "$server" || true
 fi
 rm -rf "$work"
}
trap cleanup EXIT
if [ -n "${WAF_BIN:-}" ]; then cp "$WAF_BIN" "$app"
else CGO_ENABLED=0 go build -o "$app" ./cmd/waf
fi
# Run the console integration against a throwaway proxy configuration only.
export QD_NGINX_CONFIG="$QD_TEST_HOME/nginx.conf" QD_NGINX_BIN="$QD_TEST_HOME/nginx"
cat > "$QD_NGINX_CONFIG" <<'CONF'
events {}
http { server {
 server_name onboarding.example.test;
 location / { proxy_pass http://website; }
 location /api/ { proxy_pass http://api; }
} }
CONF
printf '%s\n' '#!/bin/sh' 'if [ "$1" = -V ]; then echo "nginx version: nginx/1.30.8"; exit 0; fi' 'if [ "$1" = -p ]; then exit 0; fi' 'echo "$1" >> "$QD_TEST_HOME/proxy-actions"' > "$QD_NGINX_BIN"
chmod +x "$QD_NGINX_BIN"
"$app" serve -data "$path" -admin-bind 127.0.0.1 -admin-host console.example.test -admin-port 19890 -proxy-port 19880 -https-port 19843 &
server=$!
tries=60
while [ ! -S "$path/waf.sock" ]; do
 tries=$((tries-1))
 [ "$tries" -gt 0 ] && kill -0 "$server" || exit 1
 sleep 0.1
done
node tests/browser/accept.cjs
node tests/browser/feedback.cjs
if [ -n "${QD_CAPTURE:-}" ]; then
 mkdir -p "$QD_CAPTURE"
 cp "$QD_TEST_HOME"/*.png "$QD_CAPTURE/"
fi
