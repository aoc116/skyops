#!/usr/bin/env python3
import subprocess, sys, tempfile, json, runpy, os
from pathlib import Path
import yaml
sys.dont_write_bytecode=True
kit=Path(__file__).resolve().parents[1]
def run(*args):subprocess.run(args,check=True,stdout=subprocess.DEVNULL)
def contents(n):return (kit/n).read_text()
def write(n,s):
    p=root/n
    p.parent.mkdir(parents=True,exist_ok=True)
    p.write_text(s)
for f in kit.rglob('*.sh'):run('bash','-n',str(f))
for mode in ['native','bt']:
    service=contents('deploy/'+mode+'/skyops-backend.service')
    for term in ('User=skyops','ProtectSystem=strict','ProtectHome=true','ExecStart=/www/wwwroot/skyops/current/server','ReadWritePaths=/www/wwwroot/skyops/data','EnvironmentFile=/etc/skyops/backend.env'):
        assert term in service
    assert 'postgresql.service' not in service
    conf=contents('deploy/'+mode+'/nginx-skyops'+('-bt' if mode=='bt' else '')+'.conf')
    for term in ('Strict-Transport-Security','Content-Security-Policy','root /www/wwwroot/skyops/current/frontend;','client_max_body_size 110m;', 'location ^~ /ws/','access_log off;'):
        assert term in conf
    assert conf.count('proxy_set_header Host $http_host;') == 2, mode
    assert '$proxy_add_x_forwarded_for' not in conf and conf.count('X-Forwarded-For $remote_addr;')==3
    assert conf.count('{')==conf.count('}')
