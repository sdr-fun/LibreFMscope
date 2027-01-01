from pathlib import Path
import numpy as np
from scipy import signal
here=Path(__file__).resolve().parents[1]/'rtl'
def mem(name,vals,bits=18):
    (here/(name+'.mem')).write_text(''.join(f'{int(x)&((1<<bits)-1):0{(bits+3)//4}x}\n' for x in np.rint(vals)))
def osc(n):
    phase=np.arange(n)*2*np.pi/n
    return np.rint(32767*np.cos(phase)).astype('int64')*65536 + (np.rint(-32767*np.sin(phase)).astype('int64')&65535)
mem('lo',osc(4096),32)
mem('phase',np.arctan(2.0**-np.arange(19))*2**22/(2*np.pi),22)
# /40 CIC droop compensation and selectivity before /3.
f=np.linspace(0,103,30)
a=(np.sinc(f/(40*768))/np.sinc(f/768))**5
h=signal.firls(111,np.r_[np.repeat(f,2)[1:-1],142,384],np.r_[np.repeat(a,2)[1:-1],0,0],fs=768,weight=[1]*29+[15])
mem('channel',h*262144)
# Parallel diagnostic channel. Identical length and delay for simultaneous
# peak comparison, 90 kHz passband, transition completed before MP1.
f=np.linspace(0,90,30)
a=(np.sinc(f/(40*768))/np.sinc(f/768))**5
h=signal.firls(111,np.r_[np.repeat(f,2)[1:-1],123,384],np.r_[np.repeat(a,2)[1:-1],0,0],fs=768,weight=[1]*29+[15])
mem('guard',h*262144)
for name,taps,fc in [('stereo',321,16.5),('mono',321,14.95),('rds',321,4.35)]:
    mem(name,signal.firwin(taps,fc,fs=256,window=('kaiser',7.9))*262144)
mem('hann',np.hanning(4097)[:-1]*32767,16)
for name,hz in [('channel',768),('guard',768),('stereo',256),('mono',256),('rds',256)]:
    h=np.array([int(x,16) for x in (here/(name+'.mem')).read_text().split()])
    h=((h+131072)%262144-131072)/262144
    fr,amp=signal.freqz(h,fs=hz,worN=65536)
    if hz==768:amp*= (np.sinc(fr/768)/np.sinc(fr/(40*768)))**5
    pb,sb={'channel':(103,142),'guard':(90,123),'stereo':(15,19),'mono':(13.5,16.5),'rds':(2.4,6.4)}[name]
    db=20*np.log10(abs(amp)+1e-12)
    print(name,'passband ripple',np.ptp(db[fr<pb]),'stopband max dB',db[fr>=sb].max())

