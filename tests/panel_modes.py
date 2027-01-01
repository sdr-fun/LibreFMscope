"""Isolated browser regression for volume, language, gain, station skip and traces."""
import sys,socket,tempfile,subprocess,time
from pathlib import Path
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
addr="127.0.0.1:"+str(port)
url='http://'+addr
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            ctx=browser.new_context(locale="de-DE",viewport={"width":1560,"height":975})
            page=ctx.new_page()
            errors=[]
            def ready(page):
                page.on("pageerror",lambda e: errors.append(str(e)))
                page.goto(url,wait_until='domcontentloaded')
                page.wait_for_function("() => current?.demo && !!lastFrame && !$('gainMode').disabled")
            ready(page)
            assert page.locator('#lang').input_value()=='en'
            page.locator('#listenVolume').evaluate("e=>{e.value=0;e.dispatchEvent(new Event('input'))}")
            page.select_option('#lang','ru')
            page.wait_for_url('**/?lang=ru',wait_until='domcontentloaded')
            page.wait_for_function("()=>current?.demo && !!lastFrame")
            assert page.locator('#listenVolume').input_value()=='0'
            page.locator('#listenVolume').evaluate("e=>{e.value=17;e.dispatchEvent(new Event('input'))}")
            page.close()
            page=ctx.new_page()
            ready(page)
            assert page.locator('#listenVolume').input_value()=='17'
            assert page.locator('#lang').input_value()=='ru'
            assert not page.evaluate('audioPlaying')
            print('PASS default EN, RU preference, reopen, zero and 17% volume')
            page.select_option('#gainMode','manual')
            page.evaluate("""()=>{for(const n of [24,26,28,30,31,32,34,41]){
                $('gainDB').value=n;$('gainDB').dispatchEvent(new Event('input'))
            }}""")
            page.wait_for_function("()=>!gainEdit && $('gainRead').innerText.includes('41')",timeout=3000)
            assert page.request.get(url+'/api/receiver').json()['db']==41
            print('PASS rapid gain without change event')
            for side,f in [('nextStation',105),('nextStation',89.1),('prevStation',105)]:
                page.evaluate("side=>{stationSteps([89.1,104.4,105].map(freq=>({freq})));$(side).click()}",side)
                page.wait_for_function('f=>current.freq===f && !tunePromise',arg=f,timeout=3000)
            print('PASS next and previous station including wrap')
            values=page.evaluate("""()=>{
                const t=traces.pan;
                t.picker.value='max';clearTrace(t);
                accumulate('pan',[-55,-40],1);
                const max=Array.from(accumulate('pan',[-50,-70],1));
                t.picker.value='mean';clearTrace(t);
                accumulate('pan',[-10],2);
                const mean=accumulate('pan',[-30],2)[0];
                const fresh=accumulate('pan',[-75],3)[0];
                return [max,mean,fresh]
            }""")
            assert values[0]==[-50,-40] and abs(values[1]+12.967)<.01 and values[2]==-75,values
            for name in ['pan','mpx','channel','hist']:
                page.select_option('[data-trace="'+name+'"] select','mean' if name in ['channel','hist'] else 'max')
            page.wait_for_function('()=>Object.values(traces).every(a=>a.n>10)',timeout=5000)
            assert page.evaluate("()=>{traces.hist.reset.click();return traces.hist.n===0}")
            print('PASS all four traces, reset, linear power averaging and frequency invalidation')
            page.screenshot(path=str(root/'reports/beta/panel140.png'))
            for w in [1400,1130,980,810,760,450,360]:
                page.set_viewport_size({'width':w,'height':845})
                page.wait_for_timeout(120)
                width=page.evaluate('document.documentElement.scrollWidth')
                assert width<=w+1,(w,width)
            page.screenshot(path=str(root/'reports/beta/mobile140.png'))
            browser.close()
            assert not errors,errors[:5]
            print('PASS layout')
    finally:
        p.terminate();p.wait()
