"""Exercise the sender form in a local demo with a mock status API.
No radio tuning, multicast, audio capture, or remote settings changes.
"""
from pathlib import Path
import tempfile, subprocess, socket
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0))
    addr="127.0.0.1:"+str(sock.getsockname()[1])
with tempfile.TemporaryDirectory(dir=root/'work') as folder:
    p=subprocess.Popen([root/'work/preview.exe','-demo','-listen',addr],cwd=folder)
    try:
        with sync_playwright() as pw:
            browser=pw.chromium.launch(channel="msedge",headless=True)
            page=browser.new_page(locale='ru-RU',viewport={'width':1450,'height':1000})
            errors=[]
            page.on("pageerror",lambda e: errors.append(str(e)))
            requests=[]
            polls=[]
            state=dict(enabled=False,name='LibreFMscope',channel=9126,ptime=5)
            def handle(route):
                req=route.request
                if req.method=='POST':
                    submitted=req.post_data_json
                    requests.append(submitted)
                    if submitted['name']=='Busy':
                        return route.fulfill(status=409,json={'error':'Port unavailable'})
                    state.update(submitted)
                else:
                    polls.append(1)
                route.fulfill(json=dict(config=state,running=state['enabled'],error='',available=True,
                    packets=13367,buffer_ms=92,pcm=True,worst_us=8201,resyncs=0,gaps=3 if state['ptime']==1 else 0,
                    underflows=1,overflows=0,queue_lost=2,late=2,
                    errors=0,p99_us=200,announcements=10))
            page.route("**/api/aoip",handle)
            def visit(lang):
                page.goto("http://"+addr+"/?lang="+lang,wait_until='domcontentloaded')
                page.wait_for_function("() => current?.demo && !!lastFrame && $('txChannel').value!==''")
                page.click('#aoip summary')
            visit('ru')
            page.check('#txOn')
            page.fill('#txChannel','32768')
            assert not page.locator('#txForm').evaluate('e=>e.checkValidity()')
            page.fill('#txChannel','12345')
            assert '239.192.48.57:5004' in page.inner_text('#txInfo')
            page.fill('#txName','Приемник')
            assert '16 / 15' in page.inner_text('#txInfo') and not page.locator('#txForm').evaluate('e=>e.checkValidity()')
            page.locator('#txForm').evaluate('e=>e.requestSubmit()')
            page.wait_for_timeout(150)
            assert not requests
            page.fill('#txName',' Студия 1 ')
            before=len(polls)
            page.wait_for_timeout(3850)
            assert len(polls)>before and page.input_value('#txName')==' Студия 1 '
            page.click('#txApply')
            page.wait_for_function("()=>$('txState').textContent.includes('Студия 1') && !$('txStatus').hidden")
            assert requests==[dict(enabled=True,name='Студия 1',channel=12345,ptime=5)]
            assert page.inner_text('#txBuffer')=='92 мс' and page.locator('#txSdp').is_visible()
            assert '200 / 8201' in page.locator('#txLate').get_attribute('title')
            page.fill('#txName','Busy')
            page.click('#txApply')
            page.wait_for_function("()=>$('txError').textContent.includes('Port unavailable')")
            assert page.input_value('#txName')=='Busy' and state['name']=='Студия 1'
            page.select_option('#txProfile','1')
            page.fill('#txName','Приемник 12')
            page.click('#txApply')
            page.wait_for_function("()=>$('txState').textContent.includes('Приемник 12')")
            assert requests[-1]==dict(enabled=True,name='Приемник 12',channel=12345,ptime=1)
            visit('en')
            assert page.input_value('#txName')=='Приемник 12' and page.input_value('#txProfile')=='1'
            assert '92 ms'==page.inner_text('#txBuffer')
            assert page.locator('#txBreakdown').is_visible()
            assert 'Queue drops' in page.inner_text('#txBreakdown') and '2' in page.inner_text('#txBreakdown')
            for w in [1250,1000,820,450,360,320]:
                page.set_viewport_size(dict(width=w,height=880))
                # Let ResizeObserver update the canvases before checking overflow.
                page.evaluate("()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>r())))")
                assert page.evaluate('document.documentElement.scrollWidth')<=w+1,(w,page.evaluate(
                    """()=>[...document.querySelectorAll('body *')].filter(e=>e.getBoundingClientRect().right>innerWidth+1).slice(0,10).map(e=>[e.id,e.className,e.getBoundingClientRect().right])"""))
            page.uncheck('#txOn')
            page.click('#txApply')
            page.wait_for_function("()=>$('txStatus').hidden && !$('txApply').disabled")
            assert not page.locator('#txBreakdown').is_visible()
            assert not state['enabled'] and not page.locator('#txSdp').is_visible()
            assert not errors,errors[:3]
            print('PASS channel, multicast address, UTF-8 bytes, polling while editing, errors, 5/1 ms, RU/EN and disable')
            browser.close()
    finally:
        p.terminate()
        p.wait()
