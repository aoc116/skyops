#!/usr/bin/env python3
"""Compute a reviewable patch from the actual checkout, including deployment files."""
import argparse, difflib, json, os, re, stat, tempfile
from pathlib import Path
import yaml
KIT=Path(__file__).resolve().parents[1]
OLD="xiagaoxiagmu"
MOD="github.com/aoc116/"+OLD+"/backend"
ROOT="/www/wwwroot/skyops"
def fail(msg): raise SystemExit(msg)
def checked(root,name):
    path=root/name
    if path.resolve()!=path or (path.exists() and not path.is_file()):
        fail("拒绝符号链接或特殊文件 "+name)
    return path
def replace_brand(s, lower=False):
    # Keep repository references, including Go imports.
    def convert(m):
        v=m[0]
        if '/' in v: return v
        return "skyops" if lower and v.lower()==OLD else "SkyOps"
    return re.sub(r'(?i)(?:github\.com[/:]aoc116/xiagaoxiagmu|aoc116/xiagaoxiagmu|xiagaoxiagmu|综合管理平台|服务器管理(?:平台|系统)?)',convert,s)
def config(s):
    # Replace specific scalar ranges, preserving comments and all other YAML nodes.
    doc=yaml.compose(s,Loader=yaml.SafeLoader)
    if not isinstance(doc,yaml.MappingNode): fail("无效的 YAML")
    def pairs(n): return {k.value:v for k,v in n.value}
    top=pairs(doc)
    fields=[]
    for key,keys in [('app',('name',)),('database',('user','username')),('database',('name','dbname','database','db_name'))]:
        if key not in top or not isinstance(top[key],yaml.MappingNode): fail("缺少 YAML 节 "+key)
        values=pairs(top[key])
        nodes=[values[k] for k in keys if k in values]
        if not nodes: fail("无法识别 YAML 字段 "+key+"."+str(keys))
        for n in nodes:
            if not isinstance(n,yaml.ScalarNode): fail("数据库字段必须为标量")
            fields.append((n.start_mark.index,n.end_mark.index,'skyops'))
    for i,j,val in sorted(set(fields),reverse=True): s=s[:i]+val+s[j:]
    s=re.sub(r'(?im)^([ \t]*(?:totp_issuer|mfa_issuer)[ \t]*:[ \t]*)[^#\n]+',lambda m:m[1]+'SkyOps'+(' ' if s[m.end():].startswith('#') else ''),s)
    def walk(node,parents):
        if not isinstance(node,yaml.MappingNode):return
        for k,v in node.value:
            path=parents+[k.value.lower()]
            if k.value=='issuer' and any(item in ('totp','mfa','otp') for item in parents) and isinstance(v,yaml.ScalarNode):
                spans.append((v.start_mark.index,v.end_mark.index))
            elif isinstance(v,yaml.MappingNode):walk(v,path)
    spans=[]
    walk(yaml.compose(s,Loader=yaml.SafeLoader),[])
    for i,j in sorted(set(spans),reverse=True):s=s[:i]+'SkyOps'+s[j:]
    s=s.replace('/var/lib/'+OLD,ROOT+'/data').replace('/etc/'+OLD,'/etc/skyops').replace('/opt/'+OLD,ROOT)
    s=''.join(replace_brand(line,True) if line.lstrip().startswith('#') else line for line in s.splitlines(True))
    yaml.safe_load(s)
    return s
