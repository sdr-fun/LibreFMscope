"""Read numeric MPX measurements from the receiver. No tuning, no audio storage."""
import http.client,json,struct,time,os
import numpy as np
from pathlib import Path
node=os.environ.get('FMSCOPE_HOST','fmscope.local')
def query(path,body=None):
    con=http.client.HTTPConnection(node,timeout=4)
    try:
        con.request('GET' if body is None else 'POST','/api/'+path,None if body is None else json.dumps(body),headers={'Content-Type':'application/json'})
        res=con.getresponse()
        j=json.loads(res.read())
        if res.status!=200:raise RuntimeError(j)
        return j
    finally:
        con.close()
def read(seconds=5,expect=None):
    c=http.client.HTTPConnection(node,timeout=5)
    c.request('GET','/api/frames?fft=8192')
    r=c.getresponse()
    assert r.status==200
    win=np.hanning(8192)
    cols=[]
    locked=[]
    deadline=time.monotonic()+seconds
    rx=query('receiver')
    first=None
    try:
        while time.monotonic()<deadline:
            n,h=struct.unpack('<II',r.read(8))
            s=json.loads(r.read(h)); rest=r.read(n-h-8)
            m=s['measurements']
            if expect is not None and abs(s['freq']-expect)>.001:raise RuntimeError("Tuning changed")
            if first is None:first=s
            if s['freq']!=first['freq']:break
            fpga=None
            for i in range(10):
                items=struct.unpack_from('<H',rest,0)[0]
                if i==2:fpga=np.frombuffer(rest,dtype='<i2',offset=2,count=items)/128
                rest=rest[2+2*items:]
            if len(rest)!=16384 or len(fpga)!=300:continue
            v=np.frombuffer(rest,dtype='<i2').astype(float)*256000/65536
            spec=np.fft.rfft((v-v.mean())*win)*2/win.sum()/75000
            p=20*np.log10(np.maximum(1e-14,np.abs(spec)))
            # Remove n times each frame's measured 19 kHz phase. A pilot-locked
            # spur survives the complex average even if frame starts wander.
            if p[608]>-30:
                n=np.arange(1,6)
                locked.append(spec[n*608]*np.exp(-1j*n*np.angle(spec[608])))
            def peaks(x,k):return [float(np.max(x[int(round(a*k))-1:int(round(a*k))+2])) for a in range(1,6)]
            cols.append([m['power_dbfs'],m['dev_peak_khz'],*peaks(p,608),*peaks(fpga,19*299/100)])
    finally:
        c.close()
    if not cols:raise RuntimeError('No valid samples')
    x=np.array(cols)
    print(first['freq'],rx['mode'],rx['db'],'frames',len(x),'ADC clips during test',s['clips']-first['clips'],flush=True)
    print('Median RF dBFS, peak kHz, independent 8192, FPGA 2048 (19/38/57/76/95 kHz, dB re 75k):',np.median(x,axis=0).round(2).tolist(),flush=True)
    print('Quietest tenth:',np.median(x[x[:,1]<=np.quantile(x[:,1],.10)],axis=0).round(2).tolist(),flush=True)
    if len(locked)>=30:
        h=np.asarray(locked)
        avg=h.mean(axis=0)
        coh=np.abs((h/np.maximum(np.abs(h),1e-14)).mean(axis=0))
        print('Pilot reference frames',len(h))
        print('Coherent dB re 75 kHz',np.round(20*np.log10(np.maximum(1e-14,np.abs(avg))),2).tolist())
        print('Phase concentration 0...1',np.round(coh,5).tolist())
        print('Relative phase (cosine, degrees)',np.round(np.angle(avg,deg=True),2).tolist())
if __name__=="__main__":read()
