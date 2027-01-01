"""Independent quadrature discrimination on the 768 ksample/s extracted channels.
For the 60 s match use [1,61) to allow full settling. Also evaluate all whole-second
sliding windows after 1 s warm-up, and alternative filter bandwidths."""
import numpy as np,sys,json
from pathlib import Path
from scipy import signal,fft
root=Path(__file__).resolve().parents[1]
folder=Path(sys.argv[1])
fs=768000; f2=256000
def coeff(file):
 x=np.array([int(k,16) for k in (root/'rtl'/file).read_text().split()])
 return (x-(x>=131072)*262144)/262144.
c=coeff("channel.mem")
n=np.arange(4096)
fr=np.fft.fftfreq(4096)*fs
Hc=(np.sinc(fr/fs)/np.sinc(fr/30720000))**5
cic=np.roll(fft.ifft(Hc).real,2048)[2048-79:2048+80]
eff=np.convolve(c,cic)
ref=max(abs(fft.rfft(eff,fs)))
bw3=np.argmax(abs(fft.rfft(eff,fs))<ref*np.sqrt(.5))
print('Equivalent channel -3 dB half-band (Hz)',bw3,flush=True)
def summarize(z):
 power=np.mean(z.reshape(-1,f2)**2,axis=1)
 amps=10*np.log10(2*np.convolve(power,np.ones(60)/60,'valid')/19000**2)
 peaks=abs(z[:60*f2]);ts=int(np.argmax(peaks))
 top=peaks[ts]
 return dict(mpx=round(float(amps[0]),4),mpxMin=round(float(min(amps)),4),mpxMax=round(float(max(amps)),4),
     rms=round(float(np.sqrt(power[:60].mean()))/1e3,4),peak=round(float(top)/1e3,4),peakTime=round(1+ts/f2,8),
     over75=int((peaks>75000).sum()),percent=round(float((peaks>75000).mean()*100),7),
     over77=int((peaks>77000).sum()),over100=int((peaks>100000).sum()),p9999=round(float(np.partition(peaks,-1536)[-1536])/1e3,3))
def discrim(x,h):
 a=signal.oaconvolve(x,h.astype('f4'),'same')
 v=a[::3].astype('c16')
 return np.angle(v*np.roll(v.conj(),1))*(f2/(2*np.pi)),abs(v)
def highpass(v):
 return signal.lfilter([.99995,-.99995],[1,-.99995],v)
def measure(target,mode):
 x=np.memmap(folder/f"{target}.cf32",dtype='c8',mode='r')
 if mode=='scope':h=eff
 else:h=signal.firwin(385,mode*1000,fs=fs,window=('kaiser',8))
 # 1 s before, 76 s measured, then spare samples at end.
 raw=[];mag=[]
 for start in range(0,77,5):
    stop=min(77,start+5)
    b=max(start*fs-3000,0)
    dv,m=discrim(x[b:stop*fs+3000],h)
    begin=(start*fs-b)//3;end=begin+(stop-start)*f2
    raw.append(dv[begin:end]);mag.append(m[begin:end].astype('f4'))
 raw=np.concatenate(raw);mag=np.concatenate(mag)
 dc=raw[f2:f2*61].mean()
 v=highpass(raw)[f2:]
 ans=summarize(v)
 u=mag[f2:61*f2]
 ans.update(offsetHz=round(float(dc),2),rf=round(float(10*np.log10((u*u).mean())),2),amRms=round(float(100*u.std()/u.mean()),3))
 if mode=='scope':
    v.astype('f4').tofile(folder/f'{target}.ref')
    # Spectral bins on ±384 kHz, averaged over 60 s, including the adjacent stations.
    ps=np.zeros(768)
    for k in range(1,61):
      y=x[fs*k:fs*(k+1)].reshape(1000,768)
      ps+=(abs(fft.fft(y*np.hanning(768).astype('f4'),axis=1))**2).mean(axis=0)/(.375*768**2*60)
    p=10*np.log10(np.maximum(np.fft.fftshift(ps),1e-14))
    p.astype('<f8').tofile(folder/f'{target}.bins')
    ans['contrast']=round(float(10*np.log10(np.mean(10**(p[304:464]/10)))-np.median(np.r_[p[44:184],p[584:724]])),2)
    if target==96900000:
      for w in (60,80,90):
         ans['wantedNeighbor'+str(w)]=round(float(10*np.log10(sum(10**(p[384-w:384+w]/10))/sum(10**(p[184-w:184+w]/10)))),3)
      ans['envelopeBelow50']=round(float((u<.5*u.mean()).mean())*100,6)
      ov=abs(v[:60*f2])>75000
      if ov.any():ans['meanEnvelopeAt75']=round(float(u[ov].mean()/u.mean()),4)
      # Optional post-demodulation LPF, no de-emphasis. Reference only.
      for cutoff in [60000,100000]:
        flt=signal.firwin(193,cutoff,fs=f2,window=('kaiser',8))
        low=signal.oaconvolve(v,flt,'same')
        ans['post'+str(cutoff)]=summarize(low)
 return ans
res={}
for target,mode in [(96900000,'scope'),(96900000,100),(96900000,90),(96900000,110),(96900000,120),(96100000,'scope'),(96700000,'scope'),(107100000,'scope')]:
 k=str(target)+'_'+str(mode)
 ans=measure(target,mode)
 print(k,ans,flush=True)
 res[k]=ans
 (folder/'independent.json').write_text(json.dumps(res,indent=2))

