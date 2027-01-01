const pageLang=document.documentElement.lang;
const notices=/*NOTICES*/{};
const translated=s=>typeof s==='string'&&Object.hasOwn(notices,s)?notices[s]:s;
function displayScore(d){
 const grade=d.quality.grade,perfect=grade==='10.0 / 10',unrated=!grade.includes('/ 10');
 const value=perfect?'★ 10 / 10':grade;
 $('reportGrade').textContent=value;
 $('reportProfileName').textContent=d.quality.profile;
 $('gradeReason').textContent=[d.quality.reason,d.quality.advisory].filter(Boolean).join(' ');
 for(const el of [$('openReport'),$('gradeCard')]){
   el.classList.toggle('perfect',perfect&&(el.id!=='openReport'||!d.active));
   el.classList.toggle('unrated',unrated&&(el.id!=='openReport'||!d.active))
 }
 if(!d.active){
    $('openReport').textContent='PDF · '+value+' · '+d.last_freq.toFixed(2);
    $('openReport').title=d.last+' · '+$('gradeReason').textContent
 }
}
// Stream reader. The transport may split a message anywhere, including its length field.
const utf8=new TextDecoder(),emptyTail=new Uint8Array(0);
let receivedAt=0,painted=0,latest=null,scheduled=false,archiveChannels=[];
function decodeFrame(bytes){
 const v=new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength);
 const n=v.getUint32(4,true);
 const status=JSON.parse(utf8.decode(bytes.subarray(8,8+n)));
 let offset=8+n;
 for(const key of ['wide','rf_spectrum','mpx_spectrum','mpx_average','histogram','histogram_average','waveform','audio_left','audio_right','audio_difference']){
   const count=v.getUint16(offset,true);offset+=2;
   const data=new Float32Array(count);
   for(let j=0;j<count;j++,offset+=2)data[j]=v.getInt16(offset,true)/128;
   (key==='wide'?status:status.measurements)[key]=data;
 }
 if(bytes.length-offset===16384){
   const raw=new Int16Array(8192);
   for(let j=0;j<8192;j++,offset+=2)raw[j]=v.getInt16(offset,true);
   status.measurements.rawMPX=raw
 }
 return status;
}
// Chrome can deliver two complete 32 ms records in a single read.
// Present the pair on consecutive screen refreshes. Limit the pending
// backlog to two frames and skip stale data on a slow or hidden display.
let pendingFrame=null,pendingStamp=0;
function presentFrame(){
 scheduled=false;
 if(document.hidden){pendingFrame=latest=null;return}
 if(pendingFrame&&performance.now()-pendingStamp<55){
   const first=pendingFrame;pendingFrame=null;
   render(first);
   scheduled=true;requestAnimationFrame(presentFrame);
   return
 }
 const next=latest;pendingFrame=latest=null;
 if(next)render(next)
}
function requestPaint(st){
 const now=performance.now();
 const keep=latest&&st.streaming&&latest.streaming&&st.freq===latest.freq&&
     st.measurements?.frame_seq===latest.measurements?.frame_seq+1&&now-lastArrival<32;
 pendingFrame=keep?latest:null;
 pendingStamp=lastArrival;
 latest=st;lastArrival=now;
 if(!scheduled){scheduled=true;requestAnimationFrame(presentFrame)}
}
let lastArrival=0;
async function liveFrames(){
 while(true){
  let reader;const epoch=frameEpoch;frameAbort=new AbortController();
  try{
   const r=await fetch('/api/frames?now='+Date.now()+'&fft='+$('fftMode').value,{cache:'no-store',signal:frameAbort.signal});
   if(!r.ok)throw Error('HTTP '+r.status);
   reader=r.body.getReader();
   let tail=new Uint8Array();
   while(true){
    const {value,done}=await reader.read();if(done)break;
    let a=value;
    if(tail.length){a=new Uint8Array(tail.length+value.length);a.set(tail);a.set(value,tail.length)}
    let start=0;
    while(start+4<=a.length){
     const n=new DataView(a.buffer,a.byteOffset+start,4).getUint32(0,true);
     if(n<8||n>131072)throw Error('Размер кадра');
     if(start+n>a.length)break;
     receivedAt=performance.now();
     if(!document.hidden){inputCount++;requestPaint(decodeFrame(a.subarray(start,start+n)))}
     start+=n;
    }
    tail=start===a.length?emptyTail:a.slice(start);
   }
  }catch(e){if(epoch===frameEpoch)setReading($('message'),'Нет потока · '+e.message)}
  finally{if(reader)reader.cancel().catch(()=>{})}
  if(epoch===frameEpoch)await new Promise(resolve=>setTimeout(resolve,1000));
 }
}
async function health(){
 if(receivedAt&&performance.now()-receivedAt<1500)return;
 if(receivedAt)showInstrument({},false);
 try{
  const st=await (await fetch('/api/status',{cache:'no-store'})).json();
  if(receivedAt&&performance.now()-receivedAt<1500)return;
  if(st.iq_age_ms>1500||!st.streaming||receivedAt)st.streaming=false;
  requestPaint(st);
  if(!st.streaming||receivedAt){$('fps').textContent='0 FPS';resetRate();if(st.streaming){$('status').textContent='НЕТ КАДРОВ';$('status').className='statuspill bad'}}
 }catch(e){showInstrument({},false);clearHarmonics();$('status').textContent='НЕТ СВЯЗИ';$('status').className='statuspill bad';$('fps').textContent='0 FPS'}
}
// Count complete input messages and presented, distinct data frames separately.
// This state belongs to this tab only. Never report the device rate as display FPS.
let inputCount=0,frameStart=0,paintCost=0,slowWindows=0,rateStart=null;
function resetRate(){
 rateStart=null;painted=0;paintCost=0;slowWindows=0
}
function rate(m){
 const now=performance.now();
 if(!rateStart||m.frame_seq<rateStart.seq||current.freq!==rateStart.freq){
   resetRate();
   rateStart={time:now,count:inputCount,seq:m.frame_seq,freq:current.freq};
   return
 }
 painted++;paintCost+=now-frameStart;
 const elapsed=now-rateStart.time;
 if(elapsed<2000)return;
 const fps=1000*painted/elapsed,rx=1000*(inputCount-rateStart.count)/elapsed;
 const source=1000*(m.frame_seq-rateStart.seq)/elapsed;
 const ms=paintCost/painted;
 if(fps<26&&(source>26||rx>26||ms>12))slowWindows++;else slowWindows=0;
 // A busy display may have enough time for one trace, but not six old
 // overlays. Keep every spectrum bin and all measurement accumulations.
 if(slowWindows>=2&&!lightGraphics){lightGraphics=true;audioGhosts=[];mpxGhosts=[]}
 $('fps').textContent=fps.toFixed(1)+' FPS';
 $('fps').classList.toggle('slow',fps<25);
 $('sourceRate').textContent=source.toFixed(1)+' FPS';
 $('inputRate').textContent=rx.toFixed(1)+' FPS';
 $('displayRate').textContent=fps.toFixed(1)+' FPS';
 $('frameCost').textContent=ms.toFixed(1)+' мс';
 $('graphicsMode').textContent=lightGraphics?'Облегчённая':'Обычная';
 $('fps').title='Плата / поток / экран · '+[source,rx,fps].map(x=>x.toFixed(1)).join(' / ')+' FPS';
 $('renderRate').textContent='Кадр '+m.frame_seq+' · пропуски буфера '+current.overruns;
 rateStart={time:now,count:inputCount,seq:m.frame_seq,freq:current.freq};
 painted=0;paintCost=0;
}

// Canvas sizes come from the layout pass, rather than a synchronous read
// after every change of a meter label. CSS sets both dimensions on all plots.
const chartSizes=new WeakMap(),offscreen=new Set();
let lightGraphics=false,marksDirty=true;
function watchCharts(){
 const items=document.querySelectorAll('canvas');
 if(window.ResizeObserver){
   const sizes=new ResizeObserver(entries=>{
      for(const entry of entries)chartSizes.set(entry.target,entry.contentRect);
      marksDirty=true
   });
   for(const c of items)sizes.observe(c)
 }else window.addEventListener('resize',()=>{marksDirty=true});
 if(window.IntersectionObserver){
   const viewport=new IntersectionObserver(entries=>{
      for(const e of entries){
         if(e.isIntersecting)offscreen.delete(e.target.id);
         else offscreen.add(e.target.id)
      }
   },{rootMargin:'12px'});
   for(const c of items)viewport.observe(c)
 }
}
function canvas(c){
 const r=chartSizes.get(c)||c.getBoundingClientRect();
 const d=Math.min(window.devicePixelRatio||1,lightGraphics?1:2);
 const w=Math.max(10,Math.round(r.width*d)),h=Math.max(10,Math.round(r.height*d));
 if(c.width!==w||c.height!==h){c.width=w;c.height=h}
 const x=c.getContext('2d');
 x.setTransform(d,0,0,d,0,0);
 return {x,w:r.width,h:r.height}
}
function setReading(el,value){
 if(el.textContent!==value)el.textContent=value
}

