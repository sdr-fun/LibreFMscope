"""Exercise browser handling of a measurement, download and update in an isolated demo."""
import subprocess,time,tempfile,socket,json,sys
from pathlib import Path
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
addr="127.0.0.1:"+str(port)
package='LibreFMscope.fms' if '--system' in sys.argv else 'LibreFMscope.fmu'
errors=[]
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            page=browser.new_page(locale="ru-RU",viewport={"width":1500,"height":975})
            page.on("pageerror",lambda e: errors.append(str(e)))
            page.goto('http://'+addr,wait_until='domcontentloaded')
            page.wait_for_function("() => current?.demo && !!lastFrame && !$('gainMode').disabled")
            page.click('#openReport')
            page.wait_for_selector('#reportRun:enabled')
            page.screenshot(path=str(root/'reports/beta/report.png'))
            page.select_option('#reportDuration','60')
            page.fill('#reportStation','Радио 1')
            page.select_option('#reportProfile','stereo')
            page.click('#reportRun')
            page.wait_for_selector('#reportLive',timeout=4500)
            for path,data in [('receiver',{'mode':'manual','db':22}),('scan',{}),('report',{'seconds':60,'now':int(time.time()*1000),'freq':104.4})]:
                response=page.request.post('http://'+addr+'/api/'+path,data=data)
                assert response.status==409,(path,response.text())
            page.click('#reportStop')
            page.wait_for_selector('#reportForm')
            page.click('#reportRun')
            page.wait_for_selector('#reportLive')
            page.keyboard.press('Escape')
            page.reload(wait_until='domcontentloaded')
            page.wait_for_function("()=>current?.demo && $('openReport').textContent.includes('Замер')")
            page.click('#openSystem')
            assert page.locator('#updateFile').is_disabled()
            page.keyboard.press('Escape')
            new=[False]
            pkg=(root/'work'/package).read_bytes()
            ver=int.from_bytes(pkg[8:12],'little')
            import threading
            from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
            class Target(BaseHTTPRequestHandler):
                def do_POST(self):
                    assert self.headers['Content-Type']=='application/octet-stream'
                    assert self.rfile.read(int(self.headers['Content-Length']))==pkg
                    new[0]=True
                    data=json.dumps({'revision':ver,'restarting':True}).encode()
                    self.send_response(200)
                    self.send_header('Content-Type','application/json')
                    self.send_header('Content-Length',str(len(data)))
                    self.end_headers()
                    self.wfile.write(data)
            local=ThreadingHTTPServer(('127.0.0.1',0),Target)
            threading.Thread(target=local.serve_forever,daemon=True).start()
            def updater(route):
                if route.request.method=='GET':
                    route.fulfill(json={'model':'LibreFMscope','available':True,'revision':ver if new[0] else ver-1})
                else:
                    route.continue_(url='http://127.0.0.1:%s/api/update'%local.server_port)
            page.route('**/api/update',updater)
            page.click('#openSystem')
            page.wait_for_selector('#updateFile:enabled')
            page.locator('#updateFile').set_input_files(dict(name='wrong.fmu',mimeType='application/octet-stream',buffer=b'X'*300))
            page.wait_for_function("()=> $('updateNote').textContent.includes('не распознан')")
            assert page.locator('#updateRun').is_disabled()
            page.locator('#updateFile').set_input_files(root/'work'/package)
            page.wait_for_selector('#updateRun:enabled')
            page.click('#updateRun')
            page.wait_for_function("()=> $('updateNote').textContent.includes('Завершите')")
            assert not new[0]
            print('PASS active measurement locks receiver, scan and install. Invalid file refused.',flush=True)
            page.keyboard.press('Escape')
            page.set_viewport_size({'width':360,'height':750})
            page.click('#openReport')
            page.wait_for_selector('#reportPDF',timeout=88000)
            assert page.locator('#reportBox').evaluate("e=>e.scrollWidth<=e.clientWidth+1")
            print(page.locator('#reportGrade').inner_text(),flush=True)
            with page.expect_download() as save:
                page.click('#reportPDF')
            data=save.value.path().read_bytes()
            assert data.startswith(b'%PDF')
            print("Downloaded PDF",len(data),flush=True)
            page.keyboard.press('Escape')
            page.click('#openSystem')
            page.wait_for_selector('#updateFile:enabled')
            page.locator('#updateFile').set_input_files(root/'work'/package)
            page.wait_for_selector('#updateRun:enabled')
            assert page.locator('#systemBox').evaluate("e=>e.scrollWidth<=e.clientWidth+1")
            with page.expect_navigation(wait_until='domcontentloaded',timeout=15000):
                page.click('#updateRun')
            assert new[0]
            assert not errors,errors
            print('PASS closed dialog, reload, report download, mobile layout and mocked upload/restart')
            local.shutdown();local.server_close()
            browser.close()
    finally:
        p.terminate();p.wait()


