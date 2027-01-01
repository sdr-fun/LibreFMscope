// Sample-domain model of tuner through cic40, modulo truncation at [53:36].
// Input and output use signed little-endian pairs. Validate against tests/iq_rtl.cpp.
#include <cstdint>
#include <cstdio>
#include <cmath>
#include <cstdlib>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif
struct CIC {
 uint64_t a[5]{},p[5]{};
 void push(int n) {
  for(int j=4;j>0;j--)a[j]+=a[j-1];a[0]+=n;
 }
 int32_t take() {
  auto z=a[4];
  for(int j=0;j<5;j++){auto w=z;z-=p[j];p[j]=w;}
  return int32_t((z>>36)&262143)^131072;
 }
};
int main(int argc,char**argv){
 if(argc!=3)return 1;
 #ifdef _WIN32
 _setmode(_fileno(stdin),_O_BINARY);
 #endif
 uint32_t lut[4096],phase=0,step=llround(atof(argv[1])*4294967296./30720000);
 FILE* l=fopen("lo.mem","r");
 if(!l)return 2;
 for(auto& u:lut)if(fscanf(l,"%x",&u)!=1)return 3;
 FILE* out=fopen(argv[2],"wb"); if(!out)return 4;
 static int16_t input[2*40000];static int32_t output[2*1000];
 CIC i,q;
 size_t count;
 while((count=fread(input,4,40000,stdin))){
  if(count%40)return 5;
  for(size_t n=0;n<count;n++){
   int a=input[2*n],b=input[2*n+1];
   auto lo=lut[phase>>20];phase+=step;
   int c=int16_t(lo>>16),s=int16_t(lo);
   i.push(a*c-b*s);q.push(b*c+a*s);
   if(n%40==39){output[n/40*2]=i.take()-131072;output[n/40*2+1]=q.take()-131072;}
  }
  if(fwrite(output,8,count/40,out)!=count/40)return 6;
 }
 return fclose(out)!=0;
}
