"""Exercise embedded connectors with disposable, loopback-only Docker services."""
from pathlib import Path
from tempfile import TemporaryDirectory
import json, os, secrets, subprocess, http.client, time, textwrap, sys

IMAGE=os.getenv("QD_IMAGE","qingdun-waf:0.2-dev.1")
PROXIES={"openresty":"openresty/openresty:alpine","traefik":"traefik:v3.5","haproxy":"haproxy:3.2-alpine","envoy":"envoyproxy/envoy:v1.35-latest"}
auto="--auto" in sys.argv
names=[x for x in sys.argv[1:] if x!="--auto"] or (["haproxy","envoy","traefik"] if auto else list(PROXIES))
assert all(k in PROXIES for k in names)
tag="qd-check-"+secrets.token_hex(6)
app,waf=tag+"-app",tag+"-waf"

def docker(*args):
    return subprocess.check_output(["docker",*args],text=True,timeout=80).strip()

def cli(*args):
    return docker("exec",waf,"waf",*args)

def cleanup(*args):
    subprocess.run(["docker",*args],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=15)

def doc(mode):
    sites=[]
    for k in names:
        sites.append(dict(id=k,host=k+".example.test",entry=k,kind="JSON API",proxy="127.0.0.1",origin="",mode=mode,
            rate="off",speed=30,burst=60,limit=1024,methods=["GET","POST"],routes=[],builtinIds=[],ipPolicy=dict(allow=[])))
    rules=[dict(id="U1",name="Color",enabled=True,action="block",method="POST",pathOp="eq",path="/save",source="json",op="eq",key="color",value="blue"),
           dict(id="U2",name="Query",enabled=True,action="block",method="GET",pathOp="eq",path="/test",source="query",op="eq",key="name",value="green")]
    return dict(sites=sites,plans=[dict(id="P1",name="Local",enabled=True,bind=names,rules=rules)])

def setup(folder,k):
    if k=="openresty":
        (folder/"test.conf").write_text("""events {}
http { access_log off; server { listen 18081; server_name openresty.example.test;
    include /files/server.conf;
    location / { include /files/access.conf; proxy_pass http://127.0.0.1:8080; }
} }
""")
        return ["openresty","-c","/files/test.conf","-g","daemon off;"]
    if k=="haproxy":
        (folder/"test.cfg").write_text("global\n"+textwrap.indent((folder/"global.cfg").read_text().replace("/etc/haproxy/","/files/"),"    ")+"""
defaults
    mode http
    timeout connect 1s
    timeout client 2s
    timeout server 2s
frontend web
    bind :18081
"""+textwrap.indent((folder/"site.cfg").read_text(),"    ")+"""
    default_backend app
backend app
    server s 127.0.0.1:8080
""")
        return ["haproxy","-f","/files/test.cfg"]
    if k=="traefik":
        (folder/"test.yaml").write_text((folder/"static.yaml").read_text()+"""
entryPoints:
  web:
    address: ":18081"
providers:
  file:
    filename: /files/router.yaml
""")
        (folder/"router.yaml").write_text((folder/"dynamic.yaml").read_text()+"""
  routers:
    web:
      rule: Host(`traefik.example.test`)
      service: app
      middlewares: [qingdun-traefik-example-test]
  services:
    app:
      loadBalancer:
        servers:
        - url: http://127.0.0.1:8080
""")
        return ["--configFile=/files/test.yaml"]
    if k=="envoy":
        (folder/"test.yaml").write_text("""static_resources:
  listeners:
  - name: ingress
    address:
      socket_address: {address: 0.0.0.0, port_value: 18081}
    filter_chains:
    - filters:
      - name: envoy.filters.network.http_connection_manager
        typed_config:
          "@type": type.googleapis.com/envoy.extensions.filters.network.http_connection_manager.v3.HttpConnectionManager
          stat_prefix: http
          route_config:
            name: app
            virtual_hosts:
            - name: app
              domains: ["envoy.example.test"]
              routes:
              - match: {prefix: "/"}
                route: {cluster: app}
          http_filters:
"""+textwrap.indent((folder/"filter.yaml").read_text(),"          ")+"""
          - name: envoy.filters.http.router
            typed_config:
              "@type": type.googleapis.com/envoy.extensions.filters.http.router.v3.Router
  clusters:
"""+textwrap.indent((folder/"cluster.yaml").read_text(),"  ")+"""
  - name: app
    type: STATIC
    connect_timeout: 1s
    load_assignment:
      cluster_name: app
      endpoints:
      - lb_endpoints:
        - endpoint:
            address:
              socket_address: {address: 127.0.0.1, port_value: 8080}
""")
        return ["-c","/files/test.yaml","--concurrency","1","-l","warning"]

