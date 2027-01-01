"""Run from frontend after npm run build. Requires Python Playwright and Chromium.
All requests are intercepted locally. Uses only synthetic data.
"""
from pathlib import Path
from urllib.parse import urlparse,parse_qs
from shutil import which
from playwright.sync_api import sync_playwright,expect

root = Path(__file__).resolve().parents[1] / 'dist'
rows = [dict(id=i,name=f'vault-{i}',username='root',status=1,credential_type='ssh_password',
             secret_configured=True,created_at='2026-01-01T12:00:00Z') for i in range(1,102)]
rows[-1]['asset_id']=7
rows[0]['asset_id']=9
rows[1]['status']=0
asset = dict(id=7,name='test-server',host='192.0.2.7',code='test',type='server',provider='ssh',
             port=22,metadata={},tags=[],status=1)
writes=[]
errors=[]

def handle(route):
    req=route.request
    url=urlparse(req.url)
    if not url.path.startswith('/api/v1/'):
        if url.path.startswith('/static/'):
            file = (root / url.path.lstrip('/')).resolve()
            if root not in file.parents:
                return route.abort()
            return route.fulfill(path=file)
        return route.fulfill(path=root/'index.html',content_type='text/html')
    path=url.path[7:]
    data={}
    if path=='/auth/login':
        data=dict(access_token='mock',refresh_token='mock',user=dict(id=1,username='demo',is_superuser=True,permissions=[],roles=[]))
    elif path=='/assets':
        data=dict(items=[asset],pagination=dict(page=1,page_size=20,total=1))
    elif path=='/asset-groups':
        data=dict(groups=[],total_count=1,ungrouped_count=1)
    elif path=='/credentials' and req.method=='GET':
        q=parse_qs(url.query)
        page=int(q['page'][0])
        size=int(q['page_size'][0])
        data=dict(items=rows[(page-1)*size:page*size],pagination=dict(page=page,page_size=size,total=len(rows)))
    elif path=='/assets/7/credentials' or path.startswith('/credentials'):
        body=None if req.method=='DELETE' else req.post_data_json
        writes.append((req.method,path,body))
        if path=='/assets/7/credentials':
            asset.update(body)
            data=dict(bound=True,**body)
        elif req.method=='DELETE':
            data=dict(deleted=True)
        else:
            data=rows[-1]
    return route.fulfill(json=dict(code=0,message='ok',data=data))

with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=which('chromium') or which('google-chrome'))
    p=browser.new_page(viewport={'width':1680,'height':1000})
    p.set_default_timeout(6000)
    p.route('**/*',handle)
    p.on('pageerror',lambda err: errors.append(str(err)))
    p.goto('http://skyops.test/assets')
    p.get_by_placeholder('请输入用户名').fill('demo')
    p.get_by_placeholder('请输入登录密码').fill('demo-only-123')
    p.locator('.login-button').click()
    def bind_dialog():
        p.get_by_text('更多',exact=True).first.click()
        p.get_by_text('绑定凭证',exact=True).first.click()
    bind_dialog()
    select=p.locator('.el-dialog:visible .el-select')
    select.click()
    p.locator('.el-dialog:visible .el-select input').fill('vault-101')
    p.get_by_text('vault-101（ssh_password / root）',exact=True).click()
    p.get_by_role('button',name='确认绑定').click()
    expect(p.get_by_text('凭证绑定成功')).to_be_visible()
    assert writes[-1]==('PUT','/assets/7/credentials',{'credential_id':101})
    p.locator('.el-menu-item').filter(has_text='凭证保险库').first.click()
    search=p.get_by_placeholder('搜索凭证名称或用户名')
    search.fill('vault-101')
    expect(p.get_by_text('共 1 项')).to_be_visible()
    p.get_by_role('button',name='编辑',exact=True).first.click()
    p.get_by_role('button',name='保存凭证').click()
    expect(p.locator('.el-form-item__error')).to_be_visible()
    assert len(writes)==1
    p.locator('.el-dialog:visible input[type=password]').fill('test-only')
    p.get_by_role('button',name='保存凭证').click()
    expect(p.get_by_text('凭证更新成功')).to_be_visible()
    assert writes[-1]==('PUT','/credentials/101',dict(name='vault-101',username='root',asset_id=7,credential_type='ssh_password',secret='test-only'))
    p.get_by_role('button',name='添加凭证').click()
    p.get_by_placeholder('例如：美国服务器 SSH 凭证').fill('new')
    p.locator('.el-dialog:visible input[type=password]').fill('fake')
    p.get_by_role('button',name='保存凭证').click()
    expect(p.get_by_text('凭证创建成功')).to_be_visible()
    assert writes[-1]==('POST','/credentials',dict(name='new',username='',asset_id=None,credential_type='ssh_password',secret='fake'))
    p.get_by_role('button',name='删除',exact=True).first.click()
    p.get_by_role('button',name='确认删除').click()
    expect(p.get_by_text('凭证已删除')).to_be_visible()
    assert writes[-1]==('DELETE','/credentials/101',None)
    rows.clear()
    asset['credential_id']=None
    p.locator('.el-menu-item').filter(has_text='资产管理').first.click()
    bind_dialog()
    expect(p.get_by_text('暂无可见凭证',exact=True)).to_be_visible()
    p.get_by_role('button',name='前往凭证保险库').click()
    expect(p).to_have_url('http://skyops.test/credentials')
    assert not errors,errors
    print('PASS Chromium: 101st credential, binding, search, empty secret, edit, create, delete, empty state')
    browser.close()
