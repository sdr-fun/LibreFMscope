/* LibreSDR LD v1. One EEPROM page per slot, two independent pages.
 * No platform dependencies. Keep byte order and CRC identical across projects. */
#ifndef LIBRE_DAC_H
#define LIBRE_DAC_H
#include <stdint.h>
#include <string.h>
enum { LD_ADDRESS=0x50, LD_BASE=0xf0, LD_PAGE=8 };
typedef struct { int code,automatic; uint8_t seq; } ld_value;
typedef int (*ld_read_fn)(uint8_t offset,uint8_t *p,unsigned n);
typedef int (*ld_write_fn)(uint8_t offset,const uint8_t *page);
typedef struct {
    ld_value saved;
    int slot,enabled;
    unsigned writes;
    uint8_t image[16];
    ld_read_fn read;
    ld_write_fn write;
} ld_store;

static inline uint16_t ld_crc(const uint8_t *p,unsigned n){
    uint16_t v=0xffff;
    while(n--){
        v^=(uint16_t)*p++<<8;
        for(int i=0;i<8;i++)v=(uint16_t)((v<<1)^((v&0x8000)?0x1021:0));
    }
    return v;
}
static inline void ld_encode(uint8_t *p,ld_value v){
    p[0]='L';p[1]='D';p[2]=1;p[3]=v.seq;p[4]=(uint8_t)v.code;
    p[5]=(uint8_t)((v.code>>8)|(v.automatic<<7));
    uint16_t crc=ld_crc(p,6);
    p[6]=(uint8_t)crc;p[7]=(uint8_t)(crc>>8);
}
static inline int ld_decode(const uint8_t *p,ld_value *v){
    if(p[0]!='L' || p[1]!='D' || p[2]!=1 || (p[5]&0x70) ||
       ld_crc(p,6)!=(uint16_t)(p[6]|p[7]<<8))return 0;
    *v=(ld_value){p[4]+256*(p[5]&15),p[5]>>7,p[3]};
    return 1;
}
static inline int ld_blank(const uint8_t *p){
    for(int i=0;i<8;i++)if(p[i]!=0xff)return 0;
    return 1;
}
static inline void ld_load(ld_store *s,ld_read_fn read,ld_write_fn write){
    *s=(ld_store){.saved={-1,0,0},.slot=-1,.read=read,.write=write};
    uint8_t again[16];
    if(!read(LD_BASE,s->image,16)||!read(LD_BASE,again,16)||memcmp(s->image,again,16))return;
    ld_value a={0},b={0};
    int va=ld_decode(again,&a),vb=ld_decode(again+8,&b);
    if(va&&vb){
        unsigned age=(uint8_t)(b.seq-a.seq);
        if(age==128 || (!age && memcmp(again,again+8,8)))return;
        s->slot=age>0&&age<128;
    }else if(va||vb)s->slot=vb;
    if(s->slot>=0)s->saved=s->slot?b:a;
    for(int i=0;i<2;i++){
        uint8_t *p=again+8*i;
        /* Never initialize an occupied foreign page. Reuse an incomplete
         * LD1 page only when the other page still has a confirmed record. */
        if(!ld_blank(p) && !(s->slot>=0 && p[0]=='L' && p[1]=='D' && p[2]==1 && !(p[5]&0x70)))return;
    }
    s->enabled=1;
}
static inline int ld_matches(const ld_store *s,int code,int automatic){
    return s->slot>=0 && s->saved.code==code && s->saved.automatic==automatic;
}
static inline int ld_save(ld_store *s,int code,int automatic){
    if(code<0 || code>4095 || (automatic!=0 && automatic!=1))return 0;
    if(ld_matches(s,code,automatic))return 1;
    if(!s->enabled)return 0;
    int slot=s->slot==0?1:0;
    ld_value v={code,automatic,(uint8_t)(s->slot<0?0:s->saved.seq+1)};
    uint8_t page[8],check[16];
    ld_encode(page,v);
    /* Detect a change by another owner, then compare both pages after write. */
    if(!s->read(LD_BASE,check,16)||memcmp(check,s->image,16)||
       !s->write((uint8_t)(LD_BASE+8*slot),page)||
       !s->read(LD_BASE,check,16)||memcmp(check+8*slot,page,8)||
       memcmp(check+8*(1-slot),s->image+8*(1-slot),8)){
        s->enabled=0;return 0;
    }
    memcpy(s->image,check,16);s->saved=v;s->slot=slot;s->writes++;
    return 1;
}
#endif
