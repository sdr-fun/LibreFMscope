"""Run the new static web assets inside a disposable Edge test against the live receiver. No tuning."""
from onboard import measure,root,url
from playwright.sync_api import sync_playwright
import json
with sync_playwright() as pw:
    browser=pw.chromium.launch(channel='msedge',headless=True)
    page=browser.new_page(viewport={'width':1580,'height':1050})
    errors=[]
    page.on('pageerror',lambda e: errors.append(str(e)))
    page.on('console',lambda e: errors.append(e.text) if e.type=='error' and '404' not in e.text else None)
    page.goto(url+'api/status',wait_until='domcontentloaded')
    web=root/'sw/web'
    html=(web/'index.html').read_text(encoding='utf-8')
    html=html.replace('<link rel="stylesheet" href="/panel.css">','<style>'+(web/'panel.css').read_text(encoding='utf-8')+'</style>')
    html=html.replace('<script src="/live.js"></script>','<script>'+(web/'live.js').read_text(encoding='utf-8')+'</script>')
    page.set_content(html,wait_until='domcontentloaded')
    page.wait_for_timeout(8000)
    print('live',page.locator('#status').inner_text(),page.locator('#fps').inner_text(),errors[:3],flush=True)
    print(page.locator('#stationList').inner_text(),flush=True)
    page.screenshot(path=root/'reports/live11.png',full_page=True)
    stats=measure(page,15)
    print(stats,flush=True)
    print('errors',errors[:4])
    assert not errors and not stats['demo'] and stats['fps']>=25
    browser.close()

