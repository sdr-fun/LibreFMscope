"""Local-only UI regression. Run with work/preview.exe and Edge.
Two real 60 s measurements of the built-in generator with a process restart.
"""
from pathlib import Path
import tempfile, socket, subprocess, time, sys, json, zipfile
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
screens=root/'reports'/'beta'
screens.mkdir(exist_ok=True)
def run(home):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
    addr='127.0.0.1:'+str(port)
    url='http://'+addr
    def launch():
        p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=home)
        for _ in range(100):
            try:
                with socket.create_connection(('127.0.0.1',port),timeout=.1):
                    return p
            except OSError:
                time.sleep(.04)
        p.terminate();p.wait()
        raise RuntimeError("Demo server did not start")
    p=launch()
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel='msedge',headless=True)
            page=browser.new_page(locale="ru-RU",viewport={'width':1500,'height':1000})
            errors=[]
            page.on("pageerror",lambda e: errors.append(e.stack))
            def visit(lang='ru'):
                page.goto(url+'/?lang='+lang,wait_until='domcontentloaded')
                page.wait_for_function('()=>current?.demo && !!lastFrame')
            def history():
                page.click('#openReport')
                page.click('#historyTab')
                page.wait_for_selector('#comparison .diffScore',timeout=5500)
            def record(name):
                page.click('#openReport')
                page.wait_for_selector('#reportRun:enabled')
                page.select_option('#reportDuration','60')
                page.fill('#reportStation',name)
                page.fill('#reportSite','Test bench')
                page.click('#reportRun')
                page.wait_for_selector('#reportLive',timeout=4000)
                page.keyboard.press('Escape')
                page.wait_for_function("()=> $('openReport').textContent.startsWith('PDF · ')",timeout=93000)
                page.wait_for_function("()=>current.measurements.minute.seconds===60",timeout=6000)
                for _ in range(50):
                    data=page.request.get(url+'/api/reports').json()
                    if not data['writing']:break
                    time.sleep(.2)
                assert not data['failed'] and data['items'][0]['Station']==name,data
                print('saved',name,data['items'][0]['Frequency'],data['items'][0]['Power'],flush=True)
            visit()
            if 'quick' not in sys.argv:
                page.select_option('#fftMode','8192')
                record('Тест A')
                page.locator('.metrics').screenshot(path=screens/'minute.png')
                page.fill('#mhz','105.00');page.click('#tune')
                page.wait_for_function("()=>current.freq===105 && current.measurements.minute.seconds<3")
                record('Тест B')
                p.terminate();p.wait();p=launch()
                visit()
            history()
            assert page.locator('#pickA option').count()==2
            assert '105.00' in page.locator('#pickA option:checked').inner_text()
            assert '104.40' in page.locator('#pickB option:checked').inner_text()
            assert '-0.60' in page.locator('#comparison').inner_text()
            for field,text in [('Offset','Смещение несущей от настройки · Гц'),('PilotHz','Частота пилота · Гц'),('PilotRate','Кадры с пилотом · %'),('Pilot','Девиация от пилота · кГц'),('Quiet','Самая длинная пауза · с')]:
                assert page.locator(f'[data-field="{field}"] span').first.inner_text()==text
            page.locator('#reportBox').screenshot(path=screens/'history.png')
            page.click('#swapReports')
            assert '+0.60' in page.locator('#comparison').inner_text()
            for lang in ['ru','en']:
                page.select_option('#historyLang',lang)
                for side in ['A','B']:
                    href=page.locator('#pdf'+side).get_attribute('href')
                    assert href.endswith('lang='+lang)
                    pdf=page.request.get(url+href)
                    assert pdf.status==200 and pdf.body().startswith(b'%PDF')
                    (home/(side+'_'+lang+'.pdf')).write_bytes(pdf.body())
            page.fill('#historySearch','104,4')
            assert page.locator('#pickA option').count()==1
            page.fill('#historySearch','')
            page.keyboard.press('Escape')
            visit('en');history()
            assert page.locator('[data-field="Pilot"] span').first.inner_text()=='Pilot deviation · kHz'
            assert page.locator('[data-field="Offset"] span').first.inner_text()=='Carrier offset from tuning · Hz'
            for width in [1280,1024,760,440,360,320]:
                page.set_viewport_size({'width':width,'height':860})
                page.wait_for_timeout(220)
                assert page.locator('#reportBox').evaluate("e=>e.scrollWidth<=e.clientWidth+1"),width
                assert page.evaluate('document.documentElement.scrollWidth')<=width+1,(width,page.evaluate("""()=>[...document.querySelectorAll('body *')].filter(e=>e.getBoundingClientRect().right>innerWidth+1).slice(0,8).map(e=>[e.id,e.className,e.getBoundingClientRect().right])"""))
                if width==360:page.screenshot(path=screens/'history-mobile.png')
            browser.close()
            assert not errors,errors
            print('PASS history, reboot, RU/EN, signed deltas, downloads, search, mobile')
    finally:
        p.terminate();p.wait()
if __name__=='__main__':
    if len(sys.argv)>1:
        home=Path(sys.argv[1]).resolve();home.mkdir(parents=True,exist_ok=True)
        run(home)
    else:
        with tempfile.TemporaryDirectory(dir=root/'work') as d: run(Path(d))
