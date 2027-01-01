#include "Vmultiplex.h"
#include <cmath>
#include <cstdio>
#include <cstdint>
double sc_time_stamp(){return 0;}
Vmultiplex u;
void tick(){u.clk=0;u.eval();u.clk=1;u.eval();}
int main(){
 FILE* in=fopen("symbols.bin","rb");int8_t syms[1664];
 if(!in||fread(syms,1,1664,in)!=1664)return 1;
 fclose(in);
 FILE* out=fopen("rdstest.bin","wb");
 u.reset=1;tick();u.reset=0;u.en=0;tick();tick();
 for(int n=0;n<409600;n++){
  double t=n/256000.,a=t*6.28318530718;
  double h=t*1187.5;
  double mod=syms[int(h)%1664]*((h-int(h))<.5?1:-1);
  double v=21000*sin(1000*a)+9000*sin(1700*a)*sin(38000*a)+6689*sin(19000*a)+2550*mod*cos(57000*a);
  u.en=1;u.slot=n&15;u.mpx=lround(v*65536/256000);
  u.eval();uint32_t val=(uint32_t(u.extra)<<16)|u.mpx;fwrite(&val,4,1,out);
  tick();u.en=0;for(int k=0;k<335;k++)tick();
 }
 fclose(out);return 0;
}
