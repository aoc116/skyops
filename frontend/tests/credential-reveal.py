"""Run after npm run build with Python Playwright and Chromium. No real network."""
from pathlib import Path
from shutil import which
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect

root = Path(__file__).resolve().parents[1] / 'dist'
user = dict(id=1, username='demo', is_superuser=True, permissions=[], roles=[],
            secondary_password_configured=False)
rows = [dict(id=i, name=f'test-{i}', username='demo', status=1, credential_type=kind,
             secret_configured=True, created_at='2026-01-01T12:00:00Z')
        for i, kind in enumerate(['ssh_password', 'ssh_private_key'], 1)]
secrets = ['test-only-demo-value', 'private-key-test\nline-two\n']
errors = []

def handle(route):
    req = route.request
    path = urlparse(req.url).path
    if not path.startswith('/api/v1/'):
        file = (root / path.lstrip('/')).resolve() if path.startswith('/static/') else root/'index.html'
        if root not in file.parents:
            return route.abort()
        return route.fulfill(path=file)
    path = path[7:]
    if path == '/auth/login':
        data = dict(access_token='mock',refresh_token='mock',user=user)
    elif path == '/auth/me':
        data = user
    elif path == '/auth/secondary-password':
        assert req.method == 'PUT'
        assert req.post_data_json == dict(current_login_password='example-login-25',new_secondary_password='second-25')
        user['secondary_password_configured'] = True
        data = dict(secondary_password_configured=True)
    elif path == '/credentials':
        data = dict(items=rows,pagination=dict(page=1,page_size=100,total=2))
    elif path.endswith('/reveal'):
        assert req.method == 'POST'
        if req.post_data_json != dict(secondary_password='second-25'):
            return route.fulfill(status=403,json=dict(code=403,message='二级操作密码错误',data=None))
        index = int(path.split('/')[2])-1
        data = dict(rows[index], secret=secrets[index])
    else:
        errors.append(path)
        return route.abort()
    return route.fulfill(json=dict(code=0,message='ok',data=data))

with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=which('chromium') or which('google-chrome'))
    p = browser.new_page(viewport=dict(width=1600,height=1000))
    p.set_default_timeout(8000)
    p.route('**/*',handle)
    p.on('pageerror',lambda err: errors.append(str(err)))
    p.add_init_script("Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.testCopy=text}}})")
    p.clock.install()
    p.goto('https://skyops.test/credentials')
    p.get_by_placeholder('请输入用户名').fill('demo')
    p.get_by_placeholder('请输入登录密码').fill('example-login-25')
    p.locator('.login-button').click()
    def click(name):
        p.get_by_role('button',name=name,exact=True).click()
    view = p.get_by_role('button',name='查看',exact=True)
    view.first.click()
    click('去设置二级操作密码')
    fields = p.locator('.el-dialog:visible input[type=password]')
    for i,v in enumerate(['example-login-25','second-25','second-25']):
        fields.nth(i).fill(v)
    click('保存')
    def verify(v):
        p.get_by_placeholder('请输入二级操作密码').fill(v)
        click('验证并查看')
    verify('wrong-25')
    expect(p.get_by_text('二级操作密码错误')).to_be_visible()
    verify('second-25')
    expect(p.locator('input.plain')).to_have_value(secrets[0])
    click('一键复制')
    assert p.evaluate('window.testCopy') == secrets[0]
    click('隐藏并关闭')
    expect(p.locator('.plain')).to_have_count(0)
    view.last.click()
    verify('second-25')
    expect(p.locator('pre.plain')).to_be_visible()
    assert p.locator('pre.plain').text_content()==secrets[1]
    p.clock.fast_forward(61000)
    expect(p.locator('.plain')).to_have_count(0)
    assert not errors,errors
    browser.close()
    print('PASS: setup, 403, reveal, close, multiline, auto-hide')
