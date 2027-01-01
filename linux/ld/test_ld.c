#include <assert.h>
#include <stdio.h>
#include "libre_dac.h"
static unsigned writes;
static uint8_t data[256];
static int torn;
static int rd(uint8_t off,uint8_t *p,unsigned n){memcpy(p,data+off,n);return 1;}
static int wr(uint8_t off,const uint8_t *p){
    assert(off==240||off==248);writes++;memcpy(data+off,p,torn?4:8);return 1;
}
int main(void){
    assert(ld_crc((const uint8_t*)"123456789",9)==0x29b1);
    memset(data,0xff,sizeof data);
    ld_store s;
    ld_load(&s,rd,wr);assert(s.enabled && s.slot==-1);
    assert(!ld_save(&s,4096,1)&&!ld_save(&s,-1,1)&&!ld_save(&s,42,2));
    for(int auto_mode=0;auto_mode<2;auto_mode++){
        for(int i=0;i<4096;i++){
            int old=writes;
            assert(ld_save(&s,i,auto_mode));
            assert(ld_save(&s,i,auto_mode)&&writes==(unsigned)old+1);
            ld_load(&s,rd,wr);
            assert(ld_matches(&s,i,auto_mode)&&s.saved.seq==(uint8_t)i);
            for(int j=0;j<64;j++){
                ld_value v;
                uint8_t page[8];memcpy(page,data+240+8*s.slot,8);
                page[j/8]^=1<<(j%8);
                assert(!ld_decode(page,&v));
            }
        }
    }
    torn=1;assert(!ld_save(&s,55,0));
    ld_load(&s,rd,wr);assert(ld_matches(&s,4095,1)&&s.enabled);
    data[240]='X';ld_load(&s,rd,wr);assert(ld_matches(&s,4095,1)&&!s.enabled);
    assert(!ld_save(&s,2023,1));
    for(int i=0;i<240;i++)assert(data[i]==255);
    uint8_t p[8];ld_encode(p,(ld_value){2212,1,0});
    for(int i=0;i<8;i++)printf("%02X ",p[i]);
    puts("PASS 8192 values, wraps, single-bit errors, torn write, foreign data");
}
