#include "Vdiagnostics.h"
#include <cstdint>
#include <cstdio>
#include <cstdlib>

Vdiagnostics d;
static void tick(){d.clk=0;d.eval();d.clk=1;d.eval();}
static void check(bool ok, const char* message) {
    if(!ok){fprintf(stderr,"FAIL: %s\n",message);exit(1);}
}
static void reset(){
    d.reset=1;d.en=0;d.ext10=0;d.pps=0;d.write=0;
    for(int i=0;i<20;i++)tick();
    d.reset=0;
}
static void reference(){
    reset();
    for(int n=0;n<3400;++n){
        d.ext10=n%10<5;d.pps=n%1000<50;d.en=(n%4==0);
        tick();check(d.cs && d.sck,"DAC active before first command");
    }
    check(d.led_10mhz,"D10 with both inputs");
    check((d.status&3)==3 && d.ref_count==250 && d.pps_count==250,"sample counters");
    d.ext10=0;d.pps=0;
    for(int n=0;n<1500;n++)tick();
    check((d.status&3)==0,"missing pulse timeout");
    check(!d.led_10mhz,"D10 stayed on after timeout");
    // A PPS on its own and an out-of-range clock must keep D10 dark.
    for(int period: {0, 9, 11, 20}){
        reset();
        for(int n=0;n<5500;n++){
            d.ext10=period && n%period<4;
            d.pps=n%1000<20;
            tick();
            check(!d.led_10mhz && !(d.status&1),"invalid clock lit D10");
        }
        check(d.status&2,"PPS gate not tested");
    }
    reset();
    for(int n=0;n<2400;n++){
        d.ext10=n%10<5;
        tick();
        check(d.led_10mhz==(d.status&1),"D10 disagrees with AXI");
        if(n<1000)check(!d.led_10mhz,"D10 turned on before first window");
    }
    check(d.led_10mhz && !(d.status&2),"10 MHz alone");
    d.ext10=1;
    for(int n=0;n<1300;n++)tick();
    check(!d.led_10mhz,"stuck input lit D10");
    for(int n=0;n<2400;n++){d.ext10=n%10<5;tick();}
    check(d.led_10mhz,"D10 failed to recover");
    reset();
    check(!d.led_10mhz,"reset must clear D10");
    puts("PASS D10 absent, PPS only, wrong clock, valid, stuck input, recovery, reset");
    for(unsigned code: {0u,1u,0xabcu,4095u}){
        d.write=1;d.code=code;tick();d.write=0;
        unsigned data=0,falls=0;
        for(int n=0;n<1800;++n){
            bool high=d.sck;
            tick();
            if(high && !d.sck){
                check(!d.cs,"SYNC high during write");
                data=(data<<1)|d.sdi; ++falls;
            }
        }
        check(falls==16 && data==(code<<2) && d.cs && d.sck && !(d.status&4),"DAC framing");
    }
    puts("PASS 10 MHz and PPS gates, timeout, idle DAC, 4 trim words");
}
int main(int argc,char **argv){
    reference();
    for(int a=1;a<argc;++a){
        reset();
        auto f=fopen(argv[a],"rb");check(f!=nullptr,"no RF fixture");
        int32_t x[2];
        // 52 clocks/complex sample leaves >=156 clocks per FIR calculation.
        // Real hardware gives 390 or 391 clocks per convolution.
        while(fread(x,sizeof(x),1,f)==1){
            d.i=x[0]&262143;d.q=x[1]&262143;d.en=1;tick();d.en=0;
            for(int n=1;n<52;n++)tick();
        }
        fclose(f);
        check(d.seq==1,"one complete 1 s gate");
        printf("%s main=%.3f kHz guard=%.3f kHz above75=%u/%u\n",argv[a],
          (d.peaks&65535)/256.,(d.peaks>>16)/256.,d.over_a,d.over_b);
        if(a==1)check(!d.over_a && !d.over_b && (d.peaks&65535)>16000,"clean carrier");
        d.retune=1;tick();d.retune=0;
        check(!d.seq && !d.peaks && !d.over_a && !d.over_b,"retune clears gates");
        fflush(stdout);
    }
}
double sc_time_stamp(){return 0;}
