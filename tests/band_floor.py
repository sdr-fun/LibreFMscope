"""Passive diagnostic. Only fetch the public status, receiver and FFT streams."""
import http.client
import json
import struct
import sys
import numpy as np

def measure(host, count):
    def get(api):
        c = http.client.HTTPConnection(host, timeout=6)
        c.request("GET", "/api/" + api)
        data = json.loads(c.getresponse().read())
        c.close()
        return data

    rx = get("receiver")
    c = http.client.HTTPConnection(host, timeout=6)
    c.request("GET", "/api/frames?fft=2048")
    r = c.getresponse()
    assert r.status == 200
    db = np.zeros((count, 2735))
    for j in range(count):
        n, h = struct.unpack("<II", r.read(8))
        st = json.loads(r.read(h))
        assert not st['demo'] and st['streaming']
        b = r.read(n-h-8)
        assert struct.unpack_from("<H", b)[0] == db.shape[1]
        db[j] = np.frombuffer(b,dtype="<i2",offset=2,count=db.shape[1])/128
    c.close()
    assert rx == get("receiver"), "gain settings changed, repeat"
    print("Frames", count, "RF", rx["mode"], rx["db"], "dB")
    print({k:st[k] for k in ("sample_rate","rx_bandwidth_hz","fir_enabled","fir_status","clips")})
    p = 10*np.log10(np.where(db < -110,0,10**(db/10)).mean(axis=0))
    zero = 100*(db < -110).mean(axis=0)
    y = np.maximum(db, -96)
    for i in range(1,len(y)):
        y[i] = y[i-1]+np.where(y[i]>y[i-1]+9,.55,.16)*(y[i]-y[i-1])
    filtered = y[len(y)//10:].mean(axis=0)
    f = 97.75 + (np.arange(2735)-1367)*.0075
    print("MHz range    p20(raw power) median  p20(plot)  median zeros (%)")
    for low,high in [(87.5+i*.5,88+i*.5) for i in range(41)] + [(97.25,98.25),(96.75,98.75)]:
        k = (f>=low)&(f<high)
        print(f"{low:6.2f}-{high:6.2f} {np.percentile(p[k],20):7.2f} {np.median(p[k]):8.2f} {np.percentile(filtered[k],20):9.2f} {np.median(zero[k]):10.2f}")

if __name__ == "__main__":
    measure(sys.argv[1] if len(sys.argv)>1 else 'fmscope.local',640)

