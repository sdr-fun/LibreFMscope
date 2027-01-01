"""Exercise UI behavior and the embedded Go API with an isolated demo instance."""
import subprocess,time,socket,tempfile
from pathlib import Path
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
addr="127.0.0.1:"+str(port)
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            page=browser.new_page(locale="ru-RU",viewport={"width":1500,"height":990})
            page.goto('http://'+addr,wait_until='domcontentloaded')
            page.wait_for_function("() => current?.demo && !!lastFrame && !$('gainMode').disabled")
            page.select_option('#gainMode','manual')
            page.locator('#gainDB').evaluate('el=>{el.value=39;el.dispatchEvent(new Event(\u0022input\u0022));el.dispatchEvent(new Event(\u0022change\u0022))}')
            page.wait_for_function("()=>!gainEdit && $('gainRead').textContent.includes('39')")
            page.locator('#sensitivity').press("Home")
            page.wait_for_timeout(500)
            rx=page.evaluate("async()=>await (await fetch('/api/receiver')).json()")
            print(rx)
            assert rx['db']==39 and rx['mode']=='manual' and rx['threshold']==2
            for value in ('fast_attack','slow_attack'):
                page.select_option('#gainMode',value)
                page.click('#applyGain')
                page.wait_for_function("()=>!gainEdit")
                assert page.evaluate("async()=>(await (await fetch('/api/receiver')).json()).mode")==value
            result=page.evaluate("""()=>{
                decoded=null;
                const m={good_groups:4,synced:true,ps:'TEST',pi:'1234',age_ms:0};
                const off={...m,synced:false,age_ms:55000};
                const a=rdsDisplay(m,'decoded',101,0);
                const b=rdsDisplay(off,'absent',101,55000);
                const c=rdsDisplay({...off,age_ms:61000},'absent',101,61000);
                rdsDisplay(m,'decoded',101,0);
                const e=rdsDisplay({},'absent',92,0);
                const f=rdsDisplay(m,'decoded',101,0);
                const g=rdsDisplay({...m,pi:'1122',ps:''},'decoded',101,40);
                meterState=null;
                const v={pilot_percent:9,dev_peak_khz:80,audio_left_rms_dbfs:-20,audio_right_rms_dbfs:-23};
                meters(v);meters({...v,dev_peak_khz:52});
                const high=$('dev2s').innerText,bal=$('lrValue').innerText;
                meterState.history[0].time-=2100; meters({...v,dev_peak_khz:52});
                const low=$('dev2s').innerText, max=$('devMax').innerText;
                return [a.live,b.live,b.data.ps,b.age,!!c.data.ps,!!e.data.ps,!!g.data.ps,high,bal,low,max,
                    ...[0,199,200,-250,300].map(k=>maskLevel('gost',k)),...[100,-200,300].map(k=>maskLevel('etsi',k))]
            }""")
            print(result)
            assert result==[True,False,'TEST',55,False,False,False,'80.0','L +3.0 дБ','52.0','80.0',None,None,-80,-90,-100,0,-80,-85]
            print("PASS gain, search sensitivity, RDS memory/expiry/retune, peak hold/max, stereo, mask anchors")
            browser.close()
    finally:
        p.terminate();p.wait()

