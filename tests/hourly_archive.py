"""Observe one physical 60 minute rollover. Read-only and metadata only.

Choose an already running A or B with --channel. The checker does not trigger
tuning, recording or deletion and does not create local copies of the broadcast.
"""
import argparse, datetime, json, shutil, subprocess, time, urllib.parse, http.client

parser=argparse.ArgumentParser()
parser.add_argument('--host',default='fmscope.local')
parser.add_argument('--channel',choices=['A','B'],default='A')
parser.add_argument('--timeout',type=int,default=3650)
args=parser.parse_args()
def request(path,method="GET",headers=None):
    con=http.client.HTTPConnection(args.host,timeout=6)
    try:
        con.request(method,path,headers=headers or {})
        r=con.getresponse()
        return r.status,r.headers,r.read(65536)
    finally:
        con.close()
def read():
    code,_,data=request('/api/archive')
    assert code==200
    a=json.loads(data)
    assert a["segment_seconds"]==3600
    ch=a['channels'][ord(args.channel)-65]
    assert ch['Active'] and not ch['Stopping'] and not ch['Error']
    part,=[name for name in a['locked'] if '_'+args.channel+'_' in name]
    return a,ch,part
a,ch,first=read()
initial=set(a["files"])
folder,number=first.split('/')
nextpart=folder+'/%04d.mp3'%(int(number.split('.')[0])+1)
freq=ch['Freq']
end=time.monotonic()+args.timeout
print('Observing recording',args.channel,freq,'at',ch['Seconds'],'seconds',flush=True)
while time.monotonic()<end:
    a,ch,now=read()
    assert ch['Freq']==freq and ch['Dropped']==0
    assert initial<=set(a["files"])
    if now!=first:
        assert now==nextpart and first not in a['locked']
        break
    time.sleep(.5 if ch['Seconds']%3600>3585 or ch['Seconds']%3600<10 else 5)
else:
    raise TimeoutError('No segment rollover')
print('Next part locked',ch['Seconds'],'s, previous part closed, drops',ch['Dropped'],flush=True)
path='/api/file?'+urllib.parse.urlencode(dict(name=first))
code,headers,_=request(path,'HEAD')
size=a['sizes'][first]
assert code==200 and int(headers['Content-Length'])==size and headers['Content-Type']=='audio/mpeg'
assert 35998000<=size<=36006000
code,h,data=request(path,headers={'Range':'bytes=0-63'})
assert code==206 and len(data)==64 and h['Content-Range']=='bytes 0-63/'+str(size)
print('Size',size,'bytes, HEAD and byte-range OK',flush=True)
if shutil.which('ffprobe'):
    probe=subprocess.run(['ffprobe','-v','error','-rw_timeout','5000000','-show_entries','format=duration,size:stream=codec_name,channels,sample_rate,bit_rate','-of','json','http://'+args.host+path],capture_output=True,check=True,timeout=18)
    info=json.loads(probe.stdout)
    print(info,flush=True)
    stream,=info['streams']
    assert stream['codec_name']=='mp3' and stream['channels']==1 and stream['sample_rate']=='32000'
    assert abs(float(info['format']['duration'])-3600)<.1
for j in range(45):
    a,ch,now=read()
    assert first not in a['locked'] and a['sizes'][first]==size and now==nextpart
    if a['sizes'][now]>0:break
    time.sleep(1)
assert a['sizes'][now]>0 and ch['Dropped']==0
print('PASS first part complete, next part growing, drops',ch['Dropped'],'at',datetime.datetime.now().astimezone().isoformat(),flush=True)