// The lower third compresses time by 10 at all speeds. Both regions
// use linear power, independently of live, peak or mean panorama mode.
function makeWaterfall(){
 const box=$('bandHistory'),c=$('bandWaterfall'),ctx=c.getContext('2d');
 const w=c.width,h=c.height,fast=100,bins=2735;
 const image=ctx.createImageData(w,h),pixels=new Uint32Array(image.data.buffer);
 const levels=new Uint16Array(w*h); // keep unclipped dB readings for the cursor
 const mean=new Float32Array(bins),older=new Float32Array(bins);
 const power=new Float32Array(961),palette=new Uint32Array(961);
 // An expanded low end resolves weak stations against an -89 dBFS floor.
 // Keep the high end compressed. The legend uses the actual colour stops.
 const stops=[[-96,16,24,57],[-89,26,47,105],[-82,35,93,185],[-76,33,164,217],
              [-68,112,219,235],[-59,252,239,153],[-46,255,170,54],[-33,245,82,40],[-20,255,246,233]];
 const scale=db=>db<-68?(db+96)*2:56+(db+68)*44/48;
 box.parentElement.querySelector('.powerKey i').style.background='linear-gradient(to right,'+stops.map(([v,...rgb])=>'rgb('+rgb.join(',')+') '+scale(v)+'%').join(',')+')';
 const rgba=new Uint8ClampedArray(palette.buffer);
 for(let i=0;i<palette.length;i++){
    const db=-120+i/8;
    power[i]=i?10**(db/10):0;
    const d=clamp(db,-96,-20);
    const j=stops.findIndex((s,k)=>k>0&&s[0]>=d),a=stops[j-1],b=stops[j];
    const t=(d-a[0])/(b[0]-a[0]);
    for(let k=0;k<3;k++)rgba[4*i+k]=a[k+1]+t*(b[k+1]-a[k+1]);
    rgba[4*i+3]=255
 }
 // Both rings have a fixed time base. The speed only selects which
 // completed rows to combine. Keep the two frequency bins per pixel
 // separate until after averaging, including the final odd bin.
 const speed=$('fallSpeed'),enabled=$('fallEnabled'),panel=box.parentElement;
 const detail=new Uint16Array(404*bins),coarse=new Uint16Array(244*bins);
 const start=Math.floor(performance.timeOrigin/50);
 let step=2,slot=-1,count=0,tailCount=0,cursor=null;
 let lastFast=-1,lastSlow=-1;
 function clear(){
    slot=lastFast=lastSlow=-1;count=tailCount=0;
    detail.fill(0);coarse.fill(0);mean.fill(0);older.fill(0);
    pixels.fill(0);levels.fill(0);ctx.clearRect(0,0,w,h)
 }
 // Zero marks a missing observation. Valid readings occupy codes 1..961.
 const quantize=p=>clamp(Math.round(960+80*Math.log10(Math.max(1e-12,p))),0,960);
 function commit(ring,index,sum,n){
    const base=index%(ring.length/bins)*bins;
    if(n)for(let i=0;i<bins;i++)ring[base+i]=1+quantize(sum[i]/n);
    else ring.fill(0,base,base+bins);
    sum.fill(0)
 }
 function advance(tick){
    if(slot<0)slot=tick;
    // No earlier data can be visible after a gap longer than both rings.
    if(tick-slot>=coarse.length/bins*10){clear();slot=tick}
    while(slot<tick){
       commit(detail,slot,mean,count);count=0;
       if(++slot%10===0){
          commit(coarse,slot/10-1,older,tailCount);tailCount=0
       }
    }
 }
 const row=new Float32Array(bins);
 function colour(ring,end,y){
    row.fill(0);
    let n=0;
    for(let j=1;j<=step;j++){
       const base=(end-j)%(ring.length/bins)*bins;
       if(!ring[base])continue;
       for(let i=0;i<bins;i++)row[i]+=power[ring[base+i]-1];
       n++
    }
    const offset=y*w;
    if(!n){pixels.fill(0,offset,offset+w);return}
    for(let x=0;x<w;x++){
       const i=x*2,p=Math.max(row[i],row[i+1],x===w-1?row[i+2]:0)/n;
       const level=quantize(p);
       levels[offset+x]=level;
       pixels[offset+x]=palette[level]
    }
 }
 function scroll(ring,first,height,end,last){
    const rows=last<0?height:Math.min(height,(end-last)/step);
    if(rows<=0)return;
    for(const a of [pixels,levels])a.copyWithin((first+rows)*w,first*w,(first+height-rows)*w);
    for(let n=0;n<rows;n++)colour(ring,end-n*step,first+n)
 }
 function paint(force=false){
    if(!enabled.checked||slot<0||(!force&&offscreen.has(c.id)))return;
    const top=Math.floor(slot/step)*step;
    const bottom=Math.floor(slot/(10*step))*step-fast*step/10;
    if(top===lastFast&&bottom===lastSlow&&!force)return;
    scroll(detail,0,fast,top,lastFast);
    scroll(coarse,fast,h-fast,bottom,lastSlow);
    lastFast=top;lastSlow=bottom;
    ctx.putImageData(image,0,0);if(cursor)readLevel()
 }
 function feed(raw,now){
    if(!enabled.checked||raw.length!==bins)return;
    const tick=start+Math.floor(now/50);
    if(tick<slot)return;
    advance(tick);
    for(let i=0;i<bins;i++){
       const p=power[clamp(Math.round(raw[i]*8)+960,0,960)];
       mean[i]+=p;older[i]+=p
    }
    count++;tailCount++;paint()
 }
 // Language selection loads a new HTML document. Pass just the two
 // rings to that tab once. No writes on the frame path or to the SD.
 const storageKey='scopeFallRows1';
 function save(){
    if(slot<0)return;
    try{
       const parts=[String(slot),'/'];
       for(const ring of [detail,coarse])
          for(let i=0;i<ring.length;i+=16384)parts.push(String.fromCharCode(...ring.subarray(i,i+16384)));
       sessionStorage.setItem(storageKey,parts.join(''))
    }catch{}
 }
 function restore(){
    try{
       const data=sessionStorage.getItem(storageKey);
       if(!data)return;
       sessionStorage.removeItem(storageKey);
       let pos=data.indexOf('/')+1;
       const saved=Number(data.slice(0,pos-1));
       if(!Number.isSafeInteger(saved)||saved<0||saved>start+1||data.length!==pos+detail.length+coarse.length)return;
       for(const ring of [detail,coarse]){
          for(let i=0;i<ring.length;i++){
             const v=data.charCodeAt(pos++);
             if(v>961){clear();return}
             ring[i]=v
          }
       }
       slot=saved;
       // Restore the incomplete half-second using available fine rows.
       for(let j=slot-slot%10;j<slot;j++){
          const base=j%(detail.length/bins)*bins;
          if(!detail[base])continue;
          for(let i=0;i<bins;i++)older[i]+=power[detail[base+i]-1];
          tailCount++
       }
    }catch{clear()}
 }
 const tag=$('fallReadout'),line=box.querySelector('.fallCursor');
 function readLevel(){
    const {index,caption}=cursor;
    const value=(levels[index]-960)/8;
    const reading=pixels[index]?' · '+(value<=-120?'≤−120':value.toFixed(1))+' dBFS':'';
    setReading(tag,caption+reading)
 }
 function hover(e){
    const r=c.getBoundingClientRect(),x=clamp((e.clientX-r.left)/r.width,0,1),y=clamp((e.clientY-r.top)/r.height,0,1)*h;
    const f=87.5+20.5*x,age=(y<fast?y:fast+(y-fast)*10)*step/20;
    cursor={index:Math.min(h-1,Math.floor(y))*w+Math.min(w-1,Math.floor(x*w)),
       caption:f.toFixed(3)+' МГц · −'+age.toFixed(y<fast?(step===1?2:1):(step===1?1:0))+' с'};
    line.hidden=tag.hidden=false;
    line.style.left=x*100+'%';
    const pad=Math.min(r.width/2,126);
    tag.style.left=clamp(x*r.width,pad,r.width-pad)+'px';
    readLevel();
    return Math.round(f*10)/10
 }
 c.onpointermove=hover;
 c.onpointerleave=()=>{cursor=null;line.hidden=tag.hidden=true};
 c.onclick=e=>tune(hover(e));
 try{
    enabled.checked=localStorage.getItem('scopeFall')!=='off';
    const v=localStorage.getItem('scopeFallSpeed');
    if(['1','2','4'].includes(v))speed.value=v
 }catch{}
 function settings(){
    c.onpointerleave();
    box.hidden=!enabled.checked;
    panel.classList.toggle('disabled',!enabled.checked);
    speed.disabled=!enabled.checked;
    step=Number(speed.value);
    const labels=box.querySelectorAll('.ages span');
    [5,10,30,60].forEach((v,i)=>labels[i+1].textContent='−'+(v*step/2).toLocaleString(pageLang));
    panel.querySelector('.timeKey').textContent=5*step+' с · далее ×10';
    lastFast=lastSlow=-1;
    if(enabled.checked&&slot>=0){
       advance(start+Math.floor(performance.now()/50));paint(true)
    }
 }
 speed.onchange=enabled.onchange=()=>{
    settings();
    try{
       localStorage.setItem('scopeFall',enabled.checked?'on':'off');
       localStorage.setItem('scopeFallSpeed',speed.value)
    }catch{}
 };
 restore();settings();
 return {feed,clear,save}
}
let bandHistoryPlot;

function scanDraw(){
 const raw=current?.wide;if(!raw?.length)return;
 if(current.streaming)bandHistoryPlot?.feed(raw,performance.now());
 const pts=traceLive('pan')?filtered('pan',raw):accumulate('pan',raw,'band');
 if(offscreen.has('bandChart'))return;
 const {x,L,T,aw,ah,h}=basePlot('bandChart',-110,0,'',5);
 const fx=f=>L+(f-87.5)*aw/20.5,baseline=T+ah;
 x.textAlign='center';x.font='11px Consolas';
 for(let j=88;j<=108;j+=aw<550?4:1){
   let a=fx(j);x.strokeStyle='#d7d9de';x.beginPath();x.moveTo(a,T);x.lineTo(a,baseline);x.stroke();
   x.fillStyle='#576478';x.fillText(j,a,h-9);
 }
 x.save();x.beginPath();x.rect(L,T,aw,ah);x.clip();
 const cx=fx(current.freq);
 x.fillStyle='#e6662423';x.fillRect(cx-aw*.12/20.5,T,aw*.24/20.5,ah);
 x.beginPath();
 for(let i=0;i<pts.length;i++){
    const px=fx(97.75+(i-1367)*.0075),py=T-clamp(pts[i],-110,0)*ah/110;
    if(i)x.lineTo(px,py);else x.moveTo(px,py)
 }
 
 const g=x.createLinearGradient(0,T,0,baseline);g.addColorStop(0,'#5f89dc');g.addColorStop(1,'#cedaf2');
 x.lineTo(L+aw,baseline);x.lineTo(L,baseline);x.fillStyle=g;x.fill();x.lineWidth=1.12;x.strokeStyle='#194fc4';x.stroke();
 for(let [k,ch] of archiveChannels.entries())if(ch.Active){
    const px=fx(ch.Freq);x.fillStyle='#d44517';x.fillRect(px,T,1.5,ah);x.fillText(k?'B':'A',px+8,T+12)
 }
 x.fillStyle='#d44014';x.fillRect(cx-.7,T,1.4,ah);x.fillStyle='#c43a12';x.font='bold 12px Consolas';let tx=clamp(cx,L+25,L+aw-25);x.fillRect(tx-25,T,50,18);x.fillStyle='#fffef9';x.fillText(current.freq.toFixed(2),tx,T+13);
 x.restore();
}
function showFiles(a){
 const locked=a.locked||{},sizes=a.sizes||{};
 const key=JSON.stringify([a.files,Object.keys(locked)]);
 if(filesKey===key){
    for(const id of Object.keys(locked)){
       const el=fileSizes.get(id);
       if(el)el.textContent=(sizes[id]/1048576).toFixed(1)+' МиБ'
    }
    return
 }
 filesKey=key;fileSizes.clear();
 const list=$('files'),frag=document.createDocumentFragment();
 let prev='',started=NaN;
 for(const name of a.files){
    const [folder,part]=name.split('/');
    const group=part?folder:'legacy';
    if(group!==prev){
       const header=document.createElement('h4');
       if(part){
          const [stamp,channel,freq]=folder.split('_');
          started=Date.parse(stamp.replace(/^(....)(..)(..)-(..)(..)(..)Z$/,'$1-$2-$3T$4:$5:$6Z'));
          const when=!Number.isFinite(started)?'Без даты':new Date(started).toLocaleString(pageLang,{day:'2-digit',month:'2-digit',year:'numeric',hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false});
          header.textContent=channel+' · '+(+freq/100).toFixed(2)+' МГц · '+when
       }else header.textContent='Ранее записанные файлы';
       frag.append(header);prev=group
    }
    const row=document.createElement('div'),link=document.createElement('a'),remove=document.createElement('button'),size=document.createElement('small');
    row.className='fileLine';
    link.textContent='↓ '+(part?'Часть '+(parseInt(part,10)+1):name);
    if(part&&Number.isFinite(started)){
       const when=new Date(started+parseInt(part,10)*3600000);
       link.textContent+=' · '+when.toLocaleTimeString(pageLang,{hour:'2-digit',minute:'2-digit',hour12:false})
    }
    link.title=name;link.href='/api/file?name='+encodeURIComponent(name);
    if(sizes[name]!=null)size.textContent=(sizes[name]/1048576).toFixed(1)+' МиБ';
    fileSizes.set(name,size);
    remove.disabled=!!locked[name];remove.textContent=locked[name]?'● Запись':'Удалить';
    remove.setAttribute('aria-label',remove.textContent+' '+name);
    remove.onclick=async()=>{
       if(!confirm('Удалить запись без возможности восстановления?\n'+name))return;
       $('archiveMsg').textContent='';remove.disabled=true;
       try{
          const r=await fetch(link.href,{method:'DELETE'});
          if(!r.ok)throw Error(translated((await r.json()).error)||'HTTP '+r.status);
          await archive()
       }catch(e){$('archiveMsg').textContent=e.message;remove.disabled=false}
    };
    row.append(link,size,remove);frag.append(row)
 }
 list.replaceChildren(frag)
}
const fileSizes=new Map();
let filesKey='',archiveReady=false,archiveSerial=0;
async function archive(){
 const seq=++archiveSerial;
 try{
  const r=await fetch('/api/archive',{cache:'no-store'}),a=await r.json();if(seq!==archiveSerial)return;archiveChannels=a.channels;
  const writers=Math.max(1,a.channels.filter(ch=>ch.Active).length);
  const hours=Math.max(0,a.free-96*1048576)/(36000000*writers);
  $('space').textContent=(a.free/1048576).toFixed(0)+' МиБ свободно'+(a.free>=128*1048576?' · ≈'+hours.toFixed(1)+' ч × '+writers:'');
  $('archiveMode').textContent=(a.demo?'Демо · L и R тестового сигнала':'Два приёмника · моно · 32 кГц')+(a.segment_seconds===3600?' · по 1 ч':'');
  for(let [k,c] of a.channels.entries()){
   const input=$('af'+k),button=$('rec'+k),note=$('note'+k);
   if(!archiveReady||c.Active||input.dataset.last===input.value&&document.activeElement!==input)input.value=c.Freq.toFixed(2);
   input.dataset.last=c.Freq.toFixed(2);
   input.disabled=c.Active;
   button.textContent=c.Active?'■ Стоп':'● Запись';button.classList.toggle('recording',c.Active);
   button.disabled=c.Stopping;
   note.textContent=translated(c.Error)||(c.Active?Math.floor(c.Seconds/60)+' мин '+c.Seconds%60+' с':'Готов')+(c.Dropped?' · пропусков '+c.Dropped:'');
  }
  archiveReady=true;
  showFiles(a);
  $('fileCount').textContent='Записи на SD ('+a.files.length+')';
 }catch(e){$('archiveMsg').textContent=e.message}
}
// The receiver owns the output. Closing a tab must not silence a studio feed.
let lastRailCount,railUntil=0;
function clipIndicator(clips,live){
 const now=performance.now();
 if(live&&clips>lastRailCount)railUntil=now+3000;
 if(!live||clips<lastRailCount)railUntil=0;
 lastRailCount=live?clips:undefined;
 const note=$('clipNotice'),hide=!live||now>=railUntil;
 if(note.hidden!==hide)note.hidden=hide
}
function bindOutput(){
 const box=$('aoip'),form=$('txForm'),name=$('txName'),ch=$('txChannel'),mode=$('txProfile'),on=$('txOn');
 const fields=[name,ch,mode,on];
 let edit=false,busy=false,serial=0;
 const keys=['RX1','A','B'],rows=[...$('txSources').children],status=[],freq=$('txFreq');
 let which=0,editFrequency=false;
 freq.addEventListener('input',()=>{editFrequency=true});
 const suffix=i=>i?'?source='+keys[i]:'';
 function refreshLabels(){
   const captions=[];
   for(let i=0;i<3;i++){
     const s=status[i],b=rows[i],v=i?archiveChannels[i-1]?.Freq:current?.freq;
     const f=Number.isFinite(v)?v.toFixed(2)+' МГц':'-';
     setReading(b.querySelector('span'),f);
     setReading(b.querySelector('strong'),s?.running?'● '+s.config.channel:s?.config.enabled?'! '+s.config.channel:'Выкл.');
     b.dataset.live=String(!!s?.running);
     if(s?.running)captions.push(keys[i]+' '+f+' → '+s.config.channel+' · '+s.config.name)
   }
   setReading($('txState'),captions.join('\n')||(status[0]?.available?'Выключено':'Недоступно'));
 }
 function tuneField(){
   const rec=archiveChannels[which-1];
   $('txTune').hidden=!which;$('txAuxNote').hidden=!which;$('txMainNote').hidden=!!which;
   freq.disabled=!which||!rec||rec.Active||busy||!status[which]?.available;
   freq.required=!!which;
   if(which&&rec&&(!editFrequency||rec.Active)&&document.activeElement!==freq)freq.value=rec.Freq.toFixed(2)
 }
 rows.forEach((b,i)=>b.onclick=()=>{
    if(busy||i===which)return;
    if(edit&&!confirm('Отменить несохранённые настройки выхода?'))return;
    edit=editFrequency=false;which=i;serial++;
    rows.forEach((el,k)=>el.setAttribute('aria-pressed',String(i===k)));
    if(status[i])show(status[i]);else for(const el of [...fields,$('txApply'),freq])el.disabled=true;
    refresh()
 });
 setInterval(()=>{if(!document.hidden){refreshLabels();if(!busy)tuneField()}},500);
 function preview(){
   const n=+ch.value,bytes=new TextEncoder().encode(name.value.trim()).length,max=mode.value==='5'?15:96;
   name.setCustomValidity(bytes>max||!bytes?'Проверьте длину имени':'');
   $('txInfo').textContent=(n>=1&&n<=32767?'239.192.'+(n>>8)+'.'+(n&255)+':5004':'-')+' · UTF-8 '+bytes+' / '+max;
 }
 function show(s){
   refreshLabels();tuneField();
   $('txSdp').href='/api/aoip.sdp'+suffix(which);
   $('txSdp').hidden=!s.running;
   $('txStatus').hidden=!s.running;
   $('txBreakdown').hidden=!s.running||!s.gaps;
   if(s.running){
      $('txCount').textContent=s.packets.toLocaleString(pageLang);
      $('txBuffer').textContent=s.pcm===false?'Ожидание':s.buffer_ms!=null?s.buffer_ms+' мс':'-';
      $('txLate').textContent=s.late.toLocaleString(pageLang);
      $('txLate').title='Задержка отправки · P99 / MAX · '+(s.p99_us||0)+' / '+(s.worst_us||0)+' мкс';
      $('txFaults').textContent=s.gaps+' / '+(s.resyncs||0);
      const detail='Нет входных данных · '+(s.underflows||0)+' / переполнений · '+(s.overflows||0)+' / потерь в очереди · '+(s.queue_lost||0);
      $('txBreakdown').textContent=$('txFaults').title=detail;
      $('txAds').textContent=s.announcements.toLocaleString(pageLang);
      $('txErrors').textContent=String(s.errors);
      for(const [id,n] of [['txBuffer',s.pcm===false],['txFaults',s.gaps||s.resyncs],['txErrors',s.errors]])$(id).classList.toggle('warn',!!n)
   }
   if(!edit){
      on.checked=s.config.enabled;name.value=s.config.name;ch.value=s.config.channel;mode.value=s.config.ptime;
      $('txError').textContent=s.error||'';
      preview()
   }
   for(const el of [...fields,$('txApply')])el.disabled=!s.available
 }
 async function refresh(){
   if(busy)return;
   const seq=++serial;
   try{
      const data=await Promise.all(keys.map(async(_,i)=>{
        const r=await fetch('/api/aoip'+suffix(i),{cache:'no-store'});
        if(!r.ok)throw Error('HTTP '+r.status);
        return r.json()
      }));
      if(seq===serial){status.splice(0,3,...data);show(status[which])}
   }catch(e){if(!edit)$('txError').textContent=e.message}
 }
 form.oninput=()=>{edit=true;preview()};
 form.onsubmit=async e=>{
   e.preventDefault();if(busy)return;
   busy=true;serial++;
   for(const el of [...fields,$('txApply')])el.disabled=true;
   try{
     if(on.checked&&status.some((v,i)=>i!==which&&v?.config.enabled&&v.config.channel===+ch.value))throw Error('Этот номер уже занят другим выходом');
     const rec=archiveChannels[which-1];
     if(which&&rec&&editFrequency&&!rec.Active&&+freq.value!==rec.Freq){
        const target=+freq.value;
        freq.disabled=true;
        await post('/api/archive',{tune:true,channel:which-1,freq:target});
        $('af'+(which-1)).value=target.toFixed(2);
        await archive()
     }
     const s=await post('/api/aoip'+suffix(which),{enabled:on.checked,channel:+ch.value,name:name.value.trim(),ptime:+mode.value});
     status[which]=s;edit=editFrequency=false;show(s)
   }catch(e){$('txError').textContent=e.message;for(const el of [...fields,$('txApply')])el.disabled=false}
   finally{busy=false}
 };
 refresh();setInterval(()=>{if(!document.hidden)refresh()},3500)
}

