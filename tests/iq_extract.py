"""Extract requested FM channels from the user's IQ16 WAV via overlapped Fourier resampling.
Use the physical payload length for a verified modulo-2**32 RIFF overflow.
"""
from pathlib import Path
import numpy as np, struct,sys,time,json
from scipy import fft
src=Path(sys.argv[1])
out=Path(sys.argv[2])
out.mkdir(exist_ok=True,parents=True)
targets=list(map(int,sys.argv[3:]))
fc=int(src.name.split('_')[1].split('Hz')[0])
N=150000; M=4608; hop=100000; end=768
size=src.stat().st_size
st=time.monotonic()
with src.open("rb") as f:
 h=f.read(44)
 riff,rlen,wave,fmt,fmtlen,pcm,ch,fs,rate,align,bits,tag,dlen=struct.unpack('<4sI4s4sIHHIIHH4sI',h)
 assert (riff,wave,fmt,fmtlen,pcm,ch,fs,rate,align,bits,tag)==(b'RIFF',b'WAVE',b'fmt ',16,1,2,25000000,100000000,4,16,b'data')
 assert rlen==(size-8)%2**32 and dlen==(size-44)%2**32 and (size-44)%4==0
 count=(size-44)//4
 assert count%hop==0
 info=dict(fs=fs,center=fc,input_samples=count,header_bytes=dlen,physical_bytes=size-44,duration=count/fs,targets=targets)
 print(info,flush=True)
 fds=[(out/f'{t}.cf32').open('wb') for t in targets]
 taper=np.sin(.5*np.pi*np.arange(25000)/25000)**2
 win=np.r_[taper,np.ones(hop),taper[::-1]].astype('f4')*(M/N/32768)
 grid=np.rint(np.fft.fftfreq(M)*M).astype(int)
 def read(n):
    raw=np.frombuffer(f.read(4*n),'<i2')
    global rails,ext
    rails+=int(np.sum((raw==32767)|(raw==-32768)))
    if len(raw):ext=max(ext,int(raw.max()),-int(raw.min()))
    return raw.astype('f4').view('c8')
 rails=0;ext=0
 cache=np.r_[np.zeros(25000,'c8'),read(25000)]
 for p in range(0,count,hop*40):
    n=min(40,(count-p)//hop)
    samples=np.concatenate([cache,read(n*hop)])
    if len(samples)<n*hop+50000:samples=np.pad(samples,(0,n*hop+50000-len(samples)))
    cache=samples[-50000:].copy()
    spec=fft.fft(np.lib.stride_tricks.sliding_window_view(samples,N)[::hop]*win,axis=1,workers=4,overwrite_x=True)
    time0=p//hop*3072
    for target,fd in zip(targets,fds):
        dif=target-fc
        shift=round(dif/1000)*1000
        z=fft.ifft(spec[:,(grid+shift*6//1000)%N],axis=1,workers=3,overwrite_x=True)[:,end:-end].ravel()
        z*=np.exp((-2j*np.pi*(dif-shift)/768000)*((np.arange(len(z))+time0)%768000)).astype('c8')
        z.tofile(fd)
    if p%(50*40*hop)==0:print('input s',p/fs,'elapsed',round(time.monotonic()-st,1),flush=True)
 for fd in fds:fd.close()
 info.update(rails=rails,max_abs=ext)
 print(info,flush=True)
 (out/'source.json').write_text(json.dumps(info,indent=2))

