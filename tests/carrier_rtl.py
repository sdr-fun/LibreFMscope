"""Run in the same disposable Verilator directory as tests/pilot.py."""
from pathlib import Path
import numpy as np
import subprocess
sample_rate=30720000
t=np.arange(120*(8192+1024))/sample_rate
for base,offset in [(6650000,2160),(6650000,-2160),(-8650000,450),(7250000,0)]:
    z=350*np.exp(1j*(2*np.pi*(base+offset)*t+6890/19000*np.sin(2*np.pi*19000*t)))
    np.rint(np.c_[z.real,z.imag]).astype('<i2').tofile('check.adc')
    subprocess.run([str(Path('iq_rtl.exe').resolve()),str(base)],check=True)
    words=np.fromfile('check.mpx','<i2')[::2].astype(float)*256000/65536
    mean=words[-8192:].mean()
    print(f'NCO {base}, injected {offset:+} Hz, discriminator mean {mean:+.3f} Hz',flush=True)
    assert abs(mean-offset)<.25