function bindArchive(){for(const k of [0,1]){
 $('rec'+k).onclick=async()=>{
  $('archiveMsg').textContent='';$('rec'+k).disabled=true;
  try{await post('/api/archive',{channel:k,freq:Number($('af'+k).value),active:!archiveChannels[k]?.Active});await archive()}
  catch(e){$('archiveMsg').textContent=e.message;$('rec'+k).disabled=false}
 };
}
}
// The rail always occupies two rows. Anchor each button to its bin and
// reuse its lane across scan refreshes, even if a neighbour disappears.
function layoutStations(){
 const list=$('stationList'),buttons=Array.from(list.querySelectorAll('.station'));
 if(!buttons.length)return;
 const width=list.clientWidth,spacing=width<950?40:46;
 list.classList.toggle('tight',spacing===40);
 const lanes=[[],[]],half=(spacing-3)/2;
 const anchors=buttons.map(b=>(Number(b.dataset.mhz)-87.5)*width/20.5);
 const room=Math.floor((width+3)/spacing);
 let compact=buttons.length>2*room;
 for(const [i,b] of buttons.entries()){
    if(compact)break;
    const pos=anchors[i],next=buttons[i+1]?.dataset.lane;
    // Prefer a free slot opposite an established right neighbour.
    const suggested=next!=null&&anchors[i+1]-pos<spacing?1-Number(next):0;
    const prev=Number(b.dataset.lane??suggested);
    const gap=lanes.map(l=>pos-(l.at(-1)?.pos??-Infinity));
    let lane=gap[prev]>=spacing?prev:gap[1-prev]>=spacing?1-prev:gap[0]>=gap[1]?0:1;
    if(lanes[lane].length>=room)lane=1-lane;
    lanes[lane].push({b,pos,lane})
 }
 // Spread close groups just enough to read them. At phone widths or in
 // dense markets, keep every frequency reachable on a horizontal rail.
 for(const lane of lanes){
    let edge=0;
    for(const a of lane){a.x=Math.max(edge,a.pos);edge=a.x+spacing}
    edge=width-Math.max(0,half-(innerWidth<=760?14:23));
    for(let i=lane.length-1;i>=0;i--){
       const a=lane[i];a.x=Math.min(edge,a.x);edge=a.x-spacing;
       if(Math.abs(a.x-a.pos)>spacing*1.65)compact=true
    }
 }
 list.classList.toggle('compact',compact);
 if(compact)return;
 for(const {b,pos,lane,x} of lanes.flat()){
    b.dataset.lane=lane;
    b.style.left=x+'px';
    b.style.setProperty('--shift',(pos-x)+'px')
 }
}
// Station arrows follow the same thresholded peaks as the frequency chips.
let candidates=[];
function stationSteps(points){
 if(points)candidates=points.map(p=>p.freq);
 const freq=Number(current?.freq??$('mhz').value);
 const prev=candidates.filter(v=>v<freq-.001).at(-1)??candidates.at(-1);
 const next=candidates.find(v=>v>freq+.001)??candidates[0];
 for(const [id,target] of [['prevStation',prev],['nextStation',next]]){
   const b=$(id),ok=Number.isFinite(target)&&Math.abs(target-freq)>.001;
   b.disabled=!ok||!!current?.scanning;
   b.querySelector('span').textContent=ok?target.toFixed(1):'-';
   b.onclick=ok?()=>tune(target):null;
 }
}

// One running trace per chart, constant memory. Average RF/MPX in
// linear power, then convert to dB. Histogram percentages are linear.
const traces=Object.create(null);
function bindTraces(){
 for(const el of document.querySelectorAll('.traceTools')){
   const id=el.dataset.trace;
   el.innerHTML='<select aria-label="Накопление"><option value="live">Сейчас</option><option value="max">Пики</option><option value="mean">Среднее</option></select><button title="Сбросить накопление" aria-label="Сбросить накопление" disabled>↺</button><small hidden></small>';
   const picker=el.querySelector('select'),reset=el.querySelector('button'),count=el.querySelector('small');
   const a=traces[id]={picker,reset,count,n:0};
   if(id==='mpx')picker.add(new Option('Накопление','persist'));
   try{const saved=localStorage.getItem('scopeTrace.'+id);if(['max','mean'].includes(saved)||id==='mpx'&&saved==='persist')picker.value=saved}catch{}
   reset.onclick=()=>clearTrace(a);
   picker.onchange=()=>{
      try{localStorage.setItem('scopeTrace.'+id,picker.value)}catch{}
      clearTrace(a)
   };
   clearTrace(a)
 }
}
function clearTrace(a){
 a.n=0;a.phosphor=null;a.data=null;a.result=null;a.count.textContent='0';
 a.count.hidden=a.reset.disabled=a.picker.value==='live'
}
function traceLive(id){return !traces[id]||traces[id].picker.value==='live'}
function accumulate(id,raw,key,logarithmic=true,baseline=0){
 if(traceLive(id))return raw;
 const a=traces[id],peak=a.picker.value==='max';
 if(a.key!==key||a.data?.length!==raw.length){
   a.data=new Float64Array(raw.length);a.result=new Float32Array(raw.length);
   a.key=key;a.n=0
 }
 const n=++a.n;
 if(n<10||n%10===0)a.count.textContent=n>=10000?(n/1000).toFixed(1)+'k':String(n);
 for(let i=0;i<raw.length;i++){
    const v=raw[i]-baseline;
    if(peak)a.result[i]=n===1?v:Math.max(a.result[i],v);
    else{
       const p=logarithmic?10**(v/10):v;
       a.data[i]+=(p-a.data[i])/n;
       a.result[i]=logarithmic?10*Math.log10(Math.max(1e-20,a.data[i])):a.data[i]
    }
 }
 return a.result
}
function resetTraces(){
 clearHarmonics();
 for(const a of Object.values(traces))clearTrace(a);
 delete smoothing.pan;delete smoothing.channel;reference=null
}