def prepare(folder,k):
    # Start with only the customer configuration. No connector files, system
    # services, host proxy directories or host daemon sockets are mounted.
    folder.mkdir()
    path="/files/test.cfg" if k=="haproxy" else "/files/test.yaml"
    for name in {"haproxy":["global.cfg","site.cfg"],"traefik":["static.yaml","dynamic.yaml"],"envoy":["filter.yaml","cluster.yaml"]}[k]:
        (folder/name).write_text("")
    cmd=setup(folder,k)
    if k=="traefik":
        router=folder/"router.yaml"
        router.write_text("http:"+router.read_text().replace("      middlewares: [qingdun-traefik-example-test]",""))
    for name in ("global.cfg","site.cfg","static.yaml","dynamic.yaml","filter.yaml","cluster.yaml"):
        (folder/name).unlink(missing_ok=True)
    original={f:f.read_bytes() for f in folder.iterdir()}
    def run(*args):
        # Execute from the Linux container filesystem, not a shared host
        # executable mount. Only the disposable configuration is shared.
        test=docker("create","--network","none","--user","0:0","--entrypoint","/waf","-v",str(folder)+":/files",
             PROXIES[k],"connect","-data","/tmp/unused","-external","-adapter",k,
             "-site",k+".example.test","-config",path,"-detector","127.0.0.1:9080",*args)
        try:
            docker("cp",str(folder.parent/"waf"),test+":/waf")
            result=docker("start","-a",test)
            assert docker("inspect","--format","{{.State.ExitCode}}",test)=="0",result
            return result
        finally:
            cleanup("rm","-fv",test)
    flags=["-workdir","/files","-offline"] if k=="traefik" else []
    assert "预览完成" in run(*flags)
    assert original=={f:f.read_bytes() for f in folder.iterdir()}
    assert "等待代理重新加载" in run(*flags,"-apply")
    assert "已存在" in run(*flags,"-apply")
    assert sorted(f.read_bytes() for f in folder.glob(".qingdun-*.bak"))==sorted(original.values())
    print(k,"auto-edit, backup and idempotence OK",flush=True)
    return cmd

def check(root,k,port):
    folder=root/k
    if auto:
        cmd=prepare(folder,k)
    else:
        cli("connect","-adapter",k,"-site",k+".example.test","-out","/data/"+k)
        docker("cp",waf+":/data/"+k,str(folder))
        cmd=setup(folder,k)
    flags=["--workdir","/files"] if k=="traefik" else []
    docker("run","-d","--name",tag,"--network","container:"+app,"-v",str(folder)+":/files:ro",*flags,PROXIES[k],*cmd)
    def visit(path,status,body=""):
        global count
        c=http.client.HTTPConnection("127.0.0.1",port,timeout=2)
        method="POST" if body else "GET"
        c.request(method,path,body.encode(),{"Host":k+".example.test","Content-Type":"application/json","X-Qingdun-Ip":"192.0.2.1","X-Qingdun-Method":"DELETE"})
        r=c.getresponse()
        text=r.read().decode()
        c.close()
        assert r.status==status,(path,status,r.status,text[:140])
        if status==200:
            count+=1
            assert text==f"echo {count} {method} {path} {body}",text[:120]
        else: assert r.getheader("X-WAF-Request-ID"),r.headers
    try:
        time.sleep(1.2)
        visit("/save?x=y",200,'{"color":"红色"}')
        visit("/save",403,'{"color":"blue"}')
        visit("/test?name=green",403)
        visit("/save",400,"{")
        docker("pause",waf)
        try:
            visit("/save",200,'{"color":"blue"}')
        finally: docker("unpause",waf)
        visit("/test?name=green",403)
        docker("kill",waf)
        try:
            visit("/save",200,'{"color":"blue"}')
        finally:
            docker("start",waf)
            time.sleep(1)
        visit("/test?name=green",403)
        visit("/after",200)
        print(k,"PASS: JSON, query, input validation, original POST once, pause, kill, recovery",flush=True)
    except Exception:
        print(k,docker("logs","--tail=12",tag)[-1200:],flush=True)
        raise
    finally: cleanup("rm","-fv",tag)

count=0
with TemporaryDirectory(prefix="qd-bridges.") as temp:
    root=Path(temp).resolve()
    try:
        arch=docker("image","inspect",IMAGE,"--format","{{.Architecture}}")
        subprocess.run(["go","build","-o",str(root/"backend"),"tests/docker/backend.go"],env=dict(os.environ,GOOS="linux",GOARCH=arch,CGO_ENABLED="0"),check=True)
        docker("run","-d","--name",app,"-p","127.0.0.1::18081","--entrypoint","/backend","-v",str(root/"backend")+":/backend:ro",IMAGE,"echo")
        port=int(docker("port",app,"18081/tcp").split(":")[-1])
        for mode in ("observe","block"): (root/(mode+".json")).write_text(json.dumps(doc(mode)))
        docker("run","-d","--name",waf,"--network","container:"+app,"--tmpfs","/tmp:rw,mode=1777","-v",str(root)+":/cases:ro",IMAGE,"serve","-admin-bind","127.0.0.1")
        time.sleep(0.6)
        for i,mode in enumerate(("observe","block")):
            cli("apply","/cases/"+mode+".json","-base",str(i),"-confirm-block")
        if auto: docker("cp",waf+":/usr/local/bin/waf",str(root/"waf"))
        for k in names: check(root,k,port)
    finally:
        cleanup("rm","-fv",tag,waf,app)
