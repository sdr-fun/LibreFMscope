#include "Viq_rtl.h"
#include <cstdint>
#include <cstdio>
#include <cmath>
#include <cstdlib>
Viq_rtl dut;
void cycle(){dut.clk=0;dut.eval();dut.clk=1;dut.eval();}
int sx(int x){return (x^131072)-131072;}
int main(int argc,char**argv){
 if(argc!=2)return 2;
 FILE *f=fopen("check.adc","rb"),*c=fopen("check.cic","wb"),*v=fopen("check.fir","wb"),*m=fopen("check.mpx","wb");
 if(!f||!c||!v||!m)return 1;
 dut.reset=1;dut.en=0;for(int g=0;g<15;g++)cycle();dut.reset=0;
 dut.step=llround(atof(argv[1])*4294967296./30720000.);
 int n=0,acc=0;
 while(true){
   acc+=3072;dut.en=acc>=10000;
   if(dut.en){
      int16_t pair[2];if(fread(pair,4,1,f)!=1)break;
      dut.i=pair[0]&4095;dut.q=pair[1]&4095;acc-=10000;
   }
   cycle();
   if(dut.rv){int32_t pair[2]={sx(dut.ri),sx(dut.rq)};fwrite(pair,8,1,c);}
   if(dut.fv){int32_t pair[2]={sx(dut.fi),sx(dut.fq)};fwrite(pair,8,1,v);}
   if(dut.mv){uint32_t val=dut.wordout;fwrite(&val,4,1,m);n++;}
 }
 printf("RTL generated %d MPX words\n",n);
 return 0;
}
double sc_time_stamp(){return 0;}