// Short instrument notes for both the live readings and report history.
const notes={
 RF:["Уровень принятого сигнала","Мощность в выбранном канале относительно полной цифровой шкалы. Чем ближе к 0 dBFS, тем сильнее сигнал на входе обработки. Показание зависит от усиления RX1. Для сравнения станций зафиксируйте усиление."],
 Peak:["Пиковая девиация","Насколько далеко модуляция отклонила частоту от центра в любую сторону. Число и тёмная метка показывают самый высокий пик за 2 с. Красная риска - 75 кГц. MAX хранит максимум с начала наблюдения или сброса."],
 Power:["Средняя мощность MPX","Мощность всего сигнала MPX, включая пилот и RDS. За 0 dBr принята мощность тона 1 кГц с пиковой девиацией 19 кГц. После заполнения шкалы учитываются последние 60 с. Методика МСЭ-R SM.1268-5."],
 Over:["Время за пределами ±75 кГц","Доля времени, когда девиация выше +75 или ниже −75 кГц. Окно - до 60 полных секунд. Отсчёт MPX - один замер каждые 3,91 мкс. Один пик может дать много отсчётов. Подсветка свыше 0,001 % за полную минуту предупреждает о возможной проблеме. Это порог анализатора."],
 Offset:["Смещение несущей","Средняя разность между частотой несущей и настройкой RX1 за последние 120 с. Плюс означает, что несущая выше. При устойчивой опоре вверху показана оценка по 10 МГц, ниже - исходное значение. После изменения кода ЦАП накопление начинается заново."],
 Gain:["Усиление RX1","АРУ сама выбирает усиление. В ручном режиме ползунок действует сразу на панораму, основной приёмник и обе записи. При перегрузке АЦП уменьшите усиление, даже если нужная станция слабая."],
 Threshold:["Поиск станций","Минимальная высота пика над местным шумовым фоном. Меньший порог показывает больше слабых сигналов и ложных пиков. Пунктиром отмечены пики менее чем на 9 дБ выше фона. Усиление при этом не меняется."],
 Fall:["Как читать водопад","Верхняя строка самая новая. Светлые участки означают сильный сигнал. Ниже пунктира время сжато в 10 раз. Скорость 1× показывает минуту, 2× - 30 с, 0,5× - 2 мин. Серая полоса означает пропуск данных. Щелчок настраивает RX1."],
 MPX:["Состав сигнала MPX","До 15 кГц расположена сумма L+R. Пилот 19 кГц помогает восстановить разность L−R вокруг 38 кГц. Область 57 кГц занимает RDS. Шаг частотной сетки составляет 125 Гц при FFT 2048 и 31,25 Гц при FFT 8192."],
 Pilot:["Пилот 19 кГц","Показан вклад пилота в девиацию. Для системы с пилот-тоном МСЭ-R BS.450-4 указывает 8-10 % максимальной девиации. При ±75 кГц это 6-7,5 кГц. Середина диапазона - 6,75 кГц. В моно пилот может отсутствовать."],
 RDS:["Девиация от RDS","Оценка вклада поднесущей 57 кГц в общую девиацию. Видна, когда декодер подтверждает данные по CRC. Отметка 3 кГц - ориентир. Шум и соседние сигналы могут завысить показание."],
 Phase:["Фаза поднесущей RDS","Угол между поднесущей RDS и третьей гармоникой пилота. Для показания нужны устойчивый пилот и подтверждённые группы RDS."],
 Width:["Ширина стереобазы","Отношение уровня разности каналов L−R к сумме L+R. При одинаковых каналах разность близка к нулю, и значение в дБ сильно отрицательное. На паузе показатель зависит от шума."],
 Audio:["Уровень звука","RMS показывает среднеквадратический уровень канала, Peak - пик текущего кадра, MAX - наибольший пик с начала наблюдения или сброса. Громкость прослушивания на эти значения не влияет."],
 Balance:["Дисбаланс стерео","Разница уровней по энергии каналов за 3 с. Буква L или R показывает более громкий канал. Оценивайте устойчивый перекос на нескольких фрагментах программы. На паузах и в моно оценка приостанавливается."],
 Correlation:["Баланс и корреляция","Слева - разница уровней L−R в дБ. Справа - сходство сигналов. При +1 каналы синфазны, около 0 связь слабая, при −1 возможна компенсация звука при сложении в моно."],
 Hist:["Распределение девиации","По горизонтали - модуль девиации с шагом 2 кГц. Высота 100 соответствует самому частому диапазону текущего кадра. Точную долю времени за ±75 кГц смотрите в верхней карточке."],
 RMS:["Среднеквадратическая девиация","Показывает эффективную величину частотных отклонений за интервал измерения. Короткий выброс заметнее на индикаторе пика, длительная модуляция сильнее влияет на RMS."],
 Mask:["Спектральная маска","Красная линия - выбранная граница относительно мощности канала. В режиме ГОСТ Р 51741-2001 она начинается с отстройки ±200 кГц. В режиме ETSI EN 302 018 применяется другая кривая. Пересечение в эфире может дать соседняя станция. Для проверки передатчика нужен контролируемый замер."],
 Filters:["Сравнение фильтров","Для каждой полосы ПЛИС показывает пик и число отсчётов с девиацией за ±75 кГц за одну секунду. Если в узкой полосе их гораздо меньше, проверьте влияние соседних станций. В оценку входит основной тракт."],
 Valid:["Приём RDS и CRC","PI - код программы, PS - её короткое имя. CRC помогает проверить целостность принятых данных. Доля правильных групп считается после синхронизации. По ней нельзя напрямую определить долю ошибочных битов."],
 Clock:["Внешняя опора","Плата сравнивает свою частоту дискретизации с входными 10 МГц или секундными импульсами PPS. 1 ppm - одна миллионная, около 100 Гц на 100 МГц. Показания служат для контроля. Автоподстройка генератора выключена."],
 Score:["Оценка из 10","Авторская оценка по измерениям за весь отчёт. На результат влияют качество приёма и профиль моно или стерео. В отчёте можно посмотреть каждое списание баллов. Эта шкала не заменяет проверку по стандарту."],
 SurveyOver:["Девиация за время замера","Доля всех отсчётов MPX, для которых модуль девиации строго больше 75 кГц. Здесь учитывается весь сохранённый замер. В верхней карточке учитываются только последние 60 секунд."],
 SurveyPower:["Максимум мощности MPX","Самая высокая средняя мощность среди полных 60-секундных интервалов замера. За 0 dBr принята мощность тона 1 кГц с пиковой девиацией 19 кГц."],
 SurveyPeak:["Пик за весь замер","Самое большое отклонение частоты в любую сторону за время отчёта после удаления постоянной составляющей. По одному пику нельзя определить, как долго продолжалось превышение."],
 Clips:["Перегрузка АЦП","Число отсчётов I или Q, достигших границы цифровой шкалы. Уменьшите усиление и повторите замер. Перегрузку может вызывать сильная станция в другой части диапазона."],
 Trace:["Накопление спектра","Режим «Пики» хранит наибольшее значение в каждой точке. «Среднее» сглаживает изменения с начала накопления. Кнопка ↺ начинает накопление заново. История водопада ведётся отдельно."]
};
let sampleNote='',lastSampleKey='';
const msFormat=new Intl.NumberFormat(pageLang,{maximumFractionDigits:3});
function showDuration(n,outside){
 const key=n+'/'+outside;
 if(lastSampleKey===key)return;
 lastSampleKey=key;
 sampleNote=n?'Вне порога - '+outside.toLocaleString(pageLang)+' из '+(256000*n).toLocaleString(pageLang)+' отсчётов MPX':'';
 setReading($('minuteCount'),n?msFormat.format(outside/256)+' мс за '+n+' с':'-');
 setReading($('sampleNote'),sampleNote)
}
function noteOn(el,key){
 if(!el||!notes[key])return;
 el.dataset.help=key;
 if(!el.matches('select,input,button,label,summary'))el.tabIndex=0;
}
function bindNotes(){
 const tip=document.createElement('div');
 tip.id='scopeHint';tip.hidden=true;tip.role='tooltip';
 tip.innerHTML='<strong></strong><div></div><b id="sampleNote"></b>';
 document.body.append(tip);
 const cards=document.querySelectorAll('.metric');
 ['RF','Peak','Power','Over'].forEach((key,i)=>noteOn(cards[i],key));
 const attach=(id,key,parent)=>noteOn(parent?$(id).closest(parent):$(id),key);
 for(const [id,key,parent] of [
    ['carrierOffset','Offset','.carrierBox'],['gainRead','Gain','.listenhead'],['thresholdRead','Threshold','.listenhead'],
    ['stereoWidth','Width','.mpxitem'],['balance','Correlation','.mpxitem'],['rdsPhase','Phase','.mpxitem'],
    ['leftRMS','Audio','.audiochannel'],['rightRMS','Audio','.audiochannel'],['devMeter','Peak','.devchannel'],
    ['lrValue','Balance','.meterhead'],['lrFill','Balance','.dbtrack'],
    ['pilotLine','Pilot','.meterhead'],['pilotGauge','Pilot'],['pilotStatus','Pilot','.gauge-note'],['pilotRange','Pilot','.gauge-note'],
    ['rdsLine','RDS','.meterhead'],['rdsGauge','RDS'],['rdsGood','Valid','.rdsstats'],['rdsSync','Valid','.panelhead'],
    ['rms','RMS','.small-note'],['maskNote','Mask'],['maskMode','Mask'],['maskUnit','Mask'],['filterCompare','Filters'],
    ['gradeCard','Score'],['reportProfile','Score'],['clipNotice','Clips'],['timingMonitor','Clock'],
    ['fftStep','MPX'],['fftMode','MPX'],['bandMode','Trace']
 ])attach(id,key,parent);
 for(const [selector,key] of [
    ['.fftControls > span:first-child','MPX'],['.timeKey,.powerKey','Fall'],['.secondarypair .card:first-child h2','Hist'],
    ['.secondarypair .card:nth-child(2) h2','Mask'],['.rdsfield:nth-child(-n+2)','Valid'],
    ['.manualGain .listenhead','Gain'],['.traceTools select','Trace']
 ])document.querySelectorAll(selector).forEach(el=>noteOn(el,key));
 let active=null,timer,closing;
 const target=e=>e.target.closest?.('[data-help]');
 function hide(){
    clearTimeout(timer);clearTimeout(closing);active?.removeAttribute('aria-describedby');active=null;tip.hidden=true
 }
 function show(el){
    hide();
    if(!el.isConnected||!el.getClientRects().length)return;
    const key=el.dataset.help,anchor=el.getBoundingClientRect();
    active=el;
    tip.firstChild.textContent=notes[key][0];
    tip.children[1].textContent=notes[key][1];
    tip.lastChild.hidden=key!=='Over';
    (el.closest('dialog')||document.body).append(tip);
    tip.hidden=false;
    el.setAttribute('aria-describedby','scopeHint');
    const w=tip.offsetWidth,h=tip.offsetHeight;
    const below=anchor.bottom+6;
    tip.style.left=clamp(anchor.left+(anchor.width-w)/2,8,Math.max(8,innerWidth-w-12))+'px';
    tip.style.top=clamp(below+h<=innerHeight-8?below:anchor.top-h-6,8,Math.max(8,innerHeight-h-8))+'px'
 }
 document.addEventListener('pointerover',e=>{
    if(e.pointerType==='touch'||e.buttons)return;
    if(tip.contains(e.target)){clearTimeout(closing);return}
    const el=target(e);
    if(!el||el.contains(e.relatedTarget))return;
    if(active===el){clearTimeout(closing);return}
    hide();
    timer=setTimeout(()=>{if(el.matches(':hover'))show(el)},380)
 });
 document.addEventListener('pointerout',e=>{
    if(e.pointerType==='touch')return;
    const el=tip.contains(e.target)?tip:target(e);
    if(!el||el.contains(e.relatedTarget))return;
    clearTimeout(timer);clearTimeout(closing);
    closing=setTimeout(hide,120)
 });
 document.addEventListener('focusin',e=>{
    const el=target(e);
    if(el&&el.matches(':focus-visible')&&!el.matches('select'))show(el)
 });
 document.addEventListener('focusout',e=>{if(active===target(e))hide()});
 document.addEventListener('pointerdown',e=>{
    if(tip.contains(e.target))return;
    const el=target(e);
    if(e.pointerType==='touch'&&el&&active!==el&&!e.target.closest('button,input,select,label,summary,a'))show(el);
    else hide()
 });
 document.addEventListener('keydown',e=>{
    if(e.key==='Escape'&&active){e.preventDefault();hide()}
 });
 window.addEventListener('scroll',e=>{if(active&&e.target!==tip)hide()},true);
 window.addEventListener('resize',hide);
 window.addEventListener('blur',hide);
 document.addEventListener('close',hide,true)
}

function startMonitor(){
 watchCharts();bandHistoryPlot=makeWaterfall();
 if(window.ResizeObserver)new ResizeObserver(layoutStations).observe($('stationList'));
 else window.addEventListener('resize',layoutStations);
 $('lang').value=pageLang;
 $('lang').onchange=()=>{
   const code=$('lang').value;
   try{localStorage.setItem('scopeLang',code)}catch{}
   bandHistoryPlot.save();
   location.assign('/?lang='+code)
 };
 bindTraces();bindSpectrum();bindArchive();bindOutput();bindReceiver();bindTools();bindHistory();bindNotes();
 for (const [id,delta] of [['minus',-.1],['plus',.1]])$(id).onclick=()=>tune(clamp(Math.round(((current?.freq||104.4)+delta)*100)/100,87.5,108));

 liveFrames();health();refreshScan();refreshRecords();archive();
 refreshPresets().catch(e=>{$('presetMsg').textContent=e.message});
 setInterval(refreshScan,1600);setInterval(archive,2500);setInterval(refreshRecords,5000);setInterval(health,1500);
 document.addEventListener('visibilitychange',()=>{pendingFrame=latest=null;resetRate();clearHarmonics()});
}


let trail=[],trailFreq;
function trends(m){
 if(trailFreq!==current.freq){trail=[];trailFreq=current.freq}
 trail.push([m.power_dbfs]);
 if(trail.length>128)trail.shift();
 if(offscreen.has('trend0'))return;
 for(let k of [0]){
   let {x,w,h}=canvas($('trend'+k));x.clearRect(0,0,w,h);
   const v=trail.map(t=>t[k]),mn=Math.min(...v),mx=Math.max(...v),avg=(mn+mx)*.5;
   x.strokeStyle=k===1||k===3?'#d64919':'#194ec8';x.lineWidth=1.25;x.beginPath();
   v.forEach((a,i)=>{const xx=w*(i+128-v.length)/127,y=h*(.5-.85*(a-avg)/Math.max(k===1?10:4,mx-mn));if(i)x.lineTo(xx,y);else x.moveTo(xx,y)});
   x.stroke();
 }
}

