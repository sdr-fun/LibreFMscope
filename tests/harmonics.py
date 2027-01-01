"""Exercise the actual page in Edge using synthetic, phase-locked subcarriers."""
from pathlib import Path
import tempfile,subprocess,socket
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
    addr='127.0.0.1:'+str(port)
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel='msedge',headless=True)
            page=browser.new_page(locale='ru-RU',viewport={'width':1510,'height':940})
            errors=[]
            page.on('pageerror',lambda e: errors.append(str(e)))
            page.goto('http://'+addr+'/?lang=ru',wait_until="domcontentloaded")
            page.wait_for_function("()=>current?.measurements.minute.seconds>0")
            page.click('#pilotHarmonics summary')
            page.click('#harmEnable')
            page.wait_for_selector('#harmBody td',timeout=8000)
            for width in [1510,960,760,375,320]:
                page.set_viewport_size(dict(width=width,height=920))
                page.wait_for_timeout(150)
                assert page.evaluate('document.documentElement.scrollWidth')<=width+1,width
            got=page.evaluate("""()=>{
                clearHarmonics();
                const x=new Int16Array(8192), rows=()=>Array.from($('harmBody').rows,r=>Array.from(r.cells,c=>c.textContent));
                for(let j=0;j<52;j++){
                   for(let i=0;i<8192;i++){
                     const p=i*2*Math.PI*608/8192+.311*j;
                     let v=6750*Math.cos(p);
                     for(let n=2;n<=5;n++)v+=6750*10**(-(10+n*6)/20)*Math.cos(n*p+n*Math.PI/6);
                     x[i]=Math.round((2160+v)*65536/256000);
                   }
                   if(harmonics)harmonics.paint=-Infinity;
                   detailedMPX(x,104.4);
                }
                const values=rows();
                detailedMPX(x,101.5);
                const reset=$('harmResults').hidden&&harmonics.queue.length===1;
                x.fill(0);detailedMPX(x,101.5);
                const invalid=harmonics===null&&$('harmResults').hidden;
                const m={minute:{seconds:60,power:-1,over:0,offset_hz:-300}, instrument:{ref_ppm:3,offset_10mhz_hz:13.2}};
                showInstrument(m,true);
                const reads=[$('carrierOffset').textContent,$('carrierRef').textContent];
                showInstrument({minute:m.minute},true);
                return {values,reset,invalid,reads,lost:$('carrierRefRow').hidden}
            }""")
            print(got,flush=True)
            assert all(got[k] for k in ('reset','invalid','lost'))
            assert got['reads']==['-300.0 Гц','+13.2 Гц']
            for k,(_,db,phase,stability) in enumerate(got['values'],2):
                assert abs(float(db)+10+6*k)<.2 and abs(float(phase[:-1])-30*k)<1 and float(stability)>.999
            page.select_option('#fftMode','2048')
            page.wait_for_selector('#harmEnable')
            assert page.locator('#harmResults').is_hidden()
            assert not errors,errors
            browser.close()
            print('PASS harmonic levels, phase, retuning, pilot loss, clock loss and mobile layout')
    finally:
        p.terminate()
        p.wait()