def plan(root):
    changes={}
    def put(n,s,mode=None):
        p=checked(root,n)
        if not p.exists() or p.read_text()!=s or (mode and stat.S_IMODE(p.stat().st_mode)!=mode):
            changes[n]=(s,mode)
    def read(n): return checked(root,n).read_text()
    mod=read('backend/go.mod')
    if not re.search(r'(?m)^module\s+'+re.escape(MOD)+r'\s*$',mod) or not re.search(r'(?m)^go\s+1\.26\.0\s*$',mod):
        fail("请使用指定的 Go 1.26.0 main 源码")
    for n in ['frontend/package.json','frontend/package-lock.json','frontend/npm-shrinkwrap.json']:
        if n!='frontend/package.json' and not checked(root,n).exists(): continue
        obj=json.loads(read(n))
        obj['name']='skyops-frontend'
        if '' in obj.get('packages',{}): obj['packages']['']['name']='skyops-frontend'
        if 'description' in obj: obj['description']=replace_brand(obj['description'])
        put(n,json.dumps(obj,ensure_ascii=False,indent=2)+'\n')
    n='frontend/index.html'
    s,count=re.subn('(?is)<title[^>]*>.*?</title>','<title>SkyOps</title>',read(n))
    if count!=1: fail("请检查 index.html 标题")
    put(n,replace_brand(s))
    n='backend/configs/config.example.yaml'
    put(n,config(read(n)))
    found=set()
    for d in ['frontend/src','frontend/public','backend/internal','backend/cmd','backend/pkg']:
        if (root/d).resolve()!=root/d: fail("源目录不能为链接")
        for p in (root/d).rglob('*'):
            if p.is_symlink(): fail("请检查源码链接 "+str(p))
            if not p.is_file() or 'node_modules' in p.parts: continue
            n=p.relative_to(root).as_posix()
            if n.startswith('frontend/') and p.suffix in {'.vue','.ts','.tsx','.html','.css','.js','.json','.webmanifest','.svg'}:
                if p.name in ('LoginView.vue','MainLayout.vue'): found.add(p.name)
                s=read(n)
                put(n,replace_brand(s))
            elif p.suffix=='.go':
                # Limit changes to literals that identify the application. Never edit
                # imports, migrations, persisted encryption contexts or key derivation.
                s=read(n)
                def line_edit(line):
                    if 'github.com/aoc116/' in line or 'jwt' in n.lower() or 'jwt' in line.lower(): return line
                    if re.search(r'(?i)(aad|encrypt|decrypt|keyversion|associateddata|hkdf|ciphertext|migration|cookie|salt)',line): return line
                    # Preserve persisted TOTP/credential AAD and remote hardening paths.
                    if re.search(r'(?i)(:totp:|:credential:|xiagaoxiagmu-hardening|xiagaoxiagmu-ssh-firewall|Xiagaoxiagmu)', line):
                        return line
                    line=line.replace('综合管理平台','SkyOps').replace('服务器管理平台','SkyOps').replace('服务器管理','SkyOps')
                    if re.search(r'(?i)(totp|otpauth|appname|app\.name|displayname|productname|mfa)',line) or ('issuer' in line.lower() and any(x in n.lower() for x in ('totp','mfa','otp'))):
                        return replace_brand(line)
                    if re.search(r'(?i)db_name|db_user|database_name|database_user|/opt/|/var/lib/|/etc/|\b(user|username|dbname|name)\s*:',line):
                        return replace_brand(line.replace('/opt/'+OLD,ROOT).replace('/var/lib/'+OLD,ROOT+'/data').replace('/etc/'+OLD,'/etc/skyops'),True)
                    return line
                put(n,''.join(line_edit(v) for v in s.splitlines(True)))
    for n in ('deploy/native/install-guacd.sh','deploy/native/guacd.service','deploy/native/README.md'):
        if checked(root,n).is_file():
            s=read(n)
            for a,b in [('/opt/'+OLD,ROOT),('/etc/'+OLD,'/etc/skyops'),('/var/lib/'+OLD,ROOT+'/data'),('/var/www/'+OLD,ROOT+'/current/frontend')]:s=s.replace(a,b)
            if n.endswith('README.md'):
                note='> SkyOps 当前部署请参阅 [原生部署](SKYOPS.md) 和 [宝塔部署](../bt/README.md)。以下保留历史说明与 guacd 运维参考。'
                if not s.startswith(note): s=note+'\n\n'+s
            put(n,replace_brand(s,True))
    if len(found)!=2: fail('没有找到 LoginView.vue 和 MainLayout.vue')
    for n in ['README.md','.env.example','Makefile']:
        if not checked(root,n).is_file(): continue
        s=read(n)
        for a,b in [('/opt/'+OLD,ROOT),('/etc/'+OLD,'/etc/skyops'),('/var/lib/'+OLD,ROOT+'/data'),('/var/www/'+OLD,ROOT+'/current/frontend')]: s=s.replace(a,b)
        if n=='.env.example':
            s=''.join(line if re.match('(?i)^(JWT_|MASTER_KEY|.*AAD|.*SALT)',line) else replace_brand(line,True) for line in s.splitlines(True))
        else: s=replace_brand(s,True)
        put(n,s)
    for p in sorted((KIT/'deploy').rglob('*')):
        if p.is_file() and '__pycache__' not in p.parts and p.suffix!='.pyc': put(p.relative_to(KIT).as_posix(),p.read_text(),0o755 if p.suffix in {'.sh','.py'} else 0o644)
    for f in [OLD+'-backend.service','nginx-'+OLD+'.conf']:
        n='deploy/native/'+f
        if checked(root,n).exists(): changes[n]=(None,None)
    return changes
def apply(root,changes):
    for n,(s,mode) in changes.items():
        p=checked(root,n)
        if s is None: p.unlink(); continue
        p.parent.mkdir(parents=True,exist_ok=True)
        m=mode or (stat.S_IMODE(p.stat().st_mode) if p.exists() else 0o644)
        with tempfile.NamedTemporaryFile('w',dir=p.parent,delete=False,encoding='utf8') as f:
            f.write(s)
        os.chmod(f.name,m)
        os.replace(f.name,p)
def main():
    a=argparse.ArgumentParser()
    a.add_argument('repo',type=Path)
    opts=a.add_mutually_exclusive_group()
    opts.add_argument('--apply',action='store_true')
    opts.add_argument('--check',action='store_true')
    args=a.parse_args()
    root=args.repo.resolve()
    changes=plan(root)
    if args.apply: apply(root,changes)
    for n,(s,m) in changes.items():
        print(('删除 ' if s is None else '更新 ')+n)
        if not args.apply and not args.check:
            p=root/n
            print(''.join(difflib.unified_diff(p.read_text().splitlines(True) if p.exists() else [],
                (s or '').splitlines(True),fromfile='a/'+n,tofile='b/'+n)),end='')
    if args.check and changes: fail('存在未应用的更改')
    if args.apply or args.check:
        for d in ('backend/internal','backend/cmd','backend/pkg','frontend/src','deploy'):
            for p in (root/d).rglob('*'):
                if p.is_symlink() or not p.is_file() or p.suffix not in ('.go','.ts','.vue','.sh','.service','.conf','.js','.md'):continue
                for i,line in enumerate(p.read_text().splitlines(),1):
                    if re.search('(?i)xiagaoxiagmu|综合管理平台|服务器管理',line.replace('aoc116/'+OLD,'')):
                        print('人工复核 '+str(p.relative_to(root))+'#'+str(i))
if __name__=='__main__':main()