const smoothing={};
function filtered(id,values,alpha=.16){
 let a=smoothing[id];
 const floor=id==='pan'?-96:-120;
 if(!a||a.length!==values.length)a=smoothing[id]=Float32Array.from(values,v=>Math.max(v,floor));
 for(let k=0;k<a.length;k++){
   const v=Math.max(floor,values[k]);
   a[k]+=(v-a[k])*(v>a[k]+9 ? .55 : alpha);
 }
 return a;
}
let decoded=null;
function rdsDisplay(r,state,f,now){
 r=r||{};
 const live=state==='decoded'&&r.synced&&r.good_groups>0;
 if(decoded&&(f!==decoded.freq||(r.pi&&r.pi!==decoded.data.pi)||r.good_groups<decoded.data.good_groups)) decoded=null;
 if(live){
   let last=decoded?.data.good_groups===r.good_groups?decoded.stamp:now;
   decoded={freq:f,stamp:last,data:r};
 }
 if(!live&&!decoded&&r.good_groups&&Number.isFinite(r.age_ms)&&r.age_ms<=60000)
    decoded={freq:f,stamp:now-r.age_ms,data:r};
 const age=Number.isFinite(r.age_ms)?r.age_ms:now-(decoded?.stamp??now);
 if(!live&&age>60000)decoded=null;
 return {live,age:Math.ceil(age/1000),data:decoded?.data||{}};
}
let meterState=null;
function meters(m){
 const now=performance.now(),p=+m.dev_peak_khz;
 if(!meterState||meterState.freq!==current.freq||now-meterState.time>2200)
    meterState={freq:current.freq,history:[],sumL:0,sumR:0,max:0,peak:0,time:now};
 const a=meterState,dt=Math.min(.25,(now-a.time)/1000);
 a.time=now;a.max=Math.max(a.max,p);a.peak=Math.max(p,a.peak-38*dt);
 let left=10**(m.audio_left_rms_dbfs/10),right=10**(m.audio_right_rms_dbfs/10);
 if(m.pilot_percent<=2){left=right=0;a.history.forEach(e=>{e.left=0;e.right=0});a.sumL=a.sumR=0}
 a.history.push({time:now,p,left,right});
 a.sumL+=left;a.sumR+=right;
 while(now-a.history[0].time>3000){
   const old=a.history.shift();a.sumL-=old.left;a.sumR-=old.right;
 }
 let h=0;
 for(const e of a.history)if(now-e.time<=2000)h=Math.max(h,e.p);
 for(const id of ['dev2s','deviation'])$(id).textContent=h.toFixed(1);
 setReading($('devMax'),a.max.toFixed(1));
 $('deviation').classList.toggle('over',h>75);
 for(const id of ['devMeter','miniDev']){
   $(id).style.width=Math.min(a.peak,100)+'%';
   $(id).style.background=a.peak>75?'#d64c1d':'#2556c1';
 }
 for(const id of ['devHoldMark','miniHold'])$(id).style.left=Math.min(99.6,h)+'%';
 $('devMaxMark').style.left=Math.min(99.6,a.max)+'%';
 const mono=m.pilot_percent<=2,silent=Math.max(a.sumL,a.sumR)/a.history.length<1e-6;
 const db=mono||silent?0:10*Math.log10(Math.max(1e-12,a.sumL)/Math.max(1e-12,a.sumR));
 setReading($('lrValue'),mono?'Моно':silent?'Пауза':Math.abs(db)<.05?'0,0 дБ':(db>0?'L +':'R +')+Math.abs(db).toFixed(1)+' дБ');
 const w=Math.min(50,Math.abs(db)*50/6);
 Object.assign($('lrFill').style,{left:(db>0?50-w:50)+'%',width:w+'%',background:db>0?'#2556c1':'#d95421'});
}
function stationCandidates(points){
 if(!points||points.length<20)return [];
 const threshold=+$('sensitivity').value,peaks=[];
 for(let i=0;i<points.length;i++){
    const p=points[i];
    if(p.level<=(points[i-1]?.level??-130)||p.level<(points[i+1]?.level??-130))continue;
    const around=[];
    for(let j=Math.max(0,i-12);j<=Math.min(points.length-1,i+12);j++)
       if(Math.abs(j-i)>=2&&points[j].level>-110)around.push(points[j].level);
    if(around.length<5)continue;
    around.sort((a,b)=>a-b);
    const above=p.level-around[Math.floor(around.length*.30)];
    if(above>=threshold)peaks.push({...p,above});
 }
 return peaks.sort((a,b)=>b.level-a.level).slice(0,48).sort((a,b)=>a.freq-b.freq);
}
let legacyPanel=false,gainEdit=false,rxPending=false;
function bindReceiver(){
 const mode=$('gainMode'),box=$('gainDB'),slider=$('sensitivity');
 const showThreshold=()=>{$('thresholdRead').textContent='+'+slider.value+' дБ к фону';updateStations()};
 slider.value=localStorage.getItem('scopeThreshold')||5;
 slider.oninput=showThreshold;
 slider.onchange=async()=>{
    localStorage.setItem('scopeThreshold',slider.value);
    if(!legacyPanel)try{await post('/api/receiver',{threshold:+slider.value})}
    catch(e){$('gainNote').textContent=e.message}
 };
 showThreshold();
 function sync(d){
   $('gainRead').textContent=(d.demo?'Демо · ':'')+d.db+' дБ';
   if(!gainEdit){
      if(confirmed&&confirmed!==key(d)&&(d.mode==='manual'||mode.value!==d.mode))resetTraces();
      confirmed=key(d);mode.value=d.mode;box.value=d.db
   }
   mode.disabled=false;box.disabled=mode.value!=='manual';showGain();
   $('applyGain').disabled=rxPending;
   if(document.activeElement!==slider&&d.threshold&&slider.value!=d.threshold){
      slider.value=d.threshold;showThreshold();
   }
   $('gainNote').textContent=box.disabled?'Общий вход для приёма и записи A/B':'Изменения сразу действуют на RX1 и A/B';
 }
 function showGain(){
   $('gainValue').textContent=box.value+' дБ'+(box.disabled?' · АРУ':'');
   box.setAttribute('aria-valuetext',box.value+' дБ');
 }
 let pending=null,lastWrite=-Infinity,timer=0,editSeq=0,confirmed='';
 const key=v=>v.mode+':'+(v.mode==='manual'?v.db:'');
 function queueGain(final=false){
   const v={mode:mode.value,db:+box.value};
   if(v.mode==='manual'&&!box.checkValidity())return;
   gainEdit=true;
   pending={v,seq:++editSeq,final};
   flushGain()
 }
 async function flushGain(){
   if(rxPending||!pending)return;
   clearTimeout(timer);
   const wait=85-(performance.now()-lastWrite);
   if(wait>0&&!pending.final){timer=setTimeout(flushGain,wait);return}
   const {v,seq}=pending;pending=null;
   if(confirmed===key(v)){gainEdit=false;return}
   rxPending=true;lastWrite=performance.now();$('applyGain').disabled=true;
   try{
      const d=await post('/api/receiver',v);
      confirmed=key(d);resetTraces();
      $('gainRead').textContent=(d.demo?'Демо · ':'')+d.db+' дБ';
      if(seq===editSeq){gainEdit=false;sync(d)}
   }catch(e){
      if(seq===editSeq){gainEdit=false;$('gainNote').textContent=e.message}
   }finally{
      rxPending=false;$('applyGain').disabled=false;
      if(pending)flushGain()
   }
 }
 mode.onchange=()=>{pending=null;editSeq++;gainEdit=true;box.disabled=mode.value!=='manual';showGain()};
 box.oninput=()=>{showGain();if(mode.value==='manual')queueGain()};
 box.onchange=()=>{if(mode.value==='manual')queueGain(true)};
 $('applyGain').onclick=()=>queueGain(true);
 async function refresh(){
   if(rxPending||legacyPanel||gainEdit)return;
   try{
     let r=await fetch('/api/receiver',{cache:'no-store'});
     if(r.status===404){
       legacyPanel=true;$('gainRead').textContent='АРУ · медленная';
       $('gainNote').textContent='Плата 1.0 · усиление и порог обхода доступны после установки 1.1. Порог списка работает здесь.';
       document.querySelector('.rxline').hidden=true;
       return;
     }
     let d=await r.json();if(!r.ok)throw Error(translated(d.error));
     if(!gainEdit&&!rxPending)sync(d);
   }catch(e){$('gainNote').textContent=e.message}
 }
 refresh();setInterval(refresh,2600);
}


let rfFreq=null,reference=null;
function maskLevel(mode,k){
 k=Math.abs(k);
 if(mode==='gost'){
   if(k<200)return null;
   return k<=300?-80-(k-200)*.2:-100-20*Math.log(k/300)/Math.log(2000/300);
 }
 return k<=100?0:k<=200?-.8*(k-100):k<=300?-80-.05*(k-200):-85;
}
function channelPlot(m){
 if(!m.rf_spectrum?.length)return null;
 if(rfFreq!==current.freq){rfFreq=current.freq;reference=null;delete smoothing.channel}
 const raw=m.rf_spectrum, live=filtered('channel',raw,.22),mode=$('maskMode').value,mask=mode!=='off';
 const span=(current.rf_span_hz||768000)/1000,center=current.freq,lo=mask?-120:-110;

 const power=10**(m.power_dbfs/10);
 reference=reference===null?power:reference+.15*(power-reference);
 const ref=mask?10*Math.log10(Math.max(reference,1e-12)):0;
 const d=traceLive('channel')?live:accumulate('channel',raw,center+':'+mode+':'+span,true,ref);
 const offset=traceLive('channel')?ref:0;
 if(offscreen.has('rfChart'))return live;
 const p=basePlot('rfChart',lo,0,'',mask?6:5),{x,L,T,aw,ah}=p,base=T+ah;
 const fx=k=>L+(k/span+.5)*aw,fy=y=>T+clamp(y,lo,0)/lo*ah;
 setReading($('maskUnit'),mask?'дБ от канала':'dBFS');
 setReading($('maskNote'),mask?((mode==='gost'?'ГОСТ, рис. 1 · от ±200 кГц':'ETSI, табл. 4.4')+' · '+(raw.length===768?'полоса ≈1 кГц':'пиковые точки 1.0')+'. Ориентир по эфиру. Шум и соседние станции входят в спектр.'):'Абсолютная цифровая шкала · dBFS');
 x.font='11px Consolas';x.textAlign='center';
 for(let j=0;j<=6;j+=aw<410?2:1){
   const k=span*(j/6-.5);
   x.fillStyle='#59657c';x.fillText(mask?(k>0?'+':'')+Math.round(k):(center+k/1000).toFixed(2),fx(k),p.h-11);
 }
 if(mask)x.fillText('Отстройка · кГц',fx(0),p.h-1);
 x.save();x.beginPath();x.rect(L,T,aw,ah);x.clip();
 if(mask){
   for(const k of [-300,-200,-100,100,200,300]){
      x.fillStyle='#bcc4d3';x.fillRect(fx(k),T,1,ah)
   }
 }
 x.beginPath();
 d.forEach((v,i)=>{const a=L+(i+.5)*aw/d.length,b=fy(v-offset);if(!i)x.moveTo(a,b);else x.lineTo(a,b)});
 x.strokeStyle='#234fb9';x.lineWidth=1.5;x.stroke();x.lineTo(L+aw,base);x.lineTo(L,base);x.fillStyle='#b8cef588';x.fill();
 if(mask){
   for(let sign of [-1,1]){
     x.beginPath();
     let start=mode==='gost'?200:0;
     for(let k=start;k<=span/2;k++){
       const y=fy(maskLevel(mode,k));
       if(k===start)x.moveTo(fx(k*sign),y);else x.lineTo(fx(k*sign),y)
     }
     x.strokeStyle='#ce4115';x.lineWidth=2.3;x.stroke();
     x.lineTo(fx(sign*span/2),T);x.lineTo(fx(start*sign),T);x.fillStyle='#ed6d2010';x.fill();
     if(aw>320&&span>=600){
       x.fillStyle='#af360f';x.font='bold 11px Consolas';
       for(const k of [200,300])x.fillText(maskLevel(mode,k),fx(sign*k),fy(maskLevel(mode,k))-6);
     }
   }
 }
 x.restore();
 return live;
}