with tempfile.TemporaryDirectory() as tmp:
    root=Path(tmp)/'repo'
    mod='module github.com/aoc116/xiagaoxiagmu/backend\n\ngo 1.26.0\n'
    write('backend/go.mod',mod)
    write('backend/internal/mfa/totp.go','package mfa\nconst issuer = "综合管理平台"\nconst aad = "xiagaoxiagmu"\n')
    write('backend/internal/security/jwt.go','package security\nconst issuer = "xiagaoxiagmu"\n')
    write('backend/configs/config.example.yaml','app:\n  name: old\ndatabase:\n  user: foo\n  name: foo\nsecurity:\n  ssh_host_key_policy: tofu\n  totp:\n    issuer: Old\n  jwt:\n    issuer: unchanged\n')
    write('frontend/index.html','<title>综合管理平台</title><script type="module" src="/src/main.ts"></script>')
    write('frontend/package.json','{"name":"old","scripts":{"build":"vue-tsc --noEmit && vite build"}}')
    write('frontend/package-lock.json','{"name":"old","packages":{"":{"name":"old"},"node_modules/ui":{"version":"1"}}}')
    write('frontend/src/views/LoginView.vue','<h1>服务器管理</h1>')
    write('frontend/src/layouts/MainLayout.vue','<strong>xiagaoxiagmu</strong>')
    write('deploy/native/README.md','综合管理平台')
    write('deploy/native/xiagaoxiagmu-backend.service','old')
    run('git','-C',str(root),'init','-q')
    run('git','-C',str(root),'add','.')
    run('git','-C',str(root),'-c','user.name=test','-c','user.email=test@localhost','commit','-qm','test')
    run('bash',str(kit/'tools/export-skyops.sh'),str(root),tmp+'/out')
    run('git','-C',str(root),'apply',tmp+'/out/skyops-main.patch')
    run(sys.executable,str(kit/'tools/apply-skyops.py'),str(root),'--check')
    assert (root/'backend/go.mod').read_text()==mod
    assert 'const issuer = "SkyOps"' in (root/'backend/internal/mfa/totp.go').read_text()
    assert 'const aad = "xiagaoxiagmu"' in (root/'backend/internal/mfa/totp.go').read_text()
    assert 'xiagaoxiagmu' in (root/'backend/internal/security/jwt.go').read_text()
    assert yaml.safe_load((root/'backend/configs/config.example.yaml').read_text())['database']==dict(user='skyops',name='skyops')
    security=yaml.safe_load((root/'backend/configs/config.example.yaml').read_text())['security']
    assert security['totp']['issuer']=='SkyOps' and security['jwt']['issuer']=='unchanged'
    assert json.loads((root/'frontend/package-lock.json').read_text())['packages']['']['name']=='skyops-frontend'
    assert (root/'frontend/src/views/LoginView.vue').read_text()=='<h1>SkyOps</h1>'
    assert (root/'frontend/src/layouts/MainLayout.vue').read_text()=='<strong>SkyOps</strong>'
    assert not (root/'deploy/native/xiagaoxiagmu-backend.service').exists()
    release=Path(tmp)/'releases'
    for n in ['old','new']:
        p=release/n
        (p/'frontend').mkdir(parents=True)
        (p/'frontend/index.html').write_text(n)
        (p/'server').touch(mode=0o755)
    run('bash','-c','source "$1"; APP=$2; RELS=$APP/releases; CURRENT=$APP/current; activate "$RELS/old"; activate "$RELS/new"; test "$(cat "$CURRENT/frontend/index.html")" = new; activate "$RELS/old"; test "$(cat "$CURRENT/frontend/index.html")" = old', 'test',str(kit/'deploy/native/master-common.sh'),tmp)
    runtime=runpy.run_path(str(kit/'deploy/native/runtime.py'))
    assert len(runtime['keybytes']('hex:'+'ab'*32))==32
    assert runtime['keybytes']('ab'*32)==b''
    from unittest.mock import patch
    import types
    g=runtime['create'].__globals__
    g['ROOT']=root
    write('src/backend/configs/config.example.yaml',(root/'backend/configs/config.example.yaml').read_text())
    g['ENV']=root/'env-test'
    g['DATA']=root/'data'
    g['CFG']=root/'data/configs/config.yaml'
    g['load'].__defaults__=(g['ENV'],False)
    (root/'releases').mkdir()
    (root/'data/configs').mkdir(parents=True)
    real_stat=Path.lstat
    def stat_for_test(p):
        info=real_stat(p)
        if p!=g['ENV']:return info
        return types.SimpleNamespace(st_mode=info.st_mode,st_nlink=info.st_nlink,st_uid=0,st_gid=0)
    with patch.object(Path,'lstat',stat_for_test),patch('builtins.input',return_value=''),patch('getpass.getpass',return_value='a #$%@"\\ab'):
        values=runtime['create']('bt')
        assert values['DB_PASSWORD']=='a #$%@"\\ab'
        assert values['MASTER_KEY'].startswith('base64:') and values['JWT_SECRET'].startswith('hex:')
        assert runtime['create']('bt')==values
        assert values['SSH_HOST_KEY_POLICY']=='tofu'
        assert values['TRUSTED_PROXIES']=='127.0.0.1,::1'
        assert values['DB_AUTO_MIGRATE']=='false'
        assert g['ENV'].stat().st_mode&0o777==0o600
        with patch('os.fchown'),patch('grp.getgrnam',return_value=types.SimpleNamespace(gr_gid=1)):
            runtime['config'](values)
            assert values['MASTER_KEY'] not in g['CFG'].read_text()
            assert values['DB_PASSWORD'] not in g['CFG'].read_text()
    run('bash','-c','source "$1"; APP=$2; RELS=$APP/releases; CURRENT=$APP/current; STAGE=; UNITFILE="$APP/fake-unit"; SNAP=$APP; OLD=$RELS/old; ROLLBACK=1; systemctl(){ return 0; }; health(){ return 0; }; activate "$RELS/new"; (trap finish EXIT; exit 2) || test "$?" = 2; test "$(cat "$CURRENT/frontend/index.html")" = old','test',str(kit/'deploy/native/master-common.sh'),tmp)
print("PASS: branding, Git patch, idempotency, config, env keys, Nginx invariants, shell syntax, service properties, atomic switch and simulated failure rollback")
