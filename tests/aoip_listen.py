"""Passive multicast verification on a receiver LAN. No recordings or control writes."""
import socket,struct,json,time,select,sys,math,statistics
from pathlib import Path
import urllib.request
from collections import Counter
import argparse
arg=argparse.ArgumentParser()
arg.add_argument('--metadata-only',action='store_true')
arg.add_argument('--host',default='fmscope.local')
arg.add_argument('--channel',type=int,default=9126)
arg.add_argument('--seconds',type=int,default=20)
arg.add_argument('--e1',type=Path)
arg.add_argument('--interval',type=int,default=60)
arg.add_argument('--report',type=Path)
args=arg.parse_args()
args.host=socket.gethostbyname(args.host)
if args.e1:
    sys.path.insert(0,str(args.e1))
    from livewire_discovery import decode
    from sap_session import decode_sap

def status():
    with urllib.request.urlopen('http://'+args.host+'/api/aoip',timeout=3) as f:return json.load(f)
with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as t:
    t.connect((args.host,80))
    src=t.getsockname()[0]
group=f'239.192.{args.channel>>8}.{args.channel&255}'
def listen(group,port):
    s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM,socket.IPPROTO_UDP)
    s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
    s.setsockopt(socket.SOL_SOCKET,socket.SO_RCVBUF,1000000)
    s.bind(('',port))
    s.setsockopt(socket.IPPROTO_IP,socket.IP_ADD_MEMBERSHIP,socket.inet_aton(group)+socket.inet_aton(src))
    return s
lw,sap=listen('239.192.255.3',4001),listen('224.2.127.254',9875)
rtp,rtcp=(None,None) if args.metadata_only else (listen(group,5004),listen(group,5005))
sockets=[s for s in (rtp,rtcp,lw,sap) if s]
print('Waiting for',args.host,group,flush=True)
seq=stamp=last=ssrc=None
started=time.monotonic()
end=started+args.seconds
due=started+args.interval
stats=Counter()
timing=[]
confirmed={}
first_seen={}
last_seen={}
sums=[0,0]
def report(t):
    rec=dict(elapsed=round(t-started,2),**stats,confirmed=confirmed,first_seen=first_seen,last_seen=last_seen)
    if timing:
        timing.sort()
        rec.update(mean=round(statistics.mean(timing),4),p99=round(timing[int(len(timing)*.99)],3),max=round(max(timing),3))
    if stats['samples']:
        rec.update(stereo_dBFS=[round(10*math.log10(max(1e-12,v/stats['samples']/8388608**2)),2) for v in sums])
    try:rec['board']=status()
    except Exception as e:rec['issue']=str(e)
    print(json.dumps(rec,ensure_ascii=False),flush=True)
    if args.report:
        with args.report.open('a',encoding='utf-8') as f:f.write(json.dumps(rec,ensure_ascii=False)+'\n')
    timing.clear()
while True:
    t=time.monotonic()
    if t>=end:break
    if t>=due:report(t);due+=args.interval
    for s in select.select(sockets,[],[],min(.2,end-t))[0]:
        p,(addr,port)=s.recvfrom(65536)
        if addr!=args.host:continue
        if s==rtp:
            if len(p) not in [1452,300] or p[0]!=128 or (p[1]&127)!=96 or port!=5004:
                stats['bad']+=1
                continue
            tick=time.monotonic()
            k,ts,ident=struct.unpack_from('!HII',p,2)
            step=(len(p)-12)//6
            if seq!=None:
                if ident!=ssrc:stats['restarts']+=1
                else:
                    if k!=(seq+1)&65535:stats['jumps']+=1
                    if ts!=(stamp+step)&0xffffffff:stats['time_jumps']+=1
                    timing.append((tick-last)*1000)
            seq,stamp,last,ssrc=k,ts,tick,ident
            stats['rtp']+=1
            if stats['rtp']%20==1:
                for i in range(12,len(p),6):
                    for ch in range(2):
                        pos=i+3*ch
                        val=int.from_bytes(p[pos:pos+3],'big',signed=True)
                        sums[ch]+=val*val
                    stats['samples']+=1
        elif s==rtcp and p[:2]==b'\x80\xc8' and len(p)>=28:
            stats['rtcp']+=1
        elif s==lw:
            sec=round(time.monotonic()-started,3)
            first_seen.setdefault('livewire',sec)
            last_seen['livewire']=sec
            stats['livewire']+=1
            if args.e1 and (ad:=decode(p)):confirmed['livewire']=ad[3].get(args.channel)
        elif s==sap:
            stats['sap']+=1
            if args.e1 and (ad:=decode_sap(p)):
                kind='withdraw' if ad[1] else 'sap'
                sec=round(time.monotonic()-started,3)
                first_seen.setdefault(kind,sec)
                last_seen[kind]=sec
                if ad[1]:stats['withdraw']+=1
                else:confirmed['sap']=ad[2]
report(time.monotonic())
for s in sockets:s.close()
if args.metadata_only and not stats['livewire'] and not stats['sap']:sys.exit('No advertisements received')
if not args.metadata_only and not stats['rtp']:sys.exit('No RTP arrived on this network interface')

