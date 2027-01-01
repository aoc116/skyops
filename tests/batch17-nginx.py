"""Run each actual Nginx template on temporary unprivileged loopback ports."""
import os, subprocess, tempfile, socket, time, shutil, http.client, ssl
import argparse, re, base64
from pathlib import Path
repo=Path(__file__).resolve().parents[1]
nginx=os.environ.get('NGINX_BIN','nginx')
def port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0))
        return sock.getsockname()[1]
def check_upgrade(ctx, port):
    # The external authority is simulated in HTTP headers. TCP stays on loopback.
    host = '203.88.123.244:18443'
    for path in ('/ws/terminal', '/ws/rdp'):
        for authority, origin, expected in (
            (host, 'https://' + host, 101),
            ('203.88.123.244', 'https://' + host, 403),
            (host, 'https://203.88.123.244:18444', 403),
            (host, 'https://other.example:18443', 403),
            (host, None, 403),
            ('mgmt.example', 'https://mgmt.example', 101),
        ):
            headers = {
                'Host': authority, 'Upgrade': 'websocket', 'Connection': 'Upgrade',
                'Sec-WebSocket-Version': '13',
                'Sec-WebSocket-Key': base64.b64encode(os.urandom(16)).decode('ascii'),
            }
            if origin:
                headers['Origin'] = origin
            client = http.client.HTTPSConnection('127.0.0.1', port, context=ctx, timeout=3)
            try:
                client.request('GET', path, headers=headers)
                result = client.getresponse()
                if result.status != expected:
                    raise AssertionError((path, authority, origin, result.status, expected))
                if expected == 101 and not result.getheader('Sec-WebSocket-Accept'):
                    raise AssertionError('missing upgrade response header')
                result.close()
            finally:
                client.close()
    client = http.client.HTTPSConnection('127.0.0.1', port, context=ctx, timeout=3)
    try:
        client.request('GET', '/api/v1/health', headers={'Host': host})
        response = client.getresponse()
        if response.status != 200 or response.read().decode() != host:
            raise AssertionError('API upstream lost the original Host')
    finally:
        client.close()


def test(mode, upstream=None):
    with tempfile.TemporaryDirectory() as tmp:
        d=Path(tmp)
        web=d/'web'
        if upstream:
            web.mkdir()
        else:
            shutil.copytree(repo/'frontend/dist',web)
        (web/'assets').mkdir(exist_ok=True)
        (web/'assets/legacy.js').write_text('legacy')
        p=port()
        subprocess.run(['openssl','req','-newkey','rsa:2048','-nodes','-x509','-days','1','-subj','/CN=localhost','-addext','subjectAltName=IP:127.0.0.1','-keyout',str(d/'privkey.pem'),'-out',str(d/'fullchain.pem')],check=True,stderr=subprocess.DEVNULL)
        if mode=='bt':
            tpl=(repo/'deploy/bt/nginx-skyops-bt.conf').read_text()
            conf=f'server {{ listen 127.0.0.1:{p} ssl; ssl_certificate {d}/fullchain.pem; ssl_certificate_key {d}/privkey.pem;\n'+tpl+'\n}'
        else:
            conf=(repo/'deploy/native/nginx-skyops.conf').read_text().replace('listen 80;',f'listen 127.0.0.1:{port()};').replace('listen 443 ssl;',f'listen 127.0.0.1:{p} ssl;').replace('/etc/skyops/tls/',str(d)+'/')
        conf=conf.replace('/www/wwwroot/skyops/current/frontend',str(web))
        # Check each location separately: a duplicate in /api/ cannot mask
        # a missing Host directive in /ws/.
        for route in ('api', 'ws'):
            block = re.search(r'location\s+\^~\s+/' + route + r'/\s*\{([^{}]*)\}', conf)
            if not block:
                raise AssertionError(f'{mode}: missing /{route}/')
            body = re.sub(r'(?m)#.*$', '', block.group(1))
            hosts = re.findall(r'(?i)\bproxy_set_header\s+host\s+([^;]+);', body)
            if [h.strip() for h in hosts] != ['$http_host']:
                raise AssertionError(f'{mode}: /{route}/ must set Host to $http_host once')
        if upstream:
            if not re.fullmatch(r'http://127[.]0[.]0[.]1:[0-9]+', upstream):
                raise ValueError('expected a loopback test server')
            conf=conf.replace('http://127.0.0.1:8080',upstream)
        prefix=f'''pid {d}/pid;
error_log {d}/err.log;
events {{}}
http {{
  access_log off;
  types {{ text/html html; text/css css; application/javascript js; }}
  client_body_temp_path {d}/body;
  proxy_temp_path {d}/proxy;
  fastcgi_temp_path {d}/fastcgi;
  uwsgi_temp_path {d}/uwsgi;
  scgi_temp_path {d}/scgi;
'''
        (d/'nginx.conf').write_text(prefix+conf+'\n}\n')
        cmd=[nginx,'-p',str(d)+'/', '-c',str(d/'nginx.conf'),'-e','stderr']
        subprocess.run(cmd+['-t'],check=True)
        proc=subprocess.Popen(cmd+['-g','daemon off; master_process off;'])
        try:
            ctx=ssl.create_default_context(cafile=str(d/'fullchain.pem'))
            for _ in range(50):
                if proc.poll() is not None:raise RuntimeError((d/'err.log').read_text())
                if (d/'pid').exists() and (d/'pid').read_text().strip()==str(proc.pid):break
                time.sleep(.04)
            if upstream:
                check_upgrade(ctx, p)
                print(mode, 'PASS 12 WSS handshake checks and API Host')
                return
            def get(url,expected):
                client=http.client.HTTPSConnection('127.0.0.1',p,context=ctx,timeout=5)
                client.request('GET',url)
                r=client.getresponse()
                data=r.read()
                client.close()
                assert r.status==expected,(url,r.status)
                assert r.getheader('Content-Security-Policy') and r.getheader('Strict-Transport-Security')
                return r,data
            for url in ['/assets','/assets/','/assets/?group=1','/assets/1/terminal','/assets/1/files','/assets/1/rdp']:
                r,data=get(url,200)
                assert data==(web/'index.html').read_bytes() and not r.getheader('Location')
                assert '604800' not in str(r.getheader('Cache-Control'))
            for f in [web/'assets/legacy.js',next((web/'static').glob('*.js')),next((web/'static').glob('*.css'))]:
                r,data=get('/'+str(f.relative_to(web)),200)
                assert data==f.read_bytes()
                cache=r.getheader('Cache-Control')
                assert 'public' in cache and cache.count('max-age=604800')==1,cache
            for url in ['/assets/missing.js','/static/missing.css','/data/configs/config.yaml','/assets/.git/config']:
                get(url,404)
            print(mode,'PASS 13 HTTPS checks')
        finally:
            proc.terminate()
            proc.wait(timeout=5)
if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--ws-upstream', help='loopback server supplied by TestNginxWebSocketHost')
    args = parser.parse_args()
    for mode in ('bt', 'native'):
        test(mode, args.ws_upstream)
