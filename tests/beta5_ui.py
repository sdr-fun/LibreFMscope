"""Interactive checks on disposable files in the local preview. Never tunes a board."""
from pathlib import Path
import tempfile,subprocess,socket,sys
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0))
    addr="127.0.0.1:"+str(sock.getsockname()[1])
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    base=Path(d)/'data/archive'
    session=base/'20270101-120000Z_A_10440_123'
    session.mkdir(parents=True)
    old=base/'A_09850_000003_0000.mp3'
    old.write_bytes(b'old')
    for i in range(2):(session/f'{i:04d}.mp3').write_bytes(b'test')
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            ctx=browser.new_context(locale="en-US",viewport={"width":1500,"height":1080})
            page=ctx.new_page()
            errors=[]
            page.on("pageerror",lambda e: errors.append(str(e)))
            lang='ru' if '--ru' in sys.argv else 'en'
            page.goto("http://"+addr+"/?lang="+lang,wait_until='domcontentloaded')
            page.wait_for_function("() => current?.demo && !!lastFrame && document.querySelectorAll('.station').length>4")
            def station():
                return page.locator('#stationList button').first
            target=float(station().get_attribute("data-mhz"))
            page.evaluate("window.originalButton=document.querySelector('#stationList button')")
            for i in range(4):
                if i:page.evaluate("()=>tune(104.4)")
                page.evaluate("""()=>{
                  window.refreshInside=false;
                  originalButton.addEventListener('pointerdown',()=>{
                    setTimeout(()=>{
                      updateStations();updateStations();
                      window.refreshInside=heldStation!==null && stationRefresh
                    },12)
                  },{once:true})
                }""")
                station().click(delay=140)
                assert page.evaluate('window.refreshInside')
                page.wait_for_function("f=>current.freq===f && !tunePromise",arg=target,timeout=2000)
                assert page.evaluate("originalButton===document.querySelector('#stationList button')")
            print('PASS 4/4 single-click station changes across in-gesture list refresh')
            page.evaluate("()=>tune(104.4)")
            assert page.evaluate("""()=>{
               clipIndicator(234,true);
               const initial=$('clipNotice').hidden;
               clipIndicator(235,true);
               const newClip=!$('clipNotice').hidden;
               railUntil=0;clipIndicator(235,true);
               return initial && newClip && $('clipNotice').hidden;
            }""")
            page.wait_for_function("()=>archiveReady && $('files').children.length>=4")
            page.click('#fileCount')
            assert page.locator('.fileLine').count()==3
            page.once("dialog",lambda dlg:dlg.dismiss())
            page.locator('.fileLine button').first.click()
            assert (session/'0001.mp3').is_file()
            page.once("dialog",lambda dlg:dlg.accept())
            page.locator('.fileLine button').first.click()
            page.wait_for_function("()=>document.querySelectorAll('.fileLine').length===2")
            assert not (session/'0001.mp3').exists() and old.exists() and (session/'0000.mp3').exists()
            page.click('#fileCount')
            print('PASS archive download listing, cancellation and deletion of one disposable part')
            page.locator('#aoip summary').click()
            assert page.locator('#txChannel').is_disabled()
            assert page.locator('#txChannel').input_value()=="9126"
            for w in [1500,1140,1000,768,440,360,320]:
                page.set_viewport_size(dict(width=w,height=935));page.wait_for_timeout(120)
                rect=page.locator('#bandChart').bounding_box()
                water=page.locator('#bandWaterfall').bounding_box()
                assert abs(water["x"]-rect["x"]-46)<1 and abs(water['width']-rect['width']+58)<1,(w,rect,water)
                assert page.evaluate("document.documentElement.scrollWidth")<=w+1,(w,page.evaluate("document.documentElement.scrollWidth"))
            page.set_viewport_size(dict(width=1490,height=1110))
            page.wait_for_timeout(300)
            page.locator('#bandWaterfall').hover(position={'x':124,'y':2})
            page.wait_for_function("() => !$('fallReadout').hidden && $('fallReadout').textContent.includes('dBFS')")
            assert ('МГц' if lang=='ru' else 'MHz') in page.inner_text('#fallReadout')
            page.mouse.move(2,2)
            assert not page.locator('#fallReadout').is_visible()
            page.locator('#bandWaterfall').click(position={'x':120,'y':54})
            page.wait_for_function("()=>current.freq<100&& !tunePromise")
            page.evaluate("()=>tune(104.4)")
            page.evaluate("()=>window.scrollTo(0,0)")
            if '--shot' in sys.argv:
                page.mouse.move(10,10)
                page.wait_for_timeout(62000)
                out=root/'github-draft'/'images'
                out.mkdir(parents=True,exist_ok=True)
                page.screenshot(path=out/('receiver-ru.png' if lang=='ru' else 'receiver.png'))
            # Advance a deterministic input into the compressed tail. A higher
            # input at the far right must remain visible there for a full minute.
            values=page.evaluate("""()=>{
                const plot=bandHistoryPlot;
                plot.clear();
                let data=new Float32Array(2735).fill(-90);data[2734]=-40;
                for(let j=0;j<=620;j++)plot.feed(data,j*100);
                const x=$('bandWaterfall').getContext('2d');
                const v=i=>Array.from(x.getImageData(i,148,1,1).data);
                const result=[v(0),v(1366)];
                plot.feed(data,66000);
                return [...result,v(0),Array.from(x.getImageData(0,9,1,1).data)]
            }""")
            assert values[0][3]==255 and values[1][0]>210 and values[0][0]<50 and values[2][3]==255 and values[3][3]==0,values
            page.locator('#fallEnabled').click()
            page.wait_for_function("()=>localStorage.getItem('scopeFall')==='off'")
            page.reload(wait_until='domcontentloaded')
            page.wait_for_function("()=>current?.demo && !!lastFrame")
            assert not page.locator('#bandWaterfall').is_visible()
            assert not errors,errors[:3]
            print('PASS waterfall left/right alignment, mobile, tune, tail, gap and collapsed preference')
            browser.close()
    finally:
        p.terminate();p.wait()

