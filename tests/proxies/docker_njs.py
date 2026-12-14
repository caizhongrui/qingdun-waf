"""Integration test using disposable containers. Pass the unpacked portable
waf launcher. No Docker socket, host nginx.conf or existing site is used.
"""
import argparse
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.request import urlopen

def docker(*args):
    return subprocess.check_output(['docker', *args], text=True, timeout=45).strip()

def remove(ct):
    subprocess.run(['docker','rm','-fv',ct],check=True,stdout=subprocess.DEVNULL)

def exercise(tool,image,mode):
    with tempfile.TemporaryDirectory(prefix="qd-container.") as tmp:
        folder=Path(tmp)
        config=folder/'nginx.conf'
        original="""worker_processes 1;
events { worker_connections 128; }
http {
 server { listen 18080; server_name store.example.test;
   location / { proxy_pass http://127.0.0.1:18081; }
 }
 server { listen 127.0.0.1:18081; location / { return 200 "ok"; } }
}
"""
        config.write_text(original)
        start='exec nginx -g "daemon off;"'
        if mode=='remove':
            start='test -f /tmp/reference || mv /usr/lib/nginx/modules/ngx_http_js_module.so /tmp/reference || exit 1; '+start
        volume=['-v',str(folder)+':/etc/nginx'] if mode!='slim' else ['-v',str(folder)+':/test:ro']
        if mode=='slim':
            start='cp /test/nginx.conf /etc/nginx/nginx.conf && '+start
        ct=docker('run','-d','-p','127.0.0.1::18080','--entrypoint','sh',*volume,image,'-c',start)
        try:
            addr='http://'+docker('port',ct,'18080/tcp')
            def check():
                for _ in range(20):
                    try:
                        if urlopen(addr,timeout=3).read()==b'ok':
                            return
                    except OSError:
                        pass
                    time.sleep(.2)
                raise AssertionError('original upstream unreachable '+addr+' '+docker('logs','--tail=5',ct))
            check()
            def connect(*args,success=True):
                result=subprocess.run([tool,'connect','-container',ct,'-site','store.example.test',
                    '-detector','192.0.2.10:9080',*args],text=True,stdout=subprocess.PIPE,
                    stderr=subprocess.STDOUT,timeout=125)
                if (result.returncode==0)!=success:
                    raise AssertionError(result.stdout)
                return result.stdout
            preview=connect()
            assert '预览完成' in preview,preview
            assert config.read_text()==original
            if mode!='present':
                assert '缺少模块' in preview
                assert '-install-njs' in connect('-apply',success=False)
                assert config.read_text()==original
            else:
                assert '已安装' in preview
            print(connect('-apply','-install-njs'),flush=True)
            assert '未重复写入' in connect('-apply','-install-njs')
            assert 'proxy_pass http://127.0.0.1:18081;' in docker('exec',ct,'cat','/etc/nginx/nginx.conf')
            assert not docker('exec',ct,'sh','-c','ls -d /tmp/qd-connect.* 2>/dev/null || true')
            if mode!='slim':
                assert [x.read_text() for x in folder.glob('.qingdun-*.bak')]==[original]
                docker('restart','--time','3',ct)
                addr='http://'+docker('port',ct,'18080/tcp')
            check()
            print('PASS',image,mode,flush=True)
        finally:
            remove(ct)

if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('launcher')
    parser.add_argument('--online', action='store_true')
    args=parser.parse_args()
    exercise(args.launcher,'nginx:1.30.8','present')
    if args.online:
        exercise(args.launcher,'nginx:1.30.8','remove')
        exercise(args.launcher,'nginx:1.30.8-alpine-slim','slim')
