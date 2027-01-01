"""Exercise both languages, optional 8192-bin analyzer, awards and report controls locally."""
import sys,tempfile,socket,subprocess,re,time
from pathlib import Path
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
def run():
 with tempfile.TemporaryDirectory(dir=root/'work') as d:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
    addr='127.0.0.1:'+str(port)
    url="http://"+addr
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    errors=[]
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            page=browser.new_page(locale="ru-RU",viewport={"width":1500,"height":975})
            page.on("pageerror",lambda e: errors.append(e.stack))
            page.goto(url,wait_until="domcontentloaded")
            page.wait_for_function("() => current?.demo && !!lastFrame",timeout=6000)
            page.select_option("#lang","en")
            page.wait_for_url("**/?lang=en",wait_until='domcontentloaded')
            page.wait_for_function("() => current?.demo && !!lastFrame",timeout=6000)
            assert page.locator('html').get_attribute('lang')=='en'
            page.wait_for_timeout(1200)
            for name in ('/live.js?lang=en','/?lang=en'):
                data=page.request.get(url+name).text()
                if name.startswith('/live'):data='\n'.join(x for x in data.splitlines() if not x.startswith('const notices='))
                assert not re.search(r'[А-Яа-яёЁ]',data),name
                scratch=root/'work/iq96'
                if scratch.exists():(scratch/('en.js' if name.startswith('/live') else 'en.html')).write_text(data,encoding='utf8')
            page.click('#openSystem')
            assert page.locator("#systemBox").get_by_text('@Denisfk1985').is_visible()
            # Read states synchronously before the next simulated frame.
            lights=page.evaluate("""() => {
                const state = {peak:[0,0],over:[0,0],window:1};
                return [undefined,false,true].map(value=>{
                    state.led_10mhz=value;
                    showInstrument({instrument:state},true);
                    const led=document.getElementById('refLED');
                    return [led.hidden,led.textContent,led.classList.contains('present')];
                })
            }""")
            assert lights[0][0] and lights[1]==[False,'○ D10 · absent',False] and lights[2]==[False,'● D10 · detected',True],lights
            assert not page.locator('#clockDetails').evaluate('e=>e.open')
            clock=page.evaluate("""()=>{
                const state={peak:[1,2],over:[0,0],window:1,ref_ppm:0,ref_locked:true,offset_10mhz_hz:-8.5};
                const m={instrument:state,minute:{seconds:60,power:-1,over:0,offset_seconds:120,offset_hz:45}};
                showInstrument(m,true);
                const result=[$('dialOffset').textContent,$('dialLock').dataset.state,$('carrierWindow').textContent];
                state.ref_locked=false; showInstrument(m,true);result.push($('dialLock').dataset.state);
                showInstrument({},false);result.push($('dialLock').dataset.state);
                return result
            }""")
            assert '-8.5 Hz' in clock[0] and '120' in clock[2] and clock[1::2]==['lock','wait'] and clock[-1]=='offline',clock
            page.keyboard.press("Escape")
            page.click('#dialTime')
            page.wait_for_function("()=>$('timePanel').open && $('timeServer').value==='time.cloudflare.com'")
            page.keyboard.press('Escape')
            page.select_option('[data-trace="mpx"] select','persist')
            page.wait_for_function("()=>traces.mpx.n>4 && traces.mpx.phosphor?.width>50",timeout=6000)
            assert page.evaluate("()=>{traces.mpx.reset.click();return !traces.mpx.phosphor && !traces.mpx.n}")
            page.select_option('[data-trace="mpx"] select','live')
            page.click('#openReport')
            page.wait_for_selector('#reportRun:enabled',timeout=4000)
            assert page.locator('#reportRun').inner_text()=='Start measurement'
            page.select_option('#reportDuration','60')
            page.click('#reportRun')
            page.wait_for_selector('#reportLive',timeout=4000)
            page.keyboard.press('Escape')
            page.select_option('#fftMode','8192')
            page.select_option('#fftZoom','19')
            page.wait_for_function("()=>current?.measurements.rawMPX?.length===8192",timeout=5000)
            page.wait_for_timeout(1800)
            print('Observed FFT 8192 pilot',page.evaluate("""()=>{
              let a=detailedMPX(current.measurements.rawMPX,current.freq)[0];
              return [a.slice(600,616).indexOf(Math.max(...a.slice(600,616)))+600,a[608],$('fps').innerText]
            }"""))
            tone=page.evaluate("""()=>{
              const x=Int16Array.from({length:8192},(_,i)=>Math.round(6750*Math.sin(Math.PI*2*608*i/8192)*65536/256000));
              const [d]=detailedMPX(x,0);
              return [d.indexOf(Math.max(...d)),d[608]]
            }""")
            assert tone[0]==608 and abs(tone[1]+20.915)<.02,tone
            page.screenshot(path=str(root/'work/enpanel.png'))
            if 'quick' in sys.argv:
                page.click('#openReport');page.click('#reportStop');page.wait_for_selector('#reportRun:enabled',timeout=3000);page.keyboard.press('Escape');page.wait_for_timeout(400)
            else:
                fps=page.evaluate("""async()=>{let t=performance.now(),f=lastFrame,n=0;while(performance.now()-t<60000){await new Promise(requestAnimationFrame);if(lastFrame!==f){f=lastFrame;n++}}return n*1000/(performance.now()-t)}""")
                assert fps>25,fps
                print('Browser FPS, FFT 8192:',fps)
                page.click('#openReport')
                page.wait_for_selector('#reportPDF',timeout=17000)
                assert page.locator('#reportPDF').get_attribute('href').endswith('&lang=en')
                page.select_option('#pdfLang','ru')
                assert page.locator('#reportPDF').get_attribute('href').endswith('&lang=ru')
                print('Score',page.locator('#reportGrade').inner_text())
                page.keyboard.press('Escape')
            badge=page.evaluate("""()=>{displayScore({active:false,last_freq:current.freq,last:'test',quality:{grade:'10.0 / 10',reason:'Test',profile:'Stereo'}});return [$('openReport').classList.contains('perfect'),$('openReport').innerText]}""")
            assert badge[0],badge
            assert '10 / 10' in badge[1],badge
            if 'quick' not in sys.argv:
                page.locator('.top').screenshot(path=str(root/'reports/web-perfect-demo.png'))
                assert page.locator('#openReport').inner_text()==badge[1]
            for w in [1500,1260,1144,990,860,801,440,360]:
                page.set_viewport_size({'width':w,'height':845})
                page.wait_for_timeout(90)
                width=page.evaluate('document.documentElement.scrollWidth')
                assert width<=w+1,(w,width)
            page.set_viewport_size({'width':1280,'height':940})
            page.select_option('#lang','ru')
            page.wait_for_url("**/?lang=ru",wait_until='domcontentloaded')
            page.wait_for_function("()=>current?.measurements.rawMPX?.length===8192",timeout=5000)
            page.select_option('#fftMode','2048')
            page.wait_for_function("()=>current && !current.measurements.rawMPX",timeout=5000)
            assert page.locator("#systemTitle").text_content()=='Система и обновления'
            browser.close()
            assert not errors,errors
            print('PASS RU / EN, contact links, report, 10/10 badge, FFT, layout')
    finally:
        if errors:print('Errors',errors,flush=True)
        p.terminate();p.wait()
if __name__=="__main__":run()


