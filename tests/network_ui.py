"""Check both languages, mobile fit and the LAN form against a virtual receiver."""
from pathlib import Path
import tempfile, subprocess, socket
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0))
    addr="127.0.0.1:"+str(sock.getsockname()[1])
with tempfile.TemporaryDirectory(dir=root/'work') as folder:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=folder)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            for lang,width in [('en',1366),('ru',355)]:
                page=browser.new_page(viewport={'width':width,'height':920})
                errors=[]
                page.on("pageerror",lambda e: errors.append(str(e)))
                active=dict(name='fmscope',mode='dhcp',address='',prefix=0)
                data=dict(active=dict(active,mac='02:00:00:00:00:05'),config=active,
                          available=True,pending=False,ip='192.168.26.15/24',direct=False)
                sent=[]
                def network(route):
                    req=route.request
                    if req.method=='POST':
                        assert 'reboot' not in req.url
                        sent.append(req.post_data_json)
                        data.update(config=sent[-1],pending=True)
                    route.fulfill(json=data)
                page.route('**/api/network*',network)
                page.goto('http://'+addr+'/?lang='+lang,wait_until='domcontentloaded')
                page.click('#openSystem')
                page.click('#netPanel summary')
                page.wait_for_selector('#netName:enabled',timeout=4000)
                assert page.input_value('#netName')=='fmscope'
                assert '192.168.26.15' in page.inner_text('#netNow')
                assert not page.is_visible('#netStatic')
                assert not page.is_visible('#netRestart')
                page.fill('#netName','Studio-7')
                page.select_option('#netMode','static')
                page.fill('#netAddress','192.168.26.64')
                assert page.input_value('#netPrefix')=='24'
                page.click('#netSave')
                page.wait_for_selector('#netRestart')
                assert sent==[dict(mode='static',name='studio-7',address='192.168.26.64',prefix=24)]
                assert 'studio-7.local' in page.inner_text('#netInfo')
                assert 'fmscope.local' in page.inner_text('#netActive')
                assert page.locator('#netPanel').evaluate('el=>el.scrollWidth<=el.clientWidth+1')
                if (root/'reports/beta').exists():
                    page.locator('#systemBox').screenshot(path=root/'reports/beta'/('network-'+lang+'.png'))
                page.select_option('#netMode','dhcp')
                assert not page.is_visible('#netRestart')
                page.click('#netSave')
                page.wait_for_selector('#netRestart')
                assert sent[-1]==dict(name='studio-7',mode='dhcp')
                page.on('dialog',lambda dialog:dialog.dismiss())
                page.click('#netRestart')
                assert len(sent)==2 and not errors,errors
                page.close()
            browser.close()
            print('PASS local network form, EN/RU, desktop/mobile, save without reboot')
    finally:
        p.terminate()
        p.wait()
