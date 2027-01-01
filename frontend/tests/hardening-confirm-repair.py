"""Run after npm run build. Playwright intercepts every request, no backend or SSH."""
from pathlib import Path
from shutil import which
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect

root = Path(__file__).resolve().parents[1] / "dist"
assets = [
    dict(id=7, name="linux-test", type="server", port=22, host="192.0.2.7"),
    dict(id=8, name="windows-test", type="rdp_server", port=3389, host="192.0.2.8"),
]
for row in assets:
    row.update(code=row["name"], group_name="test", status=1, tags=[], metadata={})
policies = []
writes = []
errors = []


def policy(i, name, repair, default=False, enabled=True):
    return dict(id=i, name=name, scope="global" if i == 1 else "group",
                group_name="" if i == 1 else "test", enabled=enabled, is_default=default,
                default_ssh_port=2222, default_rdp_port=3390, allowed_cidrs=["192.0.2.0/24"],
                repair_ssh_login=repair, change_password=False, password_length=24,
                password_require_upper=True, password_require_lower=True,
                password_require_digit=True, password_require_symbol=True,
                watchdog_timeout_seconds=240)


def intercept(route):
    req = route.request
    path = urlparse(req.url).path
    if not path.startswith("/api/v1/"):
        if path.startswith("/static/"):
            file = (root / path.lstrip("/")).resolve()
            if root not in file.parents:
                return route.abort()
            return route.fulfill(path=file)
        return route.fulfill(path=root / "index.html", content_type="text/html")
    data = {}
    if path.endswith("/auth/login"):
        data = dict(access_token="mock", refresh_token="mock",
                    user=dict(id=1, username="demo", is_superuser=True, permissions=[], roles=[]))
    elif path.endswith("/assets"):
        data = dict(items=assets, pagination=dict(page=1, page_size=20, total=2))
    elif path.endswith("/asset-groups"):
        data = dict(groups=[], total_count=2, ungrouped_count=2)
    elif path.endswith("/hardening/policies"):
        data = policies
    elif path.endswith("/hardening/jobs"):
        data = dict(items=[], total=0)
    elif path.endswith(("/execute", "/windows-script")):
        writes.append((path, req.post_data_json))
        # Keep the config tab open and verify consent is not reused on retry.
        return route.fulfill(json=dict(code=400, message="模拟执行结束", data=None))
    return route.fulfill(json=dict(code=0, message="ok", data=data))


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=which("chromium") or which("google-chrome"))
    p = browser.new_page(viewport={"width": 1600, "height": 1080})
    p.set_default_timeout(6000)
    p.route("**/*", intercept)
    p.on("pageerror", lambda e: errors.append(str(e)))
    p.goto("http://skyops.test/assets")
    p.get_by_placeholder("请输入用户名").fill("demo")
    p.get_by_placeholder("请输入登录密码").fill("demo-only-123")
    p.locator(".login-button").click()
    dialog = p.locator(".el-dialog:visible").filter(has_text="首次连接安全加固")
    start = dialog.get_by_role("button", name="开始安全加固")
    switch = dialog.locator(".el-form-item").filter(has_text="修复 SSH 登录").locator(".el-switch")
    consent = dialog.locator(".repair-confirm .el-checkbox")

    def launch(index=0):
        p.get_by_role("button", name="安全加固", exact=True).nth(index).click()
        expect(start).to_be_enabled()
        expect(dialog).to_be_visible()

    def close():
        dialog.locator(".dialog-footer button").first.click()
        expect(dialog).to_be_hidden()

    def submit(repair, windows=False):
        count = len(writes)
        start.click()
        box = p.locator(".el-message-box:visible")
        expect(box).to_be_visible()
        with p.expect_response(lambda res: res.url.endswith("/execute")):
            box.locator(".el-button--primary").click()
        expect(start).to_be_enabled()
        assert len(writes) == count + 1
        path, body = writes[-1]
        assert path == f"/api/v1/assets/{8 if windows else 7}/hardening/execute"
        assert body["os_type"] == ("windows" if windows else "linux")
        assert body["repair_ssh_login"] is repair
        assert body["confirm_repair_ssh_login"] is repair

    launch()
    expect(switch.get_by_role("switch")).not_to_be_checked()
    expect(consent).to_have_count(0)
    switch.click()
    expect(consent).to_contain_text("PermitRootLogin yes")
    expect(consent).to_contain_text("PasswordAuthentication yes")
    start.click()
    expect(p.get_by_text("修复 SSH 登录配置前，请勾选风险确认框")).to_be_visible()
    expect(p.locator(".el-message-box:visible")).to_have_count(0)
    assert not writes
    consent.click()
    switch.click()
    expect(consent).to_have_count(0)
    switch.click()
    expect(consent.locator("input")).not_to_be_checked()
    consent.click()
    close()

    policies[:] = [policy(1, "global-on", True, True), policy(2, "group-on", True)]
    launch()
    expect(consent.locator("input")).not_to_be_checked()
    consent.click()
    dialog.locator(".el-select").first.click()
    p.get_by_text("group-on · test", exact=True).click()
    expect(consent.locator("input")).not_to_be_checked()
    consent.click()
    close()
    launch()
    expect(consent.locator("input")).not_to_be_checked()
    consent.click()
    submit(True)
    expect(consent.locator("input")).not_to_be_checked()
    switch.click()
    submit(False)
    close()

    launch(1)
    expect(consent).to_have_count(0)
    dialog.get_by_placeholder("平台实际出口 IP").fill("192.0.2.10")
    start.click()
    with p.expect_response(lambda res: res.url.endswith("/windows-script")):
        p.locator(".el-message-box:visible .el-button--primary").click()
    expect(start).to_be_enabled()
    assert writes[-1][0] == "/api/v1/assets/8/hardening/windows-script"
    manual = writes[-1][1]
    assert "confirm_repair_ssh_login" not in manual and "repair_ssh_login" not in manual
    assert manual["platform_source_ip"] == "192.0.2.10"
    dialog.get_by_text("OpenSSH 自动执行", exact=True).click()
    submit(False, True)
    close()
    policies[:] = [policy(1, "not-default", True), policy(2, "disabled", True, True, False)]
    launch()
    expect(switch.get_by_role("switch")).not_to_be_checked()
    close()
    p.get_by_role("button", name="固定端口与白名单策略模板").click()
    p.get_by_role("button", name="新建模板").click()
    drawer_switch = p.locator(".el-dialog:visible .el-form-item").filter(has_text="修复登录配置")
    expect(drawer_switch.get_by_role("switch")).not_to_be_checked()
    assert not errors, errors
    browser.close()
    print("PASS: opt-in, warning, blocked POST, resets, request JSON, Windows and new templates")
