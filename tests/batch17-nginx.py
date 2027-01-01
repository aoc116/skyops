"""Run each actual Nginx template on temporary unprivileged loopback ports."""
import os, subprocess, tempfile, socket, time, shutil, http.client, ssl
from pathlib import Path
repo=Path(__file__).resolve().parents[1]
nginx=os.environ.get('NGINX_BIN','nginx')
def port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0))
        return sock.getsockname()[1]
def test(mode):
    with tempfile.TemporaryDirectory() as tmp:
        d=Path(tmp)
        web=d/'web'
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
for mode in ('bt','native'):test(mode)
