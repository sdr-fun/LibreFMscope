"""Exercise station layout, history and hints in a local demo process. No network receiver writes."""
from pathlib import Path
import socket
import subprocess
import tempfile
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1]
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    addr = "127.0.0.1:" + str(sock.getsockname()[1])

with tempfile.TemporaryDirectory(dir=root / "work") as d:
    p = subprocess.Popen([root / "work/preview.exe", "-demo", "-listen", addr], cwd=d)
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True)
            page = browser.new_page(locale="ru-RU", viewport={"width": 1650, "height": 1140})
            errors = []
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.goto("http://" + addr + "/?lang=ru", wait_until="domcontentloaded")
            ready = "()=>current?.demo && !!lastFrame && !$('gainMode').disabled"
            page.wait_for_function(ready)
            # Toggle one weak frequency, including clustered and edge stations.
            for width in [1650, 1300, 1060, 940, 520, 360, 320]:
                page.set_viewport_size({"width": width, "height": 1000})
                page.wait_for_timeout(120)
                result = page.evaluate("""()=>{
                  const saved=scan, db=$('sensitivity').value;
                  $('sensitivity').value=16;
                  let y=[],error=0,compact=0;
                  for(const extra of [[],[104],[102.6,104,104.7,105.3,105.9,107.4],[],[87.5,108]]){
                    const hits=[89.1,89.5,101.5,102.3,102.9,104.4,105,105.7,106.9,107.8,...extra];
                    scan={points:Array.from({length:206},(_,i)=>({freq:(875+i)/10,level:hits.includes((875+i)/10)?-44:-92}))};
                    updateStations();
                    const buttons=[...document.querySelectorAll('#stationList button')];
                    if(buttons.length!==hits.length||buttons.some(b=>b.textContent.includes('dB')))throw Error('missing station');
                    const base=$('stationList').getBoundingClientRect();
                    const scroll=$('stationList').classList.contains('compact');
                    compact+=scroll;
                    const rect=buttons.map(b=>b.getBoundingClientRect());
                    for(const [i,a] of rect.entries()){
                       if(rect.some((b,j)=>j<i&&a.left<b.right&&a.right>b.left&&a.top<b.bottom&&a.bottom>b.top))throw Error('overlap');
                       if(!scroll&&extra.length<2){
                          const target=base.left+(+buttons[i].dataset.mhz-87.5)*base.width/20.5;
                          error=Math.max(error,Math.abs((a.left+a.right)/2-target))
                       }
                    }
                    y.push(document.querySelector('.maininstrument').getBoundingClientRect().top)
                  }
                  scan=saved;$('sensitivity').value=db;updateStations();
                  return [Math.max(...y)-Math.min(...y),error,compact,document.documentElement.scrollWidth]
                }""")
                assert result[0] < .01 and result[3] <= width + 1, (width, result)
                if width >= 1300:
                    assert result[1] < 1 and not result[2], (width, result)
            print("PASS 10/11/16 candidates, fixed height, no overlaps, spectrum alignment")
            page.set_viewport_size({"width": 1650, "height": 1120})
            page.evaluate("()=>scrollTo(0,0)")
            page.locator("#minuteOver").hover()
            tip = page.locator("#scopeHint")
            tip.wait_for(state="visible",timeout=2000)
            assert "0,001 %" in tip.inner_text()
            values = page.evaluate("""()=>{
              const result=[];
              for(const [seconds,over] of [[8,0],[60,1],[60,153],[60,154],[60,256],[60,15360000],[0,0]]){
                 showInstrument({minute:{seconds,over,power:0}},true);
                 result.push([$('minuteCount').textContent,$('sampleNote').textContent,
                  $('minuteOver').textContent,$('minuteOver').classList.contains('warn')])
              }
              return result
            }""")
            assert values[0][0]=="0 мс за 8 с" and "2048000" in "".join(values[0][1].split()), values
            assert values[1][0].startswith("0,004 мс") and values[1][2].startswith("<")
            assert not values[2][3] and values[3][3] and values[4][0]=="1 мс за 60 с"
            assert values[5][2]=="100.00" and values[6][0]=="-" and not values[6][1]
            page.keyboard.press("Escape")
            assert not tip.is_visible()
            page.locator(".metric[data-help=Power]").focus()
            assert "19 кГц" in tip.inner_text()
            page.mouse.move(4,4)
            page.locator("#pilotLine").hover()
            tip.wait_for(state="visible", timeout=2500)
            assert "BS.450-4" in tip.inner_text()
            page.locator("#maskMode").hover()
            page.wait_for_function("() => !$('scopeHint').hidden && $('scopeHint').innerText.includes('ETSI')")
            print("PASS time and sample count, highlight threshold, focus, Escape and standards")
            page.evaluate("()=>scrollTo(0,0)")
            page.wait_for_timeout(500)
            # Insert a bright marker in 14 s of earlier history. Neither a gain
            # change nor a different time scale should erase it.
            page.evaluate("""()=>{
                const plot=bandHistoryPlot;
                plot.clear();
                const data=new Float32Array(2735).fill(-33);
                const now=performance.now();
                for(let t=now-14000;t<=now;t+=40)plot.feed(data,t)
            }""")
            marker = """()=>{const ctx=$('bandWaterfall').getContext('2d');
                const bytes=ctx.getImageData(0,0,1,150).data;
                let n=0;for(let i=0;i<bytes.length;i+=4)if(bytes[i]>200)n++;
                return n}"""
            assert page.evaluate(marker)>90
            page.select_option("#gainMode","manual")
            page.evaluate("""()=>{for(const gain of [8,10,14,21,24,20,19]){
              $('gainDB').value=gain;$('gainDB').dispatchEvent(new Event('input'))
            }}""")
            page.wait_for_function("()=>!gainEdit && $('gainRead').innerText.includes('19')")
            page.evaluate("()=>tune(104.4)")
            page.select_option("#fftMode","8192")
            page.select_option('[data-trace="pan"] select',"mean")
            page.wait_for_timeout(250)
            for value,seconds in [("4",120),("1",30),("2",60),("4",120)]:
                page.select_option("#fallSpeed",value)
                assert page.locator(".ages span").last.text_content()=="−"+str(seconds)
                assert page.evaluate(marker)>36, (value,page.evaluate(marker))
            page.click("#fallEnabled")
            assert not page.locator("#bandWaterfall").is_visible()
            page.click("#fallEnabled")
            assert page.evaluate(marker)>35
            page.select_option("#lang","en")
            page.wait_for_url("**/?lang=en", wait_until="domcontentloaded")
            page.wait_for_function(ready)
            assert page.locator("#fallSpeed").input_value()=="4"
            assert page.evaluate(marker)>35
            page.locator("#minuteOver").hover()
            tip.wait_for(state="visible")
            assert "MPX" in tip.inner_text() and "sample" in tip.inner_text()
            assert not errors,errors[:5]
            print("PASS gain, tuning, FFT, averaging, speed, toggle and language preserve history")
            browser.close()
    finally:
        p.terminate()
        p.wait()