function bindTools(){
 $('resultAnchor').after($('reportResult'));
 $('pdfLang').value=pageLang;
 let pdfBase='';
 const pdfLink=()=>{$('reportPDF').href=pdfBase+'&lang='+$('pdfLang').value};
 $('pdfLang').onchange=pdfLink;
 const report=$('reportBox'),system=$('systemBox'),run=$('reportRun'),file=$('updateFile'),install=$('updateRun');
 let revision,selected=0,busy=false,activeID='',generation=0,reportError='',pending=false,dial=null;
 const clock=sec=>Math.floor(sec/60)+':'+String(sec%60).padStart(2,'0');
 const api=async(path,init={})=>{
   const r=await fetch(path,{cache:'no-store',...init});
   if(!r.ok)throw Error(translated((await r.json()).error)||'HTTP '+r.status);
   return r.json()
 };
 for(const d of [report,system]){
    d.querySelector('.dismiss').onclick=()=>{if(d!==system||!busy)d.close()};
    d.oncancel=e=>{if(d===system&&busy)e.preventDefault()};
 }
 let historyKey='';
 function showReport(d){
    if(report.open && historyKey!==(d.pdf||'-')){
       historyKey=d.pdf||'-';refreshHistory()
    }
    activeID=d.active?d.id:'';
    const freq=d.active?d.freq:current?.freq;
    if(freq!==dial){$('reportStation').value='';dial=freq}
    $('reportFreq').textContent=freq?freq.toFixed(2)+' МГц':'Нет приёма';
    $('reportForm').hidden=d.active;
    $('reportLive').hidden=!d.active;
    $('openReport').textContent=d.active?'Замер · '+clock(d.seconds-d.elapsed):d.pdf?'PDF готов':'Отчёт PDF';
    $('openReport').classList.toggle('highlight',!!d.pdf||d.active);
    $('reportNote').textContent=reportError||d.message||'';
    run.disabled=!!activeID||!freq||pending;
    if(d.active){
       $('reportClock').textContent=clock(d.elapsed)+' / '+clock(d.seconds);
       $('reportBar').max=d.seconds;$('reportBar').value=d.elapsed
    }
    $('reportResult').hidden=!d.pdf;
    if(!d.pdf){$('openReport').classList.remove('perfect','unrated');$('openReport').title=''}
    if(d.pdf){
       pdfBase=d.pdf;pdfLink();
       const q=d.quality;
       displayScore(d);
       const rows=q.rows.map(r=>{
          const el=document.createElement('p');
          el.textContent=r.name+' · '+r.value+(r.cost?' (−'+r.cost.toFixed(1)+')':'');return el
       });
       $('gradeRows').replaceChildren(...rows);
       $('reportLast').textContent=d.last;
       $('reportSummary').textContent='Пик девиации '+d.peak.toFixed(2)+' кГц · Макс. MPX за 60 с '+d.mpx.toFixed(2)+' dBr · RDS '+d.good+' групп'+(d.clips?' · Перегрузка АЦП!':'')
    }
 }
 async function refreshReport(){
   if(pending)return;
   const epoch=++generation;
   try{const d=await api('/api/report?lang='+pageLang);if(epoch===generation)showReport(d)}
   catch(e){if(epoch===generation){run.disabled=true;$('reportNote').textContent='Данные недоступны. '+e.message}}
 }
 async function changeReport(start){
   if(pending)return;
   generation++;pending=true;reportError='';run.disabled=$('reportStop').disabled=true;
   try{
     if(start){
       if(!dial||dial!==current?.freq)throw Error('Частота изменилась. Проверьте настройку.');
       const d=await post('/api/report?lang='+pageLang,{profile:$('reportProfile').value,freq:dial,seconds:+$('reportDuration').value,site:$('reportSite').value,station:$('reportStation').value,now:Date.now(),offset:-new Date().getTimezoneOffset()});
       showReport(d)
     }else showReport(await api('/api/report?lang='+pageLang+'&id='+encodeURIComponent(activeID),{method:'DELETE'}))
   }catch(e){reportError=e.message;$('reportNote').textContent=reportError}
   finally{pending=false;$('reportStop').disabled=false;refreshReport()}
 }
 $('openReport').onclick=()=>{reportError='';run.disabled=true;historyKey='';historyTab(false);report.showModal();report.scrollTop=0;refreshReport()};
 run.onclick=()=>changeReport(true);
 $('reportStop').onclick=()=>changeReport(false);
 refreshReport();
 let ticks=0;
 setInterval(()=>{if(!busy&&(report.open||activeID||++ticks%8===0))refreshReport()},1000);
 const notice=(s,err=false)=>{$('updateNote').textContent=s;$('updateNote').classList.toggle('warn',err)};
 const netForm=$('netForm'),netFields=$('netFields'),netName=$('netName'),netMode=$('netMode'),netAddress=$('netAddress'),netPrefix=$('netPrefix'),netRestart=$('netRestart');
 let destination='',needsSystem=false,netEpoch=0;
 function netStatus(message,warn=false){
    $('netInfo').textContent=message;
    $('netInfo').classList.toggle('warn',warn)
 }
 function showNetLinks(text){
    netStatus(text);
    const info=$('netInfo');
    destination.split(' · ').forEach(url=>{
       const a=document.createElement('a');
       a.textContent=url;a.href=url;a.rel='noopener noreferrer';a.target='_blank';
       info.append(document.createElement('br'),a)
    })
 }
 function netModeChange(){
    const fixed=netMode.value==='static';
    $('netStatic').hidden=!fixed;
    netAddress.required=netPrefix.required=fixed;
    netAddress.disabled=netPrefix.disabled=!fixed;
    $('netModeHelp').textContent=fixed?'Выберите свободный адрес в своей сети. Для маски 255.255.255.0 укажите 24.':'Роутер выдаёт адрес по DHCP. Без ответа доступен прямой адрес 10.0.9.126. Короткое имя зависит от DNS роутера.'
 }
 function renderNetwork(d,saved=false){
    const c=d.config,a=d.active;
    $('netNow').textContent=[d.direct?'DHCP · резерв':(a.mode==='dhcp'?'DHCP':'IPv4'),d.ip].filter(Boolean).join(' · ');
    $('netActive').textContent=a.name+'.local';
    $('netMac').textContent=a.mac;
    netFields.disabled=!d.available;
    netName.value=c.name;netMode.value=c.mode;
    netAddress.value=c.address||d.ip.split('/')[0]||'';
    netPrefix.value=c.prefix||Number(d.ip.split('/')[1])||24;
    netModeChange();
    const card=d.ip_file==='active',badFile=d.ip_file==='invalid';
    netMode.disabled=card;
    if(card)netAddress.disabled=netPrefix.disabled=true;
    $('fileIP').hidden=!card&&!badFile;
    $('fileIP').classList.toggle('warn',badFile);
    $('fileIP').textContent=card?'IP задан в файле IP.txt на карте. Очистите файл и перезапустите плату, чтобы вернуться к адресу из настроек.':'Ошибка IP.txt. Укажите один адрес, например 192.168.1.126, или DHCP. Сейчас действуют настройки платы.';
    $('netModeHelp').hidden=card;
    netRestart.hidden=!d.pending||!d.available;
    netRestart.disabled=false;
    destination='http://'+c.name+'.local/'+(c.mode==='static'?' · http://'+c.address+'/':'');
    if(!d.available)netStatus('Для настройки сети нужны SD и системное обновление .fms.');
    else if(d.pending)showNetLinks('После перезагрузки откройте ');
    else netStatus(saved?'Настройки совпадают с текущими.':'Сохранённые изменения вступят в силу при следующей загрузке.')
 }
 async function loadNetwork(){
    const epoch=++netEpoch;
    netFields.disabled=true;netRestart.hidden=true;
    try{const d=await api('/api/network');if(epoch===netEpoch)renderNetwork(d)}
    catch(e){if(epoch===netEpoch)netStatus(e.message,true)}
 }
 netMode.onchange=netModeChange;
 netForm.oninput=()=>{netRestart.hidden=true;netStatus('Сохранённые изменения вступят в силу при следующей загрузке.')};
 netForm.onsubmit=async e=>{
    e.preventDefault();
    if(netFields.disabled||busy)return;
    const c={name:netName.value.trim().toLowerCase(),mode:netMode.value};
    if(c.mode==='static'){c.address=netAddress.value.trim();c.prefix=Number(netPrefix.value)}
    const epoch=++netEpoch;
    netFields.disabled=true;
    try{const d=await post('/api/network',c);if(epoch===netEpoch)renderNetwork(d,true)}
    catch(err){if(epoch===netEpoch){netStatus(err.message,true);netFields.disabled=false}}
 };
 netRestart.onclick=async()=>{
    if(busy||!confirm('Перезагрузить плату? После запуска откройте '+destination))return;
    netRestart.disabled=true;
    try{
       await post('/api/network?reboot=1',{});
       netFields.disabled=true;
       showNetLinks('Плата перезагружается. Откройте ')
    }catch(err){netStatus(err.message,true);netRestart.disabled=false}
 };
 const timeForm=$('timeForm'),server=$('timeServer'),gateway=$('timeGateway'),dns=$('timeDNS');
 const sources={ntp:'NTP · синхронизировано',hold:'Последняя сверка NTP',browser:'Время браузера',system:'Часы системы',none:'Время браузера'};
 const timeIssues={network:'Проверьте подключение Ethernet.',route:'Нет маршрута до сервера. Задайте шлюз или IP местного сервера.',dns:'Не удалось определить адрес. Укажите DNS или IP сервера.',reply:'Нет корректного ответа NTP. Проверьте адрес и UDP 123.'};
 let baseMs=Date.now(),tickAt=performance.now(),timeEditing=false,timeRequest=0,timeSaving=false,retryTime=0;
 function tick(){
    const t=new Date(baseMs+performance.now()-tickAt);
    setReading($('dialTime'),t.toTimeString().slice(0,8));
    if(system.open)setReading($('timeReading'),t.toLocaleString(pageLang,{hour12:false}))
 }
 function renderTime(d){
    const fromPC=d.source==='none';
    baseMs=fromPC?Date.now():d.now_ms;tickAt=performance.now();
    tick();
    const label=sources[d.source]||'-';
    $('dialTime').title=label+' · '+Intl.DateTimeFormat().resolvedOptions().timeZone;
    $('timeSource').textContent=d.syncing?'Сверка...':label;
    $('timeSource').dataset.synced=String(d.source==='ntp');
    $('timeSync').textContent=d.last_sync?new Date(d.last_sync).toLocaleString(pageLang,{hour12:false}):'-';
    $('timeSync').title=d.last_server||'';
    if(!timeEditing){
      server.value=d.config.server;gateway.value=d.config.gateway;dns.value=d.config.dns;
      $('timeMessage').textContent=timeIssues[d.error]||'';
      $('timeMessage').classList.toggle('warn',!!d.error)
    }
    $('timeSave').disabled=!d.enabled||d.syncing;
    clearTimeout(retryTime);
    if(d.syncing)retryTime=setTimeout(loadTime,1000)
 }
 async function loadTime(){
    if(timeSaving)return;
    const id=++timeRequest;
    try{const d=await api('/api/time');if(id===timeRequest)renderTime(d)}
    catch(e){if(id===timeRequest){$('timeSource').textContent='Нет связи';$('timeSource').dataset.synced='false';$('dialTime').title='Нет связи'}}
 }
 timeForm.oninput=()=>{timeEditing=true;$('timeMessage').textContent=''};
 timeForm.onsubmit=async e=>{
    e.preventDefault();
    if(timeSaving)return;
    timeRequest++;timeSaving=true;$('timeSave').disabled=true;
    try{
       const d=await post('/api/time',{server:server.value.trim(),gateway:gateway.value.trim(),dns:dns.value.trim()});
       timeEditing=false;renderTime(d)
    }catch(err){
       const msg={'Invalid NTP server, DNS or gateway':'Проверьте сервер, DNS и шлюз.','Please retry in 15 s':'Повторите через 15 с.'};
       $('timeMessage').textContent=msg[err.message]||err.message;$('timeMessage').classList.add('warn');$('timeSave').disabled=false
    }finally{timeSaving=false}
 };
 tick();loadTime();setInterval(tick,250);
 setInterval(()=>{if(!document.hidden)loadTime()},15000);
 document.addEventListener('visibilitychange',()=>{if(!document.hidden)loadTime()});
 $('dialTime').onclick=()=>{$('openSystem').click();$('timePanel').open=true;server.focus()};
 $('dialLock').onclick=()=>{$('openSystem').click();$('timingMonitor').scrollIntoView({block:'nearest'})};
 $('manageOutputs').onclick=()=>{system.close();$('aoip').open=true;$('aoip').scrollIntoView({block:'center'});$('aoip').querySelector('summary').focus()};
 const clockForm=$('clockForm'),clockSlider=$('clockSlider'),clockCode=$('clockCode');
 let clockEdit=false,clockPending=false,clockRequest=0;
 const clockPhases={
   warming:'Стабилизация опоры',waiting:'Ожидание опоры',hold:'Удержание кода',manual:'Ручной режим',paused:'Пауза на время замера',
   measuring:'Измерение',adjusting:'Подстройка',confirming:'Проверка',stable:'Стабильно',
   dac:'Нет подтверждения ЦАП',response:'Проверьте отклик ЦАП',range:'Предел подстройки'
 };
 function renderClock(d){
    $('clockStatus').hidden=$('clockControls').hidden=!d.available;
    $('clockPhase').dataset.lock=String(d.phase==='stable');
    if(!d.available)return;
    $('clockMode').textContent=d.auto?'Авто · 10 МГц':'Ручное';
    $('clockPhase').textContent=(clockPhases[d.phase]||'-')+(d.phase==='confirming'?' '+d.stable+'/3':'');
    $('clockError').textContent=Number.isFinite(d.error_ppm)?d.error_ppm.toFixed(3)+' ppm':'-';
    $('clockSaved').textContent=d.saved>=0?d.saved+(d.saved_auto?' · Авто':' · Вручную'):(d.writable?'Пусто':'-');
    if(!clockEdit&&d.code>=0)clockCode.value=clockSlider.value=d.code;
    const warning={protected:'EEPROM защищена. Чужие или неоднозначные данные оставлены без изменений.',absent:'Хранилище недоступно. Проверьте установку полного пакета .fms.',fault:'Ошибка проверки EEPROM. Дальнейшая запись заблокирована.'};
    $('clockWarning').textContent=warning[d.storage]||'';
    $('clockAuto').disabled=clockPending||d.auto&&!['dac','response','range'].includes(d.phase);
    $('clockManual').disabled=clockPending;
 }
 async function loadClock(){
    if(!system.open||clockPending)return;
    const id=++clockRequest;
    try{const d=await api('/api/clock');if(id===clockRequest)renderClock(d)}
    catch(e){if(id===clockRequest)$('clockStatus').hidden=$('clockControls').hidden=true}
 }
 async function changeClock(auto){
    if(clockPending||(!auto&&!clockForm.reportValidity()))return;
    clockRequest++;clockPending=true;
    $('clockManual').disabled=$('clockAuto').disabled=true;
    try{
       const d=await api('/api/clock',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(auto?{auto:true}:{auto:false,code:clockCode.valueAsNumber})});
       clockEdit=clockPending=false;
       renderClock(d)
    }catch(e){$('clockWarning').textContent=e.message;clockPending=false;$('clockManual').disabled=$('clockAuto').disabled=false}
 }
 clockSlider.oninput=()=>{clockEdit=true;clockCode.value=clockSlider.value};
 clockCode.oninput=()=>{clockEdit=true;if(clockCode.validity.valid)clockSlider.value=clockCode.value};
 clockForm.onsubmit=e=>{e.preventDefault();changeClock(false)};
 $('clockAuto').onclick=()=>changeClock(true);
 setInterval(loadClock,1000);
 $('openSystem').onclick=async()=>{
    loadNetwork();
    system.showModal();timeEditing=false;loadTime();clockEdit=false;loadClock();file.value='';selected=0;install.disabled=file.disabled=true;
    try{
       const d=await api('/api/update');
       revision=d.revision;needsSystem=!!d.needsSystem;$('releaseId').textContent='Сборка '+revision;
       file.disabled=!d.available;
       const stale=d.version&&$('appBuild').textContent!=='LibreFMscope '+d.version;
       notice(stale?'Программа на плате обновлена. Обновите страницу.':!d.available?'Установка доступна на плате с SD.':needsSystem?
         'Для обновления ПЛИС выберите .fms этой же или более новой сборки.':'Ожидается пакет новее сборки '+revision+'.')
    }catch(e){notice(e.message,true)}
 };
 file.onchange=async()=>{
   selected=0;install.disabled=true;const f=file.files[0];if(!f)return;
   try{
     const full=/\.fms$/i.test(f.name);
     if(!/\.fm[us]$/i.test(f.name)||f.size<=128||f.size>(full?64:20)*1024*1024)throw Error('Проверьте размер и формат пакета.');
     const data=await f.slice(0,12).arrayBuffer();
     if(file.files[0]!==f)return;
     if(new TextDecoder().decode(data.slice(0,8))!==(full?'FMSCOPE2':'FMSCOPE1'))throw Error('Формат пакета не распознан.');
     const next=new DataView(data).getUint32(8,true);
     if(next<revision||(next===revision&&!(full&&needsSystem)))throw Error('Эта сборка уже установлена или устарела.');
     selected=next;install.disabled=false;
     notice('Сборка '+revision+' → '+next+'. Перед установкой плата проверит подпись.'+(full?' Вся система и ПЛИС. Не отключайте питание до завершения.':''),full)
   }catch(e){notice(e.message,true)}
 };
 const progress=$('updateProgress');
 function upload(f){
   return new Promise((ok,fail)=>{
      const x=new XMLHttpRequest();
      x.open('POST','/api/update');x.timeout=240000;x.responseType='json';
      x.setRequestHeader('Content-Type','application/octet-stream');
      x.upload.onprogress=e=>{if(e.lengthComputable){progress.value=100*e.loaded/e.total;if(e.loaded===e.total)notice('Проверка подписи и запись на SD…')}};
      x.onload=()=>x.status===200&&x.response?.restarting&&x.response.revision===selected?ok():fail(Error(translated(x.response?.error)||'Установка отклонена'));
      x.onerror=x.ontimeout=()=>fail(Error('Связь прервалась. Проверьте версию платы перед повторной попыткой.'));
      x.send(f)
   })
 }
 install.onclick=async()=>{
    if(!selected||busy||!file.files.length)return;
    const dismiss=system.querySelector('.dismiss');
    busy=true;install.disabled=file.disabled=dismiss.disabled=true;
    let accepted=false;
    try{
       notice('Проверка состояния приёмника…');
       const [rx,st,settings,a,d]=await Promise.all(['receiver','status','scan','archive','report'].map(k=>api('/api/'+k)));
       if(st.scanning||settings.scanning||d.active||a.channels.some(x=>x.Active||x.Stopping))throw Error('Завершите замер, обход и записи A/B.');
       const {mode,db,threshold}=rx;
       notice('Передача пакета…');progress.hidden=false;progress.value=0;
       const full=/\.fms$/i.test(file.files[0].name);
       await upload(file.files[0]);accepted=true;
       notice(full?'Перезагрузка платы… Не отключайте питание до завершения.':'Плата перезапускает приложение…');progress.removeAttribute('value');
       const deadline=Date.now()+(full?180000:90000);
       let ready=false;
       while(Date.now()<deadline){
          await new Promise(resolve=>setTimeout(resolve,2000));
          try{
            const v=await api('/api/update',{signal:AbortSignal.timeout(3500)});
            if(v.revision!==selected||v.model!=='LibreFMscope'||(full&&v.needsSystem))continue;
            const live=await api('/api/status',{signal:AbortSignal.timeout(3500)});
            if(live.streaming&&!live.error){ready=true;break}
          }catch{}
       }
       if(!ready)throw Error('Нет подтверждения запуска. Проверьте связь с платой и настройки RX1.');
       notice('Установлена сборка '+selected+'. Восстановление настроек…');
       await post('/api/receiver',{mode,db,threshold});
       await post('/api/tune',{mhz:st.freq});
       if(settings.interval_seconds)await post('/api/scan-settings',{interval_seconds:settings.interval_seconds});
       location.reload()
    }catch(e){
       notice(e.message+(accepted?' Проверьте частоту и усиление вручную.':''),true);
       busy=false;progress.hidden=true;dismiss.disabled=false;file.disabled=install.disabled=accepted
    }
 };
}


