"""Spectral stress test only. Random QPSK OFDM at MP1 / MP11 offsets,
not a protocol encoder or a decoder. Run from work/beta/sim.
NRSC-5-E, SY_SSS_1026, figure 4-3.
"""
import numpy as np
from scipy import signal,fft
from pathlib import Path
fs=768000
n=int(fs*1.51)
t=np.arange(n)/fs
# Deterministic analytical test tones. Identical FM phase in all cases.
dev=57000*np.sin(2*np.pi*1000*t)+6750*np.sin(2*np.pi*19000*t+0.2)+4200*np.cos(2*np.pi*38000*t)
fm=np.exp(2j*np.pi*np.cumsum(dev)/fs)
rng=np.random.default_rng(20270101)
f=np.fft.fftfreq(n)
cic=(np.sinc(f)/np.sinc(f/40))**5
def fixture(label,x):
    y=fft.ifft(fft.fft(x)*cic)*38000
    assert np.abs(y).max()<131071
    np.rint(np.stack([y.real,y.imag],axis=1)).astype('<i4').tofile(label+'.iq')
def sidebands(start):
    # Synthesize complex OFDM with 363.37 Hz spacing and a short cyclic prefix.
    bins=np.arange(start,547)
    bins=np.r_[bins,-bins]
    f=np.zeros((560,2048),dtype='complex128')
    f[:,bins]=1j**rng.integers(0,4,(len(f),len(bins)))
    symbols=fft.ifft(f,axis=1)
    z=np.c_[symbols[:,-112:],symbols].ravel()
    z=signal.resample(z,round(len(z)*fs/744187.5))[:n]
    return z/np.sqrt(np.mean(abs(z)**2))
fixture('analog',fm)
for mode,start in [('mp1',356),('mp11',280)]:
    z=sidebands(start)
    for attenuation in (20,14):
        fixture(mode+'_'+str(attenuation),fm+z*10**(-attenuation/20))
print('peak of analogue input, kHz:',np.max(abs(dev))/1000)
for name in ['channel','guard']:
    h=np.array([int(x,16) for x in Path(name+'.mem').read_text().split()])
    h=(h+131072)%262144-131072
    freq,response=signal.freqz(h/262144,fs=fs,worN=131072)
    response*= (np.sinc(freq/fs)/np.sinc(freq/(40*fs)))**5
    print(name,'-3 dB',freq[np.where(abs(response)<np.sqrt(.5))[0][0]],'Hz')
    for start in [356,280]:
        carriers=np.arange(start,547)*744187.5/2048
        g=np.interp(carriers,freq,abs(response))
        print(start,'mean sideband gain in dB:',10*np.log10(np.mean(g*g)))

