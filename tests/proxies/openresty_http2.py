"""Run the embedded Baota/OpenResty connector against HTTP/1.1 and HTTP/2."""
import http.client
import json
import os
from ipaddress import ip_address
from pathlib import Path
import secrets
import subprocess
import tempfile
import time

image = "openresty/openresty:alpine"
tag = "qd-stream-" + secrets.token_hex(6)
host = "panel.example.test"


def run(*args):
    return subprocess.check_output(args, text=True, timeout=90).strip()


def docker(*args):
    return run("docker", *args)


def waf(*args):
    return docker("exec", tag, "/test/waf", *args)


def port(n):
    return int(docker("port", tag, str(n)).split(":")[-1])


def visit(protocol, status, *args):
    response = run("curl", "--noproxy", "*", "--silent", "--show-error", "-k",
                   "--http" + protocol, "-i", "--max-time", "4",
                   "-H", "Host: " + host, *args, "https://127.0.0.1:%d/save?color=red" % https_port)
    assert response.startswith("HTTP/%s %s" % (protocol, status)), response[:160]
    if status == 200:
        assert response.endswith("upstream"), response[:160]
    else:
        assert "x-waf-request-id:" in response.lower(), response[:160]


def stats():
    headers = {"Host": "127.0.0.1:19091", "Origin": "http://127.0.0.1:19091", "Content-Type": "application/json"}
    client = http.client.HTTPConnection("127.0.0.1", port(19091), timeout=4)
    code = waf("console", "-data", "/tmp/data").splitlines()[1].split()[-1]
    client.request("POST", "/api/v1/session", json.dumps({"code": code}), headers)
    r = client.getresponse()
    assert r.status == 200
    headers["Cookie"] = r.getheader("Set-Cookie").split(";")[0]
    r.read()
    client.request("GET", "/api/v1/status", headers=headers)
    r = client.getresponse()
    assert r.status == 200
    data = json.load(r)
    assert data["inspected"]["s1"] > 0
    client.close()
    return data


with tempfile.TemporaryDirectory(prefix="qd-stream-") as d:
    p = Path(d)
    arch = docker("image", "inspect", image, "--format", "{{.Architecture}}")
    subprocess.run(["go", "build", "-o", str(p/"waf"), "./cmd/waf"], check=True,
                   env=dict(os.environ, GOARCH=arch, GOOS="linux", CGO_ENABLED="0"))
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                    "-subj", "/CN="+host, "-keyout", str(p/"test.key"), "-out", str(p/"test.crt")],
                   check=True, stderr=subprocess.DEVNULL)
    site = dict(id="s1", host=host, entry="nginx", kind="JSON API", proxy="127.0.0.1",
                mode="observe", rate="off", speed=30, burst=60, limit=1024,
                methods=["GET", "POST"], routes=[], builtinIds=["942100"], ipPolicy={"allow": []})
    (p/"site.json").write_text(json.dumps({"sites": [site], "plans": []}))
    (p/"nginx.conf").write_text("""
worker_processes 1;
error_log stderr warn;
events {}
http {
    access_log off;
    server { listen 127.0.0.1:18080; location / { return 200 upstream; } }
    server {
        listen 18443 ssl;
        http2 on;
        ssl_certificate /test/test.crt;
        ssl_certificate_key /test/test.key;
        server_name panel.example.test;
        include /tmp/qd/server.conf;
        location ^~ / {
            include /tmp/qd/access.conf;
            proxy_pass http://127.0.0.1:18080;
        }
    }
}
""")
    try:
        docker("run", "-d", "--name", tag, "-v", d + ":/test:ro",
               "-p", "127.0.0.1::18443", "-p", "127.0.0.1::19091", "--entrypoint", "sh",
               image, "-ec", "/test/waf connect -site panel.example.test -adapter openresty "
               "-detector 127.0.0.1:9080 -out /tmp/qd; exec openresty -c /test/nginx.conf -g 'daemon off;'")
        time.sleep(.35)
        docker("exec", "-d", tag, "sh", "-ec", "echo $$ >/tmp/test.pid; exec /test/waf serve "
               "-data /tmp/data -admin-bind 0.0.0.0 -admin-port 19091")
        docker("exec", tag, "sh", "-ec", "for n in $(seq 1 50); do test ! -S /tmp/data/waf.sock || exit 0; sleep .1; done;exit 1")
        waf("apply", "/test/site.json", "-data", "/tmp/data", "-base", "0")
        https_port = port(18443)
        for proto in ("1.1", "2"):
            visit(proto, 200)
            visit(proto, 200, "-H", "Content-Type: application/json", "--data", '{"key":"value"}')
            visit(proto, 400, "-H", "Content-Type: application/json", "--data", "{")
        visit("2", 200, "-H", "Content-Type: application/json", "--data", '{"key":"' + "x"*20480 + '"}')
        time.sleep(1)
        n = sum(row["Counts"][0] for row in stats()["stats"])
        assert n == 7, n

        # Change only rate limiting. Rule enforcement stays in observation mode.
        for rev, mode in enumerate(("observe", "block"), 1):
            site.update(rate=mode, speed=1, burst=1)
            (p/"site.json").write_text(json.dumps({"sites": [site], "plans": []}))
            waf("apply", "/test/site.json", "-data", "/tmp/data", "-base", str(rev))
            for proto in ("2", "1.1"):
                time.sleep(1.1)  # Permit the same IP to replenish one token.
                visit(proto, 200)
                visit(proto, 429 if mode == "block" else 200, "-H", "X-Forwarded-For: 192.0.2.211",
                      "-H", "X-Real-IP: 192.0.2.211")
            print("HTTP/2 + HTTP/1.1", mode, "speed=1 burst=1:", "200/429" if mode == "block" else "200/200")
        time.sleep(1.1)
        visit("2", 200)
        time.sleep(1)
        data = stats()
        assert sum(row["Counts"][0] for row in data["stats"]) == 16
        assert sum(row["WouldLimit"] for row in data["stats"]) == 2
        assert sum(row["Counts"][3] for row in data["stats"]) == 2
        for result, action in (("would_limit", "forward"), ("limited", "limit")):
            matches = [e for e in data["events"] if e["rateResult"] == result]
            assert len(matches) == 2 and all(e["action"] == action for e in matches)
            # OpenResty supplies the socket address for both protocol paths.
            ips = {ip_address(e["sourceIp"]) for e in matches}
            assert len(ips) == 1 and ip_address("192.0.2.211") not in ips
        print("Rate counters, event outcomes and recovery after refill OK")
        docker("exec", tag, "sh", "-c", 'kill -TERM "$(cat /tmp/test.pid)"')
        time.sleep(.6)
        visit("2", 200)
        print("HTTP/1.1 + HTTP/2 GET, POST, disk-buffered body, 400, 16 recorded and fail-open OK")
    except Exception:
        print(docker("logs", tag)[-500:])
        raise
    finally:
        subprocess.run(["docker", "rm", "-f", tag], stdout=subprocess.DEVNULL, check=False)