// Optional 32 ms observation. Use one real 8192-sample frame, without zero padding.
// Rotate each bin by -n times the measured pilot phase before averaging.
// Absolute phase depends on frame alignment, while this residual does not.
// R is the mean resultant length of the unit vectors (circular statistics).
let harmonics=null;
function clearHarmonics(){
 harmonics=null;
 $('harmResults').hidden=true;
 $('harmEnable').hidden=$('fftMode').value==='8192';
 $('harmState').textContent=$('harmEnable').hidden?'-':'FFT 8192';
}
function observeHarmonics(re,im,norm,freq,now){
 if(!$('pilotHarmonics').open||current?.scanning)return;
 const pilot=Math.hypot(re[608],im[608]);
 if(pilot*norm<=.02 || !Number.isFinite(pilot)){
   clearHarmonics();$('harmState').textContent='Пилот не обнаружен';return
 }
 const phase=Math.atan2(im[608],re[608]);
 if(!harmonics||harmonics.freq!==freq||now-harmonics.last>600){
   clearHarmonics();
   harmonics={freq,queue:[],sum:new Float64Array(17),paint:-Infinity};
 }
 const a=harmonics,frame=new Float64Array(17);a.last=now;
 frame[16]=pilot;
 for(let n=2;n<=5;n++){
    const i=608*n,k=(n-2)*4,c=Math.cos(n*phase),s=Math.sin(n*phase);
    const x=re[i]*c+im[i]*s,y=im[i]*c-re[i]*s,z=Math.hypot(x,y);
    frame[k]=x;frame[k+1]=y;
    if(z>0){frame[k+2]=x/z;frame[k+3]=y/z}
 }
 a.queue.push({now,frame});
 for(let k=0;k<17;k++)a.sum[k]+=frame[k];
 while(a.queue.length>384||a.queue[0].now<now-10000){
    const old=a.queue.shift().frame;
    for(let k=0;k<17;k++)a.sum[k]-=old[k]
 }
 if(now-a.paint<250)return;
 a.paint=now;
 const count=a.queue.length;
 $('harmState').textContent=((now-a.queue[0].now)/1000).toFixed(1)+' с · '+count+' кадр.';
 if(count<30)return;
 const body=$('harmBody');
 if(!body.rows.length)for(let n=2;n<=5;n++){
    const row=body.insertRow();
    for(let j=0;j<4;j++)row.insertCell();
    row.cells[0].textContent='H'+n+' · '+n*19+' кГц';
 }
 for(let j=0;j<4;j++){
    const k=j*4,cells=body.rows[j].cells;
    const db=20*Math.log10(Math.hypot(a.sum[k],a.sum[k+1])/a.sum[16]);
    const stability=Math.hypot(a.sum[k+2],a.sum[k+3])/count;
    cells[1].textContent=db< -120?'< −120':db.toFixed(1);
    cells[2].textContent=stability<.2||db< -120?'-':Math.round(Math.atan2(a.sum[k+1],a.sum[k])*180/Math.PI)+'°';
    cells[3].textContent=stability.toFixed(3);
 }
 $('harmResults').hidden=false;
}

const detailedMPX=(()=>{
 const N=8192,rev=new Uint16Array(N),win=new Float32Array(N),re=new Float64Array(N),im=new Float64Array(N);
 const cos=new Float64Array(N/2),sin=new Float64Array(N/2);
 const db=new Float32Array(3201),avg=new Float32Array(3201);
 let previous=null;
 for(let k=0;k<N;k++){
    rev[k]=(rev[k>>1]>>1)|((k&1)<<12);
    const x=2*Math.PI*k/N;
    win[k]=.5-.5*Math.cos(x);
    if(k<N/2){cos[k]=Math.cos(x);sin[k]=-Math.sin(x)}
 }
 return function(samples,freq){
   let mean=0;for(let i=0;i<N;i++)mean+=samples[i];mean/=N;
   for(let i=0;i<N;i++){re[rev[i]]=(samples[i]-mean)*win[i];im[i]=0}
   for(let len=2;len<=N;len*=2){
      const half=len>>1,step=N/len;
      for(let base=0;base<N;base+=len){
         for(let j=0,k=0;j<half;j++,k+=step){
           const a=base+j,b=a+half,c=cos[k],s=sin[k];
           const tr=c*re[b]-s*im[b],ti=c*im[b]+s*re[b];
           re[b]=re[a]-tr;im[b]=im[a]-ti;re[a]+=tr;im[a]+=ti
         }
      }
   }
   const norm=4*256000/(N*65536*75000);
   observeHarmonics(re,im,norm,freq,performance.now());
   for(let k=0;k<db.length;k++){
     db[k]=10*Math.log10(Math.max(1e-12,(re[k]*re[k]+im[k]*im[k])*norm*norm));
     avg[k]=previous===freq ? .9*avg[k]+.1*db[k]:db[k]
   }
   previous=freq;
   return [db,avg]
 }
})();
let frameAbort,frameEpoch=0;
function bindSpectrum(){
 const mode=$('fftMode'),zoom=$('fftZoom');
 mode.value=localStorage.getItem('fftLength')==='8192'?'8192':'2048';
 zoom.value=localStorage.getItem('fftZoom')||'0';
 if(!zoom.value)zoom.value='0';
 function sync(){
    zoom.disabled=mode.value==='2048';
    $('fftStep').textContent=zoom.disabled?'125 Гц':'31,25 Гц';
    localStorage.setItem('fftLength',mode.value);localStorage.setItem('fftZoom',zoom.value)
 }
 sync();
 mode.onchange=()=>{pendingFrame=latest=null;sync();clearHarmonics();clearTrace(traces.mpx);frameEpoch++;frameAbort?.abort()};
 $('pilotHarmonics').ontoggle=clearHarmonics;
 $('harmEnable').onclick=()=>{mode.value='8192';mode.onchange()};
 clearHarmonics();
 zoom.onchange=sync
}
function drawMPX(m){
 let d=m.mpx_spectrum,average=m.mpx_average;
 const detail=$('fftMode').value==='8192';
 if(detail&&m.rawMPX){[d,average]=detailedMPX(m.rawMPX,current.freq)}
 if(!d?.length)return;
 const a=traces.mpx,persist=a?.picker.value==='persist';
 if(!persist&&!traceLive('mpx')){d=accumulate('mpx',d,current.freq);average=null}
 if(offscreen.has('mpxChart'))return;
 const focus=detail&&m.rawMPX?+$('fftZoom').value:0;
 const low=focus?focus-4:0,high=focus?focus+4:100;
 const p=basePlot('mpxChart',-95,0,'Частота · кГц'),{x,L,T,aw,ah}=p;
 const px=k=>L+(k-low)/(high-low)*aw;
 x.save();x.beginPath();x.rect(L,T,aw,ah);x.clip();
 const first=Math.round(low/100*(d.length-1)),last=Math.round(high/100*(d.length-1));
 function plot(values,color,w,x=p.x){
   x.beginPath();x.lineWidth=w;x.strokeStyle=color;
   const cols=Math.min(Math.max(1,Math.floor(aw)),last-first+1);
   for(let j=0;j<cols;j++){
      const a=first+Math.floor(j*(last-first+1)/cols),b=first+Math.floor((j+1)*(last-first+1)/cols);
      let v=values[a],idx=a;
      for(let k=a+1;k<b;k++)if(values[k]>v){v=values[k];idx=k}
      const u=px(100*idx/(values.length-1)),y=T-clamp(v,-95,0)/95*ah;
      if(j)x.lineTo(u,y);else x.moveTo(u,y)
   }
   x.stroke()
 }
 if(persist){
   // Fade old strokes by elapsed time, not by frame count. One transparent
   // layer retains real traces without replaying hundreds of FFTs per frame.
   const now=performance.now(),key=[current.freq,d.length,low,high,aw,ah].join('/');
   if(!a.phosphor||a.key!==key){
     a.phosphor=document.createElement('canvas');
     a.phosphor.width=Math.ceil(aw);a.phosphor.height=Math.ceil(ah);
     a.key=key;a.n=0;a.last=now
   }
   const layer=a.phosphor.getContext('2d');
   layer.save();layer.globalCompositeOperation='destination-out';
   layer.fillStyle='rgba(0,0,0,'+(1-Math.exp(-(now-a.last)/1250))+')';
   layer.fillRect(0,0,a.phosphor.width,a.phosphor.height);layer.restore();
   layer.save();layer.translate(-L,-T);plot(d,'rgba(255,182,43,.12)',1.55,layer);layer.restore();
   a.last=now;a.n++;if(a.n<10||a.n%10===0)setReading(a.count,a.n>=10000?(a.n/1000).toFixed(1)+'k':String(a.n));
   x.fillStyle='#101e32';x.fillRect(L,T,aw,ah);
   x.fillStyle='#2c4056';
   for(let j=1;j<8;j++)x.fillRect(L,T+ah*j/8,aw,1);
   for(let j=1;j<10;j++)x.fillRect(L+aw*j/10,T,1,ah);
   x.drawImage(a.phosphor,L,T);
   plot(d,'#ffec82',1.3)
 }else{
   plot(d,'#184fc4',1.45);
   if(average?.length===d.length)plot(average,'#e86627af',1.4)
 }
 for(const freq of [19,38,57]){
    if(freq<low||freq>high)continue;
    const u=px(freq);x.strokeStyle='#79809477';x.setLineDash([3,4]);x.beginPath();x.moveTo(u,T);x.lineTo(u,T+ah);x.stroke();x.setLineDash([]);
    x.fillStyle=persist?'#cfdef2':'#58647b';x.textAlign='center';x.font='11px Consolas, monospace';x.fillText(freq+'k',u,T+12)
 }
 x.restore();x.fillStyle='#566379';x.textAlign='center';
 const count=focus?4:5;
 for(let j=0;j<=count;j++)x.fillText((low+(high-low)*j/count).toFixed(0),L+aw*j/count,p.h-12)
}



