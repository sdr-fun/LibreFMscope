"""Independent 19 kHz only regression using the Verilated ADC->MPX pipeline.
Run in a separate folder containing iq_rtl.exe (tests/compile.py) and rtl/*.mem.
No recorded signal, network connection or radio hardware is used.
"""
from pathlib import Path
import numpy as np
import subprocess
fs=30720000
base=3750000
n=120*(8192+1024)
t=np.arange(n)/fs
win=np.hanning(8192)
def measure(x):
    x=x[-8192:]
    assert len(x)==8192
    a=np.abs(np.fft.rfft(win*(x-x.mean())))*2/win.sum()
    kk=np.arange(1,6)*608
    return np.round(20*np.log10(np.maximum(a[kk],1e-8)/75000),1)
print("19 / 38 / 57 / 76 / 95 kHz, dB re 75 kHz",flush=True)
for level,hz in [(400,0),(200,0),(400,1500),(200,1500),(1200,0)]:
    z=level*np.exp(1j*(2*np.pi*(base+hz)*t+(6890/19000)*np.sin(2*np.pi*19000*t)))
    np.rint(np.c_[z.real,z.imag]).astype('<i2').tofile('check.adc')
    subprocess.run([str(Path('iq_rtl.exe').resolve()),str(base)],check=True)
    words=np.fromfile('check.mpx','<i2')[::2].astype(float)*256000/65536
    fir=np.fromfile('check.fir','<i4').reshape(-1,2)
    bb=fir[:,0]+1j*fir[:,1]
    soft=np.angle(bb[1:]*np.conj(bb[:-1]))*256000/(2*np.pi)
    print(f'ADC {level} offset {hz}: Verilog {measure(words)} reference decoder {measure(soft)}',flush=True)
    assert abs(measure(words)[0]+20.74)<.5

