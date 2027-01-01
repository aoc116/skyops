"""Optional Chromium test on a local production build with mocked API responses."""
import os, threading, json, shutil
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from playwright.sync_api import sync_playwright, expect
dist=Path(__file__).resolve().parents[1]/'frontend/dist'
class Handler(SimpleHTTPRequestHandler):
    def __init__(self,*args,**kw):super().__init__(*args,directory=str(dist),**kw)
    def log_message(self,*args):pass
    def do_GET(self):
        if not self.path.startswith('/static/'):self.path='/index.html'
        super().do_GET()
server=ThreadingHTTPServer(('127.0.0.1',0),Handler)
threading.Thread(target=server.serve_forever,daemon=True).start()
saved=[]
row=dict(id=1,name='Demo',code='demo',type='server',provider='',host='192.0.2.1',port=22022,metadata={},tags=[],status=1,last_health_status='unknown')
def api(route):
    req=route.request
    path=req.url.split('?')[0]
    data={}
    if path.endswith('/auth/login'):
        data=dict(access_token='test',refresh_token='test',user=dict(id=1,username='test',roles=[],permissions=[],is_superuser=True))
    elif path.endswith('/asset-groups'):data=dict(groups=[],total_count=1,ungrouped_count=1)
    elif path.endswith('/assets') and req.method=='GET':data=dict(items=[row],total=1)
    elif path.endswith('/latest-batch'):data=dict(items=[dict(asset_id=1,latest=None)])
    elif req.method in ('POST','PUT') and '/assets' in path:
        saved.append((req.method,req.post_data_json['port']))
        data=row
    route.fulfill(json=dict(code=0,message='ok',data=data))
try:
    with sync_playwright() as pw:
        browser=pw.chromium.launch(executable_path=os.environ.get('CHROMIUM_BIN') or shutil.which('chromium'),headless=True)
        page=browser.new_page(viewport=dict(width=1440,height=930))
        page.set_default_timeout(4500)
        page.route('**/api/**',api)
        page.goto('http://127.0.0.1:%s/assets/'%server.server_port)
        page.get_by_placeholder('请输入用户名').fill('test')
        page.get_by_placeholder('请输入登录密码').fill('Example123456!')
        page.locator('.login-button').click()
        page.get_by_role('button',name='新建资产').click()
        dialog=page.locator('.el-dialog:visible')
        port=dialog.locator('input[inputmode=numeric]')
        save=dialog.get_by_role('button',name='保存')
        expect(port).to_have_value('22')
        dialog.locator('input[maxlength="128"]').nth(0).fill('Test')
        dialog.locator('input[maxlength="128"]').nth(1).fill('test')
        dialog.get_by_placeholder('IP 或域名').fill('192.0.2.3')
        def select_type(label):
            dialog.locator('.el-select').first.click()
            page.locator('.el-select-dropdown__item:visible').filter(has_text=label).first.click()
        select_type('管理面板')
        expect(port).to_have_value('443')
        port.click()
        port.press('Control+a')
        port.press('Backspace')
        expect(port).to_have_value('')
        save.click()
        expect(dialog.get_by_text('请输入端口',exact=True)).to_be_visible()
        for bad in ('65536','1e3','0'):
            port.fill(bad)
            save.click()
            expect(dialog.get_by_text('请输入 1–65535 的整数',exact=True)).to_be_visible()
        assert not saved
        port.fill('443')
        select_type('云服务器')
        expect(port).to_have_value('443')
        port.fill('2222')
        select_type('管理面板')
        expect(port).to_have_value('2222')
        save.click()
        expect(dialog).to_have_count(0)
        page.get_by_role('button',name='更多').first.click()
        page.get_by_text('编辑资产',exact=True).first.click()
        expect(port).to_have_value('22022')
        port.fill('65535')
        save.click()
        expect(dialog).to_have_count(0)
        assert saved==[('POST',2222),('PUT',65535)],saved
        print('PASS Chromium asset dialog',saved)
        browser.close()
finally:
    server.shutdown()
    server.server_close()