// The new registers are optional. A software-only update keeps working with
// the previous PL. Do not invent a comparison or clock reading on old boards.
function showInstrument(m,live){
 if(harmonics&&(!live||current.freq!==harmonics.freq||current.scanning||m.frame_seq<harmonics.seq))clearHarmonics();
 if(harmonics)harmonics.seq=m.frame_seq;
 const minute=live?m.minute:null,n=minute?.seconds||0;
 const over=n?100*minute.over/(n*256000):0;
 setReading($('minutePower'),n?(minute.power>0?'+':'')+minute.power.toFixed(2):'-');
 $('minutePower').classList.toggle('warn',n===60&&minute.power>0);
 setReading($('minuteOver'),n?(over>0&&over<.0001?'<0.0001':over.toFixed(over<1?4:2)):'-');
 $('minuteOver').classList.toggle('warn',n===60&&over>.001);
 setReading($('minuteWindow'),n===60?'60 с':n+' / 60 с');
 $('minuteFill').style.width=n/60*100+'%';
 showDuration(n,minute?.over||0);
 const pl=live?m.instrument:null;
 const span=minute?.offset_seconds??n;
 const carrierOK=span>0&&!current.scanning&&!current.error&&Number.isFinite(minute.offset_hz);
 const hz=v=>(v>=.05?'+':'')+(Math.abs(v)<.05?0:v).toFixed(1)+' Гц';
 const ref=Number.isFinite(pl?.ref_ppm),corrected=carrierOK&&ref&&Number.isFinite(pl?.offset_10mhz_hz);
 setReading($('carrierSource'),corrected?'С поправкой по 10 МГц':'От настройки RX1, без поправки');
 setReading($('carrierOffset'),carrierOK?hz(corrected?pl.offset_10mhz_hz:minute.offset_hz):'-');
 setReading($('carrierWindow'),carrierOK?'Среднее за '+span+' с':'-');
 $('carrierRefRow').hidden=!ref;
 setReading($('carrierOther'),corrected?'Без поправки':'Оценка по 10 МГц');
 setReading($('carrierRef'),corrected?hz(minute.offset_hz):Math.min(span,pl?.ref_windows||0)+' / '+Math.max(span,10)+' с');
  const dial=$('dialOffset'),lock=$('dialLock');
 const offset=carrierOK?hz(corrected?pl.offset_10mhz_hz:minute.offset_hz):'-';
 setReading(dial,'Δf '+offset);
 const raw=carrierOK&&!corrected;
 if(dial.dataset.raw!==String(raw))dial.dataset.raw=String(raw);
 const hint='Смещение несущей · '+(carrierOK?$('carrierSource').textContent+' · '+$('carrierWindow').textContent:'-');
 if(dial.title!==hint)dial.title=hint;
 const state=!live||!pl?'offline':!ref?'absent':pl.ref_locked?'lock':'wait';
 if(lock.dataset.state!==state){
   lock.dataset.state=state;
   lock.textContent={offline:'10 МГц · -',absent:'○ 10 МГц',wait:'10 МГц · ...',lock:'● 10 МГц LOCK'}[state];
   lock.title={offline:'Нет данных',absent:'Нет опоры 10 МГц. Удерживается код ЦАП.',wait:'Опора есть. Стабилизация частоты пока не подтверждена.',lock:'Частота стабилизирована. Три окна по 4 с в пределах ±0,08 ppm. Фаза не измеряется.'}[state]
 }
 $('filterCompare').hidden=!pl;
 $('timingMonitor').hidden=!pl;
 if(!pl)return;
 for(const [k,id] of ['normal','narrow'].entries()){
    $(id+'Peak').textContent=pl.window?pl.peak[k].toFixed(2)+' кГц':'-';
    $(id+'Count').textContent=pl.window?pl.over[k].toLocaleString(pageLang):'-'
 }
 const clock=x=>Number.isFinite(x)?(x>0?'+':'')+x.toFixed(3)+' ppm':'-';
 const led=$('refLED'),hasLED=typeof pl.led_10mhz==='boolean';
 led.hidden=$('refLEDNote').hidden=!hasLED;
 if(hasLED){
    setReading(led,pl.led_10mhz?'● D10 · есть опора':'○ D10 · нет опоры');
    led.classList.toggle('present',pl.led_10mhz)
 }
 setReading($('refReading'),clock(pl.ref_ppm));
 setReading($('ppsReading'),clock(pl.pps_ppm));
 setReading($('dacReading'),pl.trim??'-')
}

let savedItems=[],historyRequest=0,historyTimer=0;
function historyTab(show){
 $('newPanel').hidden=show;
 $('historyPanel').hidden=!show;
 $('newTab').setAttribute('aria-pressed',String(!show));
 $('historyTab').setAttribute('aria-pressed',String(show));
 $('reportBox').classList.toggle('comparing',show);
 if(show)refreshHistory();
 $('reportBox').scrollTop=0
}
async function refreshHistory(){
 const request=++historyRequest;
 clearTimeout(historyTimer);
 try{
    const response=await fetch('/api/reports',{cache:'no-store'});
    if(!response.ok)throw Error();
    const d=await response.json();
    if(request!==historyRequest)return;
    $('historyWarning').textContent=!d.enabled?'Хранилище недоступно. Скачайте последний отчёт.':d.failed?'Ошибка хранения. Проверьте карту и скачайте отчёт.':d.writing?'Сохраняем отчёт…':'';
    if(d.writing)historyTimer=setTimeout(refreshHistory,750);
    const prev=savedItems[0]?.ID;
    savedItems=d.items;
    $('historyStatus').textContent=(savedItems.length?'Замеров · '+savedItems.length+' / '+d.limit:'История пуста');
    if(prev!==savedItems[0]?.ID){
       $('historySearch').value='';
       $('pickA').replaceChildren();$('pickB').replaceChildren()
    }
    fillReports();
 }catch(e){if(request===historyRequest)$('historyWarning').textContent='История недоступна'}
}
function fillReports(){
 const search=$('historySearch').value.trim().replace(',','.').toLowerCase();
 const found=savedItems.filter(r=>[r.Frequency.toFixed(2),r.Station,r.Site,r.PS,r.PI].join(' ').toLowerCase().includes(search));
 $('historyControls').hidden=!savedItems.length;
 for(const [i,id] of ['pickA','pickB'].entries()){
    const pick=$(id),before=pick.value;
    pick.replaceChildren();
    for(const r of found){
       const stamp=r.Start.slice(0,16);
       const label=[r.Frequency.toFixed(2),r.Station,stamp,r.Seconds/60+' мин',r.Gain+' dB'].filter(Boolean).join(' · ');
       pick.add(new Option(label,r.ID))
    }
    if(found.some(r=>r.ID===before))pick.value=before;
    else if(found.length>i)pick.selectedIndex=i;
    else if(i===1)pick.selectedIndex=-1;
    pick.disabled=!found.length
 }
 compareReports()
}
const historyNotes={Score:'Score',Peak:'SurveyPeak',Over:'SurveyOver',Power:'SurveyPower',Pilot:'Pilot',Valid:'Valid',Errors:'Valid',Clips:'Clips',RMS:'RMS'};
function compareReports(){
 const box=$('comparison'),note=$('compareWarning');
 box.replaceChildren();note.textContent='';
 const [a,b]=['A','B'].map(side=>{
    const r=savedItems.find(item=>item.ID===$('pick'+side).value);
    const pdf=$('pdf'+side);pdf.hidden=!r;
    if(r)pdf.href='/api/reports/pdf?id='+encodeURIComponent(r.ID)+'&lang='+$('historyLang').value;
    return r
 });
 $('swapReports').disabled=!a||!b;
 if(!a){note.textContent='Совпадений нет';return}
 if(!b)note.textContent='Выберите второй замер для сравнения.';
 else if(a.ID===b.ID)note.textContent='Выбран один и тот же замер.';
 else if(a.Profile!==b.Profile||a.Seconds!==b.Seconds||a.Demo!==b.Demo||a.Build!==b.Build)
    note.textContent='Условия различаются. Сверьте профиль, длительность и версию перед сравнением.';
 const mode={manual:'Ручное',slow_attack:'Медленная АРУ',fast_attack:'Быстрая АРУ'};
 const profile={auto:'Авто',mono:'Моно',stereo:'Стерео'};
 function line(name,va,vb,delta,cls=''){
    const row=document.createElement('div');row.className='difference '+cls;
    for(const v of [name,va,vb,delta]){
       const cell=document.createElement('span');cell.textContent=v??'-';row.appendChild(cell)
    }
    box.appendChild(row);return row
 }
 line('Показатель','A','B','B − A','diffHead');
 const strings=(name,get)=>line(name,get(a)||'-',b?get(b)||'-':'-','');
 strings('Станция',r=>r.Station||r.PS);
 strings('Место',r=>r.Site);
 strings('Начало замера',r=>r.Start.slice(0,19));
 strings('Версия',r=>r.Build+(r.Demo?' DEMO':''));
 strings('Профиль оценки',r=>profile[r.Profile]);
 strings('Режим усиления',r=>mode[r.Mode]);
 strings('PI / PS',r=>[r.PI,r.PS].filter(Boolean).join(' '));
 for(const [key,name,digits] of [
    ['Score','Оценка из 10',1],
    ['Frequency','Частота настройки · МГц',2],
    ['Seconds','Длительность замера · с',0],
    ['Gain','Усиление на старте · дБ',0],
    ['RF','Средний уровень RF · dBFS',1],
    ['Offset','Смещение несущей от настройки · Гц',1],
    ['Peak','Пик девиации · кГц',2],
    ['RMS','Девиация RMS · кГц',2],
    ['Over','Доля времени вне ±75 кГц · %',6],
    ['Power','Макс. мощность MPX за 60 с · dBr',2],
    ['PilotRate','Кадры с пилотом · %',1],
    ['PilotHz','Частота пилота · Гц',2],
    ['Pilot','Девиация от пилота · кГц',2],
    ['Left','Левый канал RMS · dBFS',1],
    ['Right','Правый канал RMS · dBFS',1],
    ['Balance','Баланс L−R · дБ',2],
    ['Correlation','Средняя корреляция L и R',3],
    ['Quiet','Самая длинная пауза · с',0],
    ['Valid','Группы RDS с верным CRC',0],
    ['Errors','Группы RDS с ошибкой CRC',0],
    ['Clips','Отсчёты I/Q на пределе АЦП',0]]){
   const value=x=>Number.isFinite(x)?(+x.toFixed(digits)===0?0:x).toFixed(digits):'-';
   const va=a[key],vb=b?.[key],dv=Number.isFinite(va)&&Number.isFinite(vb)?+(vb-va).toFixed(digits):null;
   const signed=x=>((key==='Offset'||key==='Balance')&&Number.isFinite(x)&&+value(x)>0?'+':'')+value(x);
   const row=line(name,signed(va),signed(vb),dv==null?'-':(dv>0?'+':'')+value(dv),key==='Score'?'diffScore':'');
   row.dataset.field=key;
   noteOn(row,historyNotes[key]);
   if(key==='Score')for(let k=0;k<2;k++)if([va,vb][k]===10)row.children[k+1].classList.add('topScore')
 }
}
function bindHistory(){
 $('historyLang').value=pageLang;
 $('newTab').onclick=()=>historyTab(false);
 $('historyTab').onclick=()=>historyTab(true);
 $('historySearch').oninput=fillReports;
 $('pickA').onchange=$('pickB').onchange=$('historyLang').onchange=compareReports;
 $('swapReports').onclick=()=>{
   const first=$('pickA').value;$('pickA').value=$('pickB').value;$('pickB').value=first;compareReports()
 }
}
