#!/usr/bin/env python3
"""SkyOps environment management. Never source backend.env as shell code."""
import base64, getpass, grp, os, pwd, re, secrets, stat, sys
from pathlib import Path
from urllib.parse import quote
import yaml
ROOT=Path('/www/wwwroot/skyops')
ENV=Path('/etc/skyops/backend.env')
DATA=ROOT/'data'
CFG=DATA/'configs/config.yaml'
def stop(s): raise SystemExit(s)
def keybytes(s):
    try:
        prefix,body=s.split(':',1)
        if prefix=='hex' and re.fullmatch('[0-9a-fA-F]+',body):return bytes.fromhex(body)
        if prefix=='base64':return base64.b64decode(body,validate=True)
    except (ValueError,TypeError):pass
    return b''
def validate(d):
    if len(keybytes(d.get('MASTER_KEY','')))!=32 or len(keybytes(d.get('JWT_SECRET','')))<32:
        stop('密钥格式错误，已停止。请恢复原始带前缀密钥，禁止自动轮换。')
    required={'SSH_HOST_KEY_POLICY':'tofu','TRUSTED_PROXIES':'127.0.0.1,::1',
              'SSH_KNOWN_HOSTS':str(DATA/'known_hosts'),'SERVER_HOST':'127.0.0.1','SERVER_PORT':'8080'}
    for k,v in required.items():
        if d.get(k)!=v:stop('环境配置需要复核 '+k)
    for k in ('DB_HOST','DB_PORT','DB_USER','DB_NAME','DB_PASSWORD','DATABASE_URL','DB_SSLMODE'):
        if not d.get(k):stop('缺少 '+k)
    if not d['DB_PORT'].isdigit() or not 1<=int(d['DB_PORT'])<=65535:stop('数据库端口无效')
    if d['DB_HOST'] not in ('127.0.0.1','localhost','::1') and d['DB_SSLMODE']!='verify-full':stop('远程数据库需要 verify-full')
    for k in ('DB_AUTO_MIGRATE','DATABASE_AUTO_MIGRATE','AUTO_MIGRATE'):
        if d.get(k)!='false':stop('需禁用服务启动自动迁移 '+k)
def encode(v):
    if any(ord(c)<32 or ord(c)==127 for c in v):stop('不允许控制字符')
    return '"'+v.replace('\\','\\\\').replace('"','\\"')+'"'
def load(path=ENV,legacy=False):
    s=path.lstat()
    if not stat.S_ISREG(s.st_mode) or s.st_uid or s.st_gid or stat.S_IMODE(s.st_mode)!=0o600 or s.st_nlink!=1:
        stop('backend.env 必须是 root:root 0600 的独立普通文件')
    d={}
    for line in path.read_text().splitlines():
        if not line or line.startswith('#'):continue
        k,sep,v=line.partition('=')
        if not sep or not re.fullmatch('[A-Z_][A-Z0-9_]*',k) or k in d:stop('环境文件字段错误')
        if v.startswith('"') and v.endswith('"'):
            v=re.sub(r'\\(["\\])',r'\1',v[1:-1])
        elif not re.fullmatch(r"[a-zA-Z0-9_./,:=+@%?&-]*",v):stop('复杂环境值请使用双引号 '+k)
        d[k]=v
    if not legacy:validate(d)
    return d
def import_old():
    if ENV.exists() or ENV.is_symlink():stop('已有 SkyOps 环境，拒绝覆盖')
    if (ROOT/'current').is_symlink():stop('拒绝修改已发布实例')
    old=Path('/etc/xiagaoxiagmu/backend.env')
    d=load(old,True)
    known=Path(d.get('SSH_KNOWN_HOSTS','/var/lib/xiagaoxiagmu/known_hosts'))
    if not known.is_absolute() or known.resolve()!=known or not known.is_file():stop('请先检查旧 known_hosts')
    d.update(APP_NAME='skyops',SSH_KNOWN_HOSTS=str(DATA/'known_hosts'),CONFIG_FILE=str(CFG),CONFIG_PATH=str(CFG),
        MIGRATION_DIR=str(ROOT/'current/migrations'),JWT_ISSUER=d.get('JWT_ISSUER') or 'xiagaoxiagmu',
        TRUSTED_PROXIES='127.0.0.1,::1',SSH_HOST_KEY_POLICY='tofu',SERVER_HOST='127.0.0.1',SERVER_PORT='8080',
        DB_AUTO_MIGRATE='false',DATABASE_AUTO_MIGRATE='false',AUTO_MIGRATE='false')
    validate(d)
    dst=DATA/'known_hosts'
    if dst.is_symlink() or (dst.exists() and dst.read_bytes()!=known.read_bytes()):stop('known_hosts 冲突，请人工复核')
    if not dst.exists():
        with dst.open('xb') as f:f.write(known.read_bytes())
    body=''.join(k+'='+encode(v)+'\n' for k,v in d.items())
    with ENV.open('x') as f:
        os.fchmod(f.fileno(),0o600)
        f.write(body)
    load()
