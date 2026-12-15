"""Test live auto-attachment without opening host proxy or console ports."""
import json, os, subprocess, secrets, time, tempfile
from pathlib import Path
from urllib.request import urlopen,Request
from urllib.error import HTTPError
image=os.getenv("QD_IMAGE","qingdun-waf:0.2-dev.4")
def cmd(*args):
    return subprocess.check_output(["docker",*args],text=True,timeout=45).strip()
def cleanup(name):
    subprocess.run(["docker","rm","-fv",name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
with tempfile.TemporaryDirectory(prefix="qd-auto.") as tmp:
    root=Path(tmp)
    src=cmd("create",image)
    try: cmd("cp",src+":/usr/local/bin/waf",str(root/"waf"))
    finally: cleanup(src)
    for adapter,proxy in [("nginx","nginx:1.30.8"),("openresty","openresty/openresty:alpine")]:
        ct="qd-auto-"+secrets.token_hex(6)
        folder=root/adapter
        folder.mkdir()
        config=folder/"nginx.conf"
        text="""worker_processes 1;
events { worker_connections 128; }
http {
  server { listen 18080; server_name portal.example.test;
    location / { proxy_pass http://127.0.0.1:18081; }
    location /api/ { proxy_pass http://127.0.0.1:18081; }
  }
  server { listen 127.0.0.1:18081; location / { return 200 "ok"; } }
}
"""
        config.write_text(text)
        try:
            cmd("run","-d","--name",ct,"-p","127.0.0.1::18080","--entrypoint",adapter,
                "-v",str(folder)+":/config","-v",str(root/"waf")+":/waf:ro",
                proxy,"-c","/config/nginx.conf","-g","daemon off;")
            cmd("exec","-d",ct,"/waf","serve","-admin-bind","127.0.0.1","-data","/tmp/testdata","-proxy-port","19080")
            addr="http://"+cmd("port",ct,"18080/tcp")+"/"
            time.sleep(0.8)
            def cli(*args):return cmd("exec",ct,"/waf",*args,"-data","/tmp/testdata")
            def connect(*args):return cli("connect","-config","/config/nginx.conf","-adapter",adapter,*args)
            assert urlopen(addr,timeout=3).read()==b"ok"
            assert "预览完成" in connect()
            assert text==config.read_text()
            print(connect("-apply"),flush=True)
            assert "已存在" in connect("-apply")
            assert json.loads(cli("export"))["sites"][0]["entry"]==adapter
            time.sleep(0.5)
            assert urlopen(addr,timeout=3).read()==b"ok"
            for path in ("","api/products"):
                try: urlopen(Request(addr+path,data=b"{",headers={"Content-Type":"application/json"}),timeout=3)
                except HTTPError as e: assert e.code==400 and e.headers["X-WAF-Request-ID"],e.code
                else: raise AssertionError("not inspected")
            assert "proxy_pass http://127.0.0.1:18081;" in config.read_text()
            assert any(p.read_text()==text for p in folder.glob(".qingdun-*.bak"))
            print(adapter,"PASS: preview, enrollment, reload, idempotence, detection, original upstream")
        except Exception:
            print(cmd("logs","--tail=8",ct)[-640:])
            raise
        finally: cleanup(ct)
