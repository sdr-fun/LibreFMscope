"""Local integration test of the embedded UI, PCM and archive. No access to radio."""
import subprocess,time,sys,socket,json,urllib.request,tempfile
from pathlib import Path as P
from playwright.sync_api import sync_playwright
root=P(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
url='http://127.0.0.1:'+str(port)
def api(path):
    return json.load(urllib.request.urlopen(url+path,timeout=4))
with tempfile.TemporaryDirectory(dir=root/'work') as d:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',url[7:]],cwd=d)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True,args=['--autoplay-policy=no-user-gesture-required'])
            page=browser.new_page(locale="ru-RU",viewport={'width':1500,'height':1020})
            errors=[]
            page.on("pageerror",lambda e: errors.append(str(e)))
            page.on("console",lambda msg:errors.append(msg.text) if msg.type=='error' and '404' not in msg.text else None)
            page.goto(url,wait_until='domcontentloaded')
            page.wait_for_timeout(5800)
            assert page.locator('#tune').bounding_box()['y']<310, 'layout'
            print("Status",page.locator('#status').inner_text(),page.locator('#fps').inner_text(),errors[:3],flush=True)
            page.screenshot(path=str(root/'reports/screen.png'))
            assert not errors,errors[:2]
            page.locator('#rec0').click()
            page.locator('#rec1').click()
            page.locator('#listenButton').click()
            page.wait_for_timeout(600)
            assert api('/api/audio-info')['listeners']==1
            assert all(c['Active'] for c in api('/api/archive')['channels'])
            page.locator('#bandChart').click(position={'x':235,'y':55})
            page.wait_for_timeout(300)
            print('Tuned',api('/api/status')['freq'])
            assert api('/api/status')['freq']!=104.4
            page.locator('#mhz').fill('104.4')
            page.locator('#tune').click()
            page.wait_for_timeout(500)
            # Count distinct paints from the page, excluding repeated animation callbacks.
            stats=page.evaluate("""async()=>{let t=performance.now(),p=lastFrame,n=0,seq=current.measurements.frame_seq;
            while(performance.now()-t<60000){await new Promise(requestAnimationFrame);if(lastFrame!==p){p=lastFrame;n++}}
            const s=(performance.now()-t)/1000;return {seconds:s,painted:n,frames:current.measurements.frame_seq-seq,fps:n/s,crc:current.measurements.rds.synced}}""")
            print("Edge, PCM + two MP3 encoders",stats,flush=True)
            page.locator('#rec0').click()
            page.locator('#rec1').click()
            page.wait_for_timeout(1200)
            archive=api('/api/archive')
            print("Archive",archive,flush=True)
            assert len(archive['files'])==2 and all(not c['Dropped'] and not c['Active'] and not c['Error'] for c in archive['channels'])
            for name in archive['files']:
                data=urllib.request.urlopen(url+'/api/file?name='+name).read()
                assert len(data)>25000
                subprocess.run(['ffmpeg','-loglevel','error','-i','pipe:0','-f','null','-'],input=data,check=True)
            for w in [1380,900,440,360]:
                page.set_viewport_size({'width':w,'height':900})
                page.wait_for_timeout(300)
                width=page.evaluate("document.documentElement.scrollWidth")
                print(w,'width',width,flush=True)
                if w==440:page.evaluate("window.scrollTo(0,0)");page.screenshot(path=str(root/'reports/mobile.png'))
                assert width<=w+1
            browser.close()
            assert not errors,errors[:3]
            assert stats['fps']>=25
    finally:
        p.terminate();p.wait()



