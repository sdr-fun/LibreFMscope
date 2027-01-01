// Sample-domain model of receiver.v after cic40, plus multiplex.v.
// Output replaces the memory ring for replay with the actual application DSP.
// Unused archive inputs A and B are zero. Test feedback vs Verilator below.
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <algorithm>
#include <bit>
using namespace std;
int sx(unsigned x,unsigned bits){unsigned s=1u<<(bits-1);return int((x&((s<<1)-1))^s)-int(s);}
template<int N> void load(const char*name,int(&tbl)[N],int bits){
 FILE*f=fopen(name,"r");if(!f)exit(21);unsigned v;
 for(auto& k:tbl){if(fscanf(f,"%x",&v)!=1)exit(22);k=sx(v,bits);}
 fclose(f);
}
int coeff[111],st[321],rd[321],at[19],lo[4096];
struct Delay{
 int b[1024]={};int ptr=0;
 void put(int x){ptr=(ptr-1)&511;b[ptr+512]=b[ptr]=x;}
 template<int N>int filter(const int(&h)[N]){
    int64_t a=131072;const int*x=b+ptr;
    for(int j=0;j<N;j++)a+=int64_t(x[j])*h[j];
    return sx(a>>18,18);
 }
};
int arg(int i,int q){
 int x=i*64,y=q*64,z=0;
 if(i<0){x=-x;y=-y;z=1<<21;}
 for(int j=0;j<19;j++){
   int a=x>>j,b=y>>j;
   if(y<0){x-=b;y+=a;z-=at[j];}else{x+=b;y-=a;z+=at[j];}
 }
 return z&0x3fffff;
}
struct Smooth{
 int a=0,b=0;
 void push(int v){b+=int32_t(uint32_t(a)-b)>>8;a+=int32_t(uint32_t(v)-a)>>8;}
 int value(){return b>>14;}
};
struct Decoder{
 Delay sum,diff,ri,rq;Smooth pi,pq;int L=0,R=0,I=0,Q=0,phase=0,nco=0;
 int extra(int v,int n){
   int i=pi.value(),q=pq.value();
   int x=n%4==0?L:n%4==1?R:n==6?i:n==7?q:n==14?I:n==15?Q:0;
   int p=lo[nco],d=lo[(2*nco+(phase>>9))&4095],r=lo[(3*nco)&4095];
   int pc=v*(p>>16),ps=v*int16_t(p),ds=v*int16_t(d);
   sum.put(v);diff.put(int64_t(i)*i+int64_t(q)*q>147456?ds>>15:0);
   ri.put((v*(r>>16))>>14);rq.put((v*int16_t(r))>>14);
   if((n&3)==3){L=sum.filter(st);R=diff.filter(st);}
   if(n==15){I=ri.filter(rd);Q=rq.filter(rd);}
   pi.push(pc);pq.push(ps);
   phase=arg(pi.value(),pq.value());nco=(nco+304)&4095;
   return clamp(x,-32768,32767);
 }
};
int main(int argc,char**argv){
 if(argc!=3)return 1;
 load("lo.mem",lo,32);load("channel.mem",coeff,18);load("phase.mem",at,22);
 load("stereo.mem",st,18);load("rds.mem",rd,18);
 FILE *in=fopen(argv[1],"rb"),*out=fopen(argv[2],"wb");if(!in||!out)return 2;
 FILE *f=fopen("compare.fir","wb");
 int32_t x[6];int t=0,last=0;
 Decoder dec;Delay a,b;
 while(fread(x,8,3,in)==3){
  for(int j=0;j<6;j+=2){a.put(x[j]);b.put(x[j+1]);}
  int pair[2]={a.filter(coeff),b.filter(coeff)};
  if(t<40960)fwrite(pair,8,1,f);
  int next=arg(pair[0],pair[1]);
  int v=int16_t((next-last+32)>>6);last=next;
  int extra=dec.extra(v,t&15);uint32_t val=uint16_t(v)|(uint32_t(extra)<<16);
  if(fwrite(&val,4,1,out)!=1)return 3;
  ++t;
 }
 printf("%d words\n",t);return 0;
}