def create(mode):
    if ENV.exists() or ENV.is_symlink():return load()
    if Path('/etc/xiagaoxiagmu/backend.env').exists():
        stop('发现旧版环境文件，请先迁移原密钥及 known_hosts')
    if (ROOT/'current').is_symlink() or CFG.exists() or any((ROOT/'releases').iterdir()):
        stop('检测到旧实例但缺失密钥，拒绝生成新密钥')
    def ask(title,default):return input(title+' ['+default+'] ').strip() or default
    h,u,n,p='127.0.0.1','skyops','skyops','5432'
    if mode=='bt':
        h=ask('PostgreSQL 主机',h)
        p=ask('端口',p)
        u=ask('用户名',u)
        n=ask('数据库',n)
        password=getpass.getpass('现有数据库密码 ')
    else:password=secrets.token_hex(32)
    if not re.fullmatch(r'[a-zA-Z0-9._-]+|::1',h) or not re.fullmatch('[A-Za-z0-9_-]+',u) or not re.fullmatch('[A-Za-z0-9_-]+',n):
        stop('数据库标识或主机无效')
    ssl='disable' if h in ('127.0.0.1','localhost','::1') else 'verify-full'
    host='[::1]' if h=='::1' else h
    d={'MASTER_KEY':'base64:'+base64.b64encode(secrets.token_bytes(32)).decode(),
       'JWT_SECRET':'hex:'+secrets.token_hex(64),'SSH_HOST_KEY_POLICY':'tofu',
       'SSH_KNOWN_HOSTS':str(DATA/'known_hosts'),'TRUSTED_PROXIES':'127.0.0.1,::1',
       'SERVER_HOST':'127.0.0.1','SERVER_PORT':'8080','GIN_MODE':'release','APP_NAME':'skyops',
       'APP_ENV':'production','APP_ENVIRONMENT':'production','AUTO_MIGRATE':'false',
       'CONFIG_PATH':str(CFG),'CONFIG_FILE':str(CFG),
       'MIGRATION_DIR':str(ROOT/'current/migrations'),'JWT_ISSUER':'xiagaoxiagmu',
       'DATABASE_URL':'postgres://'+u+':'+quote(password,safe='')+'@'+host+':'+p+'/'+n+'?sslmode='+ssl}
    for prefix in ['DB_','DATABASE_']:
        for k,v in dict(HOST=h,PORT=p,USER=u,USERNAME=u,NAME=n,PASSWORD=password,SSLMODE=ssl,AUTO_MIGRATE='false').items():
            d[prefix+k]=v
    validate(d)
    body=''.join(k+'='+encode(v)+'\n' for k,v in d.items())
    with ENV.open('x') as f:
        os.fchmod(f.fileno(),0o600)
        f.write(body)
    return load()
def config(d):
    if CFG.is_symlink():stop('拒绝配置链接')
    if CFG.exists():return
    conf=yaml.safe_load((ROOT/'src/backend/configs/config.example.yaml').read_text())
    app=conf.setdefault('app',{})
    app.update(name='skyops',environment='production')
    migration=conf.setdefault('migration',{})
    migration['directory']=str(ROOT/'current/migrations')
    server=conf.setdefault('server',{})
    server.update(host='127.0.0.1',port=8080)
    if 'address' in server:server['address']='127.0.0.1:8080'
    db=conf.setdefault('database',{})
    db.update(host=d['DB_HOST'],port=int(d['DB_PORT']),auto_migrate=False)
    for k in ('username','user','name','database','db_name','dbname','sslmode','ssl_mode','migrations_dir','password','url','dsn','database_url'):
        if k not in db:continue
        if k in ('username','user'):db[k]=d['DB_USER']
        elif k in ('name','database','dbname','db_name'):db[k]=d['DB_NAME']
        elif k.startswith('ssl'):db[k]=d['DB_SSLMODE']
        elif k=='migrations_dir':db[k]=str(ROOT/'current/migrations')
        else:db[k]=''
    for section in (conf,conf.get('security',{}),conf.get('jwt',{})):
        for k in ('master_key','jwt_secret','secret'):
            if k in section:section[k]=''
    with CFG.open('x') as f:
        os.fchown(f.fileno(),0,grp.getgrnam('skyops').gr_gid)
        os.fchmod(f.fileno(),0o640)
        yaml.safe_dump(conf,f,allow_unicode=True,sort_keys=False)
def main():
    if os.geteuid()!=0:stop('需要 root')
    os.umask(0o077)
    op=sys.argv[1]
    if op=='import-old':import_old();return
    if op=='init':
        config(create(sys.argv[2]));return
    d=load()
    if op=='check':return
    if op=='provision':
        if (d['DB_USER'],d['DB_NAME'],d['DB_HOST'],d['DB_PORT'])!=('skyops','skyops','127.0.0.1','5432') or not re.fullmatch('[a-f0-9]{64}',d['DB_PASSWORD']):
            stop('只允许全新原生默认库自动建库')
        # Only the caller piping to local psql can invoke this subcommand.
        if sys.stdout.isatty():stop('不能向终端输出建库语句')
        print("SET password_encryption='scram-sha-256';")
        print("CREATE ROLE skyops LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '"+d['DB_PASSWORD']+"';")
        print("CREATE DATABASE skyops OWNER skyops;")
        return
    if op=='dump':
        env={'PATH':os.environ['PATH'],'PGPASSWORD':d['DB_PASSWORD'],'PGSSLMODE':d['DB_SSLMODE']}
        os.execvpe('pg_dump',['pg_dump','-Fc','--no-owner','--no-privileges','-w','-h',d['DB_HOST'],'-p',d['DB_PORT'],'-U',d['DB_USER'],'-d',d['DB_NAME']],env)
    if op not in ('admin','rewrap'):stop('无效操作')
    rel=Path(sys.argv[2]).resolve(strict=True)
    if rel.parent!=ROOT/'releases':stop('无效发布目录')
    exe=rel/('initadmin' if op=='admin' else 'rewrap')
    if exe.is_symlink() or exe.stat().st_uid!=0 or exe.stat().st_mode&0o022:stop('拒绝不可信程序')
    account=pwd.getpwnam('skyops')
    os.chdir(DATA)
    os.setgroups([])
    os.setgid(account.pw_gid)
    os.setuid(account.pw_uid)
    os.execve(exe,[str(exe)]+sys.argv[3:],dict(d,HOME=str(DATA),PATH='/usr/bin:/bin'))
if __name__=='__main__': main()
