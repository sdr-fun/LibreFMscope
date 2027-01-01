#!/usr/bin/env python3
"""Design 128-tap AD9361 RX/TX FIR for 768000 S/s DEC/INT 4.
Requires scipy on BUILD HOST ONLY. Does not run on SDR.
"""
from pathlib import Path
import numpy as np
from scipy.signal import remez, freqz

out_dir=Path(__file__).resolve().parents[1]/'filters'
fs_pre=3_072_000
n=128
fs_out=768_000
pass_edge=135_000
stop_edge=225_000
# Equiripple 128 taps; 3.072 MHz FIR input, 768 kSPS output
h=remez(n,[0,pass_edge,stop_edge,fs_pre/2],[1,0],weight=[1,25],fs=fs_pre,maxiter=150)
# Signed 16-bit Q15; saturate coefficients only (no normalization overflow)
h/=sum(h)
q=np.rint(h*32767).astype(np.int32)
if max(abs(q))>32767: raise RuntimeError('coefficient overflow')
# adjust DC gain after quantization without breaking symmetry (if needed)
correction=int(32767-q.sum())
q[n//2-1]+=correction//2
q[n//2]+=correction-correction//2
assert max(abs(q))<=32767
assert q.sum()==32767
w,H=freqz(q/32767,worN=32768,fs=fs_pre)
db=20*np.log10(np.maximum(1e-12,np.abs(H)))
pass_db=db[w<=pass_edge]
stop_db=db[w>=stop_edge]
print('taps', n,'sum',q.sum(),'pass ripple peak', np.max(np.abs(pass_db)),'stop max dB',np.max(stop_db))
print('ADJACENT 200k OFFSET (CW only)',db[np.argmin(abs(w-200000))], 'dB; NOT a GOST/adjacent modulated-signal test')
if np.max(np.abs(pass_db))>0.12 or np.max(stop_db)>-60:
 raise RuntimeError('filter fails ripple or stopband budget')
lines=[
'# LibreFM Monitor: 768000 samples/s, RX FIR decimation 4; TX interpolation 4',
'# Input sample rate before RX FIR = 3072000 S/s',
'# FIR pass <=135 kHz, stop >=225 kHz. TX path is not activated for transmit.',
'# Each pair is TX coefficient, RX coefficient; Q15 signed 16-bit.',
'RX 3 GAIN -6 DEC 4',
'TX 3 GAIN 0 INT 4',
]
lines += [f'{v},{v}' for v in q]
(out_dir/'fm768k_dec4.ftr').write_text('\n'.join(lines)+'\n',encoding='ascii')
with (out_dir/'fm768k_response.csv').open('w') as f:
 f.write('frequency_hz,attenuation_db\n')
 for idx in range(0,len(w),32): f.write(f'{w[idx]:.1f},{db[idx]:.4f}\n')
