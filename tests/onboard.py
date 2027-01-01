"""Measure rendered frames in Edge on the receiver. No tuning or archive commands."""
import json,os
import sys
from pathlib import Path
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parents[1]
url = 'http://'+os.environ.get('FMSCOPE_HOST','fmscope.local')+'/'
def measure(page, seconds, demo=False):
    page.wait_for_function("() => typeof current !== 'undefined' && !!current", timeout=12000)
    state = page.evaluate("()=>({demo:current.demo, error:current.error})")
    if state['demo'] != demo:
        raise RuntimeError("Unexpected DEMO flag, refusing measurement")
    if state['error']:
        raise RuntimeError(state['error'])
    page.wait_for_function("()=>current.streaming && !!lastFrame", timeout=10000)
    page.wait_for_timeout(2000)
    return page.evaluate("""async duration=>{
        let start=performance.now(), prev=start, last=lastFrame, n=0, gap=0;
        let over=current.overruns, clip=current.clips, seq=current.measurements.frame_seq;
        // A retune creates a new DSP with a fresh frame counter. Track
        // progress only within each tuning and report all resets separately.
        let error='', scan=false, steps=0, resets=0, freq=current.freq, tunes=[freq];
        while(performance.now()-start < duration*1000){
            await new Promise(requestAnimationFrame);
            if(current.error) error=current.error;
            if(current.scanning) scan=true;
            const now=performance.now();
            gap=Math.max(gap, now-prev);
            if(lastFrame!==last){
                last=lastFrame;prev=now;n++;
                const next=current.measurements.frame_seq;
                if(current.freq!==freq){freq=current.freq;tunes.push(freq)}
                else if(next<seq)resets++;
                else steps+=next-seq;
                seq=next;
            }
        }
        let elapsed=(performance.now()-start)/1000;
        return {demo:current.demo, seconds:elapsed, rendered:n, fps:n/elapsed, 
          max_wait_ms:Math.round(gap), overruns:current.overruns-over, clips:current.clips-clip,
          frame_difference:steps, resets, tunes, scan, error};
    }""", seconds)

def main():
    errors = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="msedge", headless=True)
        page = browser.new_page(viewport={"width":1500, "height":1020})
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.goto(url, wait_until="domcontentloaded", timeout=12000)
        data = measure(page, 60)
        data['page_errors'] = errors
        browser.close()
    out = root/'reports'/'onboard.json'
    out.parent.mkdir(exist_ok=True)
    data['passed'] = (data['fps'] >= 25 and data['overruns'] == 0 and not errors
                      and not data['demo'] and not data['error'] and not data['scan']
                      and data['frame_difference'] > 0 and not data['resets'])
    result = json.dumps(data, ensure_ascii=False, indent=2)
    out.write_text(result, encoding="utf-8")
    print(result)
    return 0 if data['passed'] else 1

if __name__ == '__main__':
    sys.exit(main())

