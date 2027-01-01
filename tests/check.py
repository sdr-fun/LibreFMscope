import numpy as np
x=np.fromfile('work/samples.bin','<i2').reshape(-1,2).astype(float)
m,h=x[-20484:-4].T*256000/65536
def tone(x,f,fs):
    return round(abs(np.mean(x*np.exp(-2j*np.pi*f*np.arange(len(x))/fs)))*2,2)
print("MPX amplitudes",[(f,tone(m,f,256000)) for f in [1000,3000,19000,37000,39000,57000]])
print("pilot / RDS peak",np.mean(h[6::16]),np.mean(h[7::16]),np.mean(h[14::16]),np.mean(h[15::16]))
sm=h[::4]
df=2*h[1::4]/np.sinc(38000/256000)
l,r=(sm+df)/2,(sm-df)/2
for i,y in enumerate([l,r,h[2::8],h[3::8]]):
    fs=64000 if i<2 else 32000
    print(['L','R','A','B'][i],[(f,tone(y,f,fs)) for f in [1000,2000,3000,4000]])
b=np.fromfile('work/spectra.bin','<u4')
for z,hz in [(b[:4096],7500),(b[4096:6144],375),(b[6144:],125)]:
    k=np.argsort(z)[-7:]
    print('FFT',[(int(i)*hz,int(z[i])) for i in k])
assert 6450<tone(m,19000,256000)<6900
assert tone(l,1000,64000)>17000 and tone(l,3000,64000)<1200
assert tone(r,3000,64000)>11500 and tone(r,1000,64000)<1200
assert tone(h[2::8],2000,32000)>30500 and tone(h[3::8],4000,32000)>21500
assert abs(2*np.sqrt(float(b[6144+152]))*256000/65536-tone(m,19000,256000))<20
for f in [6650000,-8950000,10150000]:
    k=round(f/7500)%4096
    assert b[k-6:k+6].max()>1000000

