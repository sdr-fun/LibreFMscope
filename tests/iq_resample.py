"""Adapt full-band IQ16 at 25 MHz to 30.72 MHz, then feed fixed-point NCO/CIC.
Only for recordings verified using iq_extract.py. Keep first 160 ms as RTL fixture.
"""
import numpy as np,subprocess,sys,time,json
from scipy import fft
from pathlib import Path
src=Path(sys.argv[1])
out=Path(sys.argv[2]).resolve()
target=int(sys.argv[3])
meta=json.loads((out/'source.json').read_text())
assert src.stat().st_size==meta['physical_bytes']+44
n=150000;m=184320;hop=100000;left=30720
taper=np.sin(.5*np.pi*np.arange(25000)/25000)**2
win=np.r_[taper,np.ones(hop),taper[::-1]].astype('f4')*(m/n/16)
st=time.monotonic();rails=0
count=meta['input_samples']
with src.open("rb") as f,subprocess.Popen([out/'ddc.exe',str(target-meta['center']),out/f'{target}.cic'],stdin=subprocess.PIPE,cwd=out) as job:
 f.seek(44)
 def read(c):return np.frombuffer(f.read(4*c),'<i2').astype('f4').view('c8')
 cache=np.r_[np.zeros(25000,'c8'),read(25000)]
 for p in range(0,count,hop*40):
    N=min(40,(count-p)//hop)
    samples=np.concatenate([cache,read(N*hop)])
    if len(samples)<N*hop+50000:samples=np.pad(samples,(0,N*hop+50000-len(samples)))
    cache=samples[-50000:].copy()
    a=fft.fft(np.lib.stride_tricks.sliding_window_view(samples,n)[::hop]*win,axis=1,workers=6,overwrite_x=True)
    b=np.zeros((N,m),'c8');b[:,:n//2]=a[:,:n//2];b[:,-n//2:]=a[:,-n//2:]
    z=fft.ifft(b,axis=1,workers=6,overwrite_x=True)[:,left:-left].view('f4')
    np.rint(z,out=z);rails+=np.count_nonzero((z>=2047)|(z<=-2048))
    np.clip(z,-2048,2047,out=z)
    x=z.astype('<i2')
    if not p:x.tofile(out/'check.adc')
    job.stdin.write(x)
    if p%(50*40*hop)==0:print('input s',p/25e6,'elapsed',round(time.monotonic()-st,1),flush=True)
 job.stdin.close();assert job.wait()==0
print('ADC rails after conversion',rails,'CIC frames',(out/f'{target}.cic').stat().st_size//8)

