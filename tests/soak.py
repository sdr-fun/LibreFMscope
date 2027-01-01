"""Passive archive/stream endurance check. Records counters, never audio or RDS text."""
import time,sys,json,datetime
from pathlib import Path
from pilot_live import query
def poll():
    status=query("status")
    arch=query("archive")
    net=query("aoip")
    active=[(i,c['Freq'],c['Seconds'],c['Dropped'],c['Error']) for i,c in enumerate(arch['channels']) if c['Active'] or c['Error']]
    return dict(time=datetime.datetime.now().astimezone().isoformat(timespec='seconds'),version=query("update")['revision'],
      freq=status['freq'],rx=query('receiver')['db'],frame=status['measurements']['frame_seq'],streaming=status['streaming'],
      clips=status['clips'],overruns=status['overruns'],issue=status['error'],files=len(arch['files']),active=active,
      current=[(k.split('/')[-1],arch['sizes'][k]) for k in arch['locked']],free=arch['free'],
      tx={k:net[k] for k in ['running','errors','gaps','late','packets','announcements','p99_us','worst_us','pcm','buffer_ms','resyncs','queue_lost','overflows','underflows'] if k in net})
def monitor(duration,out,period):
    end=time.monotonic()+duration
    n=0
    prev=None
    with out.open("a",encoding="utf-8") as f:
        while True:
            try:cur=poll()
            except Exception as e:cur=dict(error=str(e),time=datetime.datetime.now().isoformat())
            if not n%20 or prev!=cur.get('files'):print(cur,flush=True)
            print(json.dumps(cur,ensure_ascii=False),file=f,flush=True)
            prev=cur.get('files')
            n+=1
            if time.monotonic()>=end:break
            time.sleep(min(period,max(0,end-time.monotonic())))
if __name__=="__main__":
    monitor(int(sys.argv[1]),Path(sys.argv[2]),int(sys.argv[3]) if len(sys.argv)>3 else 15)

