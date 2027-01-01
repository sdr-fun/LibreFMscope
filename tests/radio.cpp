#include "Vscope.h"
#include <cstdio>
#include <cmath>
#include <cstdint>
#include <cstdlib>
Vscope u;
void tick(){u.s_axi_aclk=0;u.eval();u.s_axi_aclk=1;u.eval();}
void put(int a,uint32_t d){
 u.s_axi_awaddr=a;u.s_axi_wdata=d;u.s_axi_awvalid=u.s_axi_wvalid=1;
 tick();u.s_axi_awvalid=u.s_axi_wvalid=0;tick();tick();
}
uint32_t get(int a){
 u.s_axi_araddr=a;u.s_axi_arvalid=1;tick();u.s_axi_arvalid=0;tick();
 if(!u.s_axi_rvalid)abort();uint32_t v=u.s_axi_rdata;tick();return v;
}
int main(){
 u.s_axi_wstrb=15;u.s_axi_rready=u.s_axi_bready=1;
 u.s_axi_aresetn=0;tick();tick();u.s_axi_aresetn=1;tick();
 if(get(0)!=0x46534d31)abort();
 if(get(76)!=0x4c454431 || !u.dac_cs_n || u.led_10mhz)abort();
 // Fixed LO 97.75 MHz. Stations at 104.4, 88.8 and 107.9.
 const double F=30720000, C=6.283185307179586;
 double f[]={6650000,-8950000,10150000},ph[]={0,0,0};
 for(int j=0;j<3;j++)put(8+j*4,llround(f[j]*4294967296.0/F));
 put(4,1);
 int acc=0;
 for(int k=0;k<9600000;k++){
    if(k==4800000){u.adc_valid=0;put(20,1);}
    acc+=3072;
    u.adc_valid=(acc>=10000);
    if(u.adc_valid){
      acc-=10000;
      static int n=0;
      double t=(n++)*C/F;
      double x=18000*sin(1000*t),y=12500*sin(3000*t);
      double dev[]={(x+y)+(x-y)*sin(38000*t)+6750*sin(19000*t)+2300*cos(57000*t),31000*sin(2000*t),22000*sin(4000*t)};
      double i=0,q=0;
      for(int j=0;j<3;j++){ph[j]+=C*(f[j]+dev[j])/F;i+=480*cos(ph[j]);q+=480*sin(ph[j]);}
      u.adc_i=lround(i);u.adc_q=lround(q);
    }
    tick();
 }
 u.adc_valid=0;
 printf("head=%d ADC=%u power=%u fft=%u\n",get(24),get(28),get(36),get(20));
 FILE* out=fopen("samples.bin","wb");
 for(unsigned k=0;k<24500;k++){auto v=get(0x20000+4*k);fwrite(&v,4,1,out);}
 fclose(out);
 out=fopen("spectra.bin","wb");
 for(unsigned k=0;k<8192;k++){auto v=get(0x8000+4*k);fwrite(&v,4,1,out);}
 fclose(out);
}
double sc_time_stamp(){return 0;}
