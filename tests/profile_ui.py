"""Passive measurements of the live device at high DPI. No tuning, recording or writes to the receiver."""
from pathlib import Path
from playwright.sync_api import sync_playwright
import sys,json,time
from onboard import measure,root,url
browser_id=sys.argv[1]
duration=int(sys.argv[2])
local='--local' in sys.argv
errs=[]
with sync_playwright() as pw:
    if browser_id=='firefox': browser=pw.firefox.launch(headless=True)
    elif browser_id=='chrome' and Path('C:/Program Files (x86)/Google/Chrome/Application/chrome.exe').exists():
        browser=pw.chromium.launch(executable_path='C:/Program Files (x86)/Google/Chrome/Application/chrome.exe',headless=True,args=['--mute-audio'])
    else:browser=pw.chromium.launch(channel=browser_id,headless=True)
    page=browser.new_page(locale='ru-RU',viewport={'width':1635,'height':1286},device_scale_factor=1.5)
    page.on('pageerror',lambda e: errs.append(str(e)))
    if local:
        page.goto(url+'api/status?lang=ru',wait_until='domcontentloaded')
        web=root/'sw/web'
        html=(web/'index.html').read_text(encoding='utf-8')
        html=html.replace('<link rel="stylesheet" href="/panel.css">','<style>'+(web/'panel.css').read_text(encoding='utf-8')+'</style>')
        html=html.replace('<script src="/live.js"></script>','<script>'+(web/'live.js').read_text(encoding='utf-8')+'</script>')
        page.set_content(html,wait_until='domcontentloaded')
    else:
        page.goto(url+'?lang=ru',wait_until='domcontentloaded')
    page.wait_for_timeout(1200)
    print("Page errors",errs[:2],page.locator('#message').text_content(timeout=3000),flush=True)
    page.wait_for_function('()=>current?.streaming&&!!lastFrame')
    print(page.locator('.build').inner_text(),browser_id,'DPR',page.evaluate('devicePixelRatio'),flush=True)
    page.evaluate("""()=>{
     window.stats={};
     for (const id of ['decodeFrame','render','drawStereo','scanDraw','channelPlot','drawWaveOverlay','drawMPX','histogram','trends','showInstrument','showRDS','meters','markSpectrumSelection','updateRecords','fillAudio']){
        const fn=window[id];
        if(!fn)continue;
        window[id]=function(...args){
           const t=performance.now(),res=fn(...args);
           let a=stats[id]??=[0,0,0];const dt=performance.now()-t;a[0]++;a[1]+=dt;a[2]=Math.max(a[2],dt);return res
        }
     }
    }""")
    page.select_option('[data-trace="hist"] select','max')
    for mode in (('2048','audio') if '--short' in sys.argv else ('2048','audio','8192','H2','all')):
        if mode=='audio':
            page.locator('#listenVolume').evaluate("e=>{e.value=0;e.dispatchEvent(new Event('input'))}")
            page.click('#listenButton')
            page.wait_for_function('()=>audioPlaying&&audioHasData',timeout=6500)
            page.evaluate("window.scrollTo(0,0)")
        if mode in ('2048','8192'):page.select_option('#fftMode',mode)
        if mode=='H2':page.locator('#pilotHarmonics summary').click()
        if mode=='all':
            for t in ('pan','channel','hist','mpx'):
                page.select_option(f'[data-trace="{t}"] select','mean')
            page.evaluate("window.scrollTo(0,480)")
        page.evaluate("window.stats={}")
        s=measure(page,duration)
        timings=page.evaluate("()=>Object.fromEntries(Object.entries(stats).map(([id,[n,t,m]])=>[id,[n,+(t/n).toFixed(2),+m.toFixed(1)]]))")
        if page.locator('#performancePanel').count():print(page.locator('#performancePanel').text_content(),flush=True)
        if mode=='audio' and '--check' in sys.argv:
            assert page.locator('#waterfall').count()==0 and page.locator('#bandWaterfall').is_visible()
            assert page.evaluate("()=>audioHasData && audioPlaying && current.streaming")
            page.screenshot(path=root/'reports/beta'/'chrome140.png')
            if not local:
                (root/'reports/beta'/'live140.json').write_text(json.dumps(s,indent=2),encoding='utf-8')
        print(mode,round(s['fps'],2),'fps',round(s['frame_difference']/s['seconds'],2),'from board, gap',s['max_wait_ms'],'ms, function count/avg/max',timings,flush=True)
    browser.close()
    assert not errs,errs

