// Run with node tests/frame_queue.js. No browser, board or network required.
const {readFileSync}=require('node:fs'),vm=require('node:vm');
const assert=require('node:assert/strict');
const path=require('node:path');
const src=readFileSync(path.resolve(__dirname,'../sw/web/live.js'),'utf8');
let clock=0,raf=[],rendered=[];
const ctx=vm.createContext({
  performance:{now:()=>clock}, document:{hidden:false}, latest:null,scheduled:false,
  requestAnimationFrame:cb=>raf.push(cb),render:st=>rendered.push(st.measurements.frame_seq)
});
vm.runInContext(src.slice(src.indexOf('let pendingFrame='),src.indexOf('async function liveFrames()')),ctx);
const send=(seq,freq=104.4)=>ctx.requestPaint({streaming:true,freq,measurements:{frame_seq:seq}});
const next=(ms=16)=>{clock+=ms; assert.equal(raf.length,1);raf.shift()()};
for(let k=1;k<=60;k+=2){send(k);send(k+1);next();next();clock+=32}
assert.deepEqual(rendered,Array.from({length:60},(_,i)=>i+1));
send(61);send(62);send(63);next();next();
assert.deepEqual(rendered.slice(-2),[62,63]);
send(64);send(65);next(70);
assert.equal(rendered.at(-1),65);assert.equal(raf.length,0);
send(66);send(1,101.5);next();assert.equal(rendered.at(-1),1);
send(2);ctx.document.hidden=true;next();assert.equal(rendered.at(-1),1);
console.log("PASS consecutive pairs, overflow, stale queue, retune, hidden tab");
