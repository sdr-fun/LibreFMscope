"""Install the next signed LibreFMscope application or system on the associated receiver.
Run after build/sign.ps1 on the Windows build PC. The receiver verifies the signature.
"""
import json,http.client,sys,time,struct,os
from pathlib import Path
node=os.environ.get('FMSCOPE_HOST','fmscope.local')
def query(path,body=None):
    con=http.client.HTTPConnection(node,timeout=4 if body is None else 240)
    try:
        con.request("GET" if body is None else "POST",path,body,
                    headers={} if body is None else {"Content-Type":"application/octet-stream" if path=="/api/update" else "application/json"})
        res=con.getresponse()
        payload=res.read()
        if res.status!=200:
            raise RuntimeError(f"HTTP {res.status} {payload[:300].decode('utf-8','replace')}")
        return json.loads(payload)
    finally:
        con.close()

if __name__=="__main__":
    pkg=Path(sys.argv[1] if len(sys.argv)>1 else Path(__file__).resolve().parents[1]/"work/LibreFMscope.fmu")
    data=pkg.read_bytes()
    full=data[:8]==b'FMSCOPE2'
    if data[:8] not in (b'FMSCOPE1',b'FMSCOPE2') or not 128<len(data)<=(64 if full else 20)*1024*1024:
        sys.exit("Invalid package format")
    version=struct.unpack_from("<I",data,8)[0]
    old=query("/api/update")
    if old.get('model')!='LibreFMscope' or not old.get('available') or version<old['revision'] or (version==old['revision'] and not (full and old.get('needsSystem'))):
        sys.exit("Expected a newer package and a receiver with SD available")
    if any(c['Active'] or c['Stopping'] for c in query('/api/archive')['channels']):
        sys.exit("Recording active. Stop A/B before updating.")
    if full and not old.get('full'):
        sys.exit("Install a compatible application first")
    before=query('/api/status')
    scan=query('/api/scan')
    if before.get('scanning') or scan.get('scanning') or query('/api/report').get('active') or query('/api/reports').get('writing'):
        sys.exit("A measurement, report save or scan is in progress")
    rx=query('/api/receiver')
    settings={k:rx[k] for k in ('mode','db','threshold')}
    original=before['freq']
    interval=scan.get('interval_seconds',0)
    print("Current RX",original,settings,"scan interval",interval,flush=True)
    print("Applying signed system" if full else "Applying signed app",version,flush=True)
    result=query("/api/update",data)
    if not result.get('restarting') or result['revision']!=version:
        sys.exit("Unexpected response from receiver")
    for _ in range(90 if full else 45):
        time.sleep(2)
        try:
            info=query('/api/update')
            if info['revision']==version and not (full and info.get('needsSystem')):
                st=query("/api/status")
                if st.get('streaming') and not st.get('demo') and not st.get('error'):
                    print("Verified revision",version,f"live at http://{node}/")
                    break
        except (OSError,ValueError,http.client.HTTPException,RuntimeError):
            pass
    else:
        sys.exit("Restart not confirmed. Inspect receiver status and UART.")
    if st.get('scanning') or query('/api/report').get('active'):
        sys.exit("Updated. Receiver in use, saved settings not restored")
    query('/api/receiver',json.dumps(settings))
    if abs(st['freq']-original)>.001:
        query('/api/tune',json.dumps({'mhz':original}))
    if interval:
        query('/api/scan-settings',json.dumps({'interval_seconds':interval}))
    time.sleep(2)
    after=query('/api/status')
    actual=query('/api/receiver')
    assert after['streaming'] and not after['error'] and abs(after['freq']-original)<.001, 'Check receiver tuning'
    assert actual['mode']==rx['mode'] and actual['threshold']==rx['threshold'] and (rx['mode']!='manual' or actual['db']==rx['db']), 'Check RX1 settings'
    print("Receiver settings restored and verified")

