"""Measure real frames on an isolated browser profile with no device setting changes.

Example (three 1 min windows per view, plus warm-up at every change)
    python tests/fps_endurance.py msedge 3 60 reports/beta/edge.jsonl
The radio keeps its frequency, gain, recordings and network output.
"""
from pathlib import Path
import datetime, sys, json, statistics, time
from playwright.sync_api import sync_playwright
from onboard import measure, url

browser_id, count, duration, log = sys.argv[1:5]
count, duration = int(count), int(duration)
assert count>0 and duration>0
target = Path(log)
target.parent.mkdir(exist_ok=True,parents=True)
errors=[]
modes=['2048','2048-audio','8192-audio','harmonics','means','2048-end']
if '--quick' in sys.argv:modes=['2048-audio','8192-audio','2048-end']
with sync_playwright() as pw, target.open('x',encoding='utf-8') as out:
    if browser_id=='firefox':
        browser=pw.firefox.launch(headless=True)
    else:
        chrome=Path('C:/Program Files (x86)/Google/Chrome/Application/chrome.exe')
        opts={'executable_path':str(chrome)} if browser_id=='chrome' and chrome.is_file() else {'channel':browser_id}
        browser=pw.chromium.launch(headless=True,args=['--mute-audio'],**opts)
    page=browser.new_page(locale='ru-RU',viewport={'width':1635,'height':1286},device_scale_factor=1.5)
    page.on('pageerror',lambda e: errors.append(str(e)))
    page.goto(url+'?lang=ru',wait_until='domcontentloaded')
    page.wait_for_function("() => current?.streaming && lastFrame && !current.demo && archiveReady")
    print(page.locator('.build').inner_text(),browser_id,browser.version,flush=True)
    assert page.locator('#bandWaterfall').is_visible()
    page.select_option('[data-trace="hist"] select','max')
    for mode in modes:
        if mode=='2048-audio':
            page.locator('#listenVolume').evaluate("e=>{e.value=0;e.dispatchEvent(new Event('input'))}")
            page.click('#listenButton')
            page.wait_for_function('()=>audioPlaying && audioHasData',timeout=8000)
        if mode=='8192-audio':
            page.select_option('#fftMode','8192')
            page.wait_for_function("()=>current?.measurements.rawMPX?.length===8192",timeout=7000)
        if mode=='harmonics':
            page.locator('#pilotHarmonics summary').click()
        if mode=='means':
            for key in ['pan','channel','hist','mpx']:
                page.select_option(f'[data-trace="{key}"] select','mean')
        if mode=='2048-end':
            if 'harmonics' in modes:page.locator('#pilotHarmonics summary').click()
            for key in ['pan','channel','hist','mpx']:
                page.select_option(f'[data-trace="{key}"] select','max' if key=='hist' else 'live')
            page.select_option('#fftMode','2048')
        page.evaluate("window.scrollTo(0,480)" if mode in ('means','harmonics') else "window.scrollTo(0,0)")
        rates=[]
        for i in range(count):
            values=measure(page,duration)
            values.update(browser=browser_id,mode=mode,window=i+1,at=datetime.datetime.now().astimezone().isoformat(timespec='seconds'))
            values.update(page.evaluate("""()=>({
                fft:$('fftMode').value,audio:!!audioPlaying&&!!audioHasData,
                recorders:archiveChannels.map(ch=>ch.Active),
                waterfall:!$('bandHistory').hidden,
                heap_MB:performance.memory?Math.round(performance.memory.usedJSHeapSize/1048576):null
            })"""))
            values['page_errors']=errors[:2]
            print(json.dumps(values,ensure_ascii=False),file=out,flush=True)
            assert values['fft']==('2048' if mode.startswith('2048') else '8192'),values
            assert not errors and not values['error'] and values['waterfall'],values
            assert mode=='2048' or values['audio'],values
            rates.append(values['fps'])
        print(mode,'FPS min/mean/max',*(round(x,2) for x in (min(rates),statistics.mean(rates),max(rates))),flush=True)
    browser.close()
print('Finished',len(modes)*count,'windows, errors',errors,flush=True)
