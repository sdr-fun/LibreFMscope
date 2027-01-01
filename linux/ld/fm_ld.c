/* Single-purpose LD v1 bridge for the Go receiver. Never accept a device,
 * EEPROM offset, raw data or an I2C address from the user interface. */
#define LD_NO_MAIN
#include "ld_linux.c"
#include <stdlib.h>

static int number(const char *text, int limit) {
    char *end;
    long v=strtol(text,&end,10);
    return *text && !*end && v>=0 && v<=limit ? (int)v : -1;
}

int main(int argc,char **argv) {
    if(argc!=1 && argc!=4)return 2;
    /* Only the Rev.5 AXI IIC controller on M15/K16 may own these pins. */
    char path[512];
    ssize_t n=readlink("/sys/class/i2c-dev/i2c-0",path,sizeof path-1);
    if(n<0)return 3;
    path[n]=0;
    if(!strstr(path,"/41600000.i2c/"))return 3;
    if(!ld_linux_open("/dev/i2c-0"))return 4;
    ld_store nv;
    ld_load(&nv,rd,wr);
    char image[33];
    for(unsigned i=0;i<16;i++)sprintf(image+2*i,"%02x",nv.image[i]);
    if(argc==4) {
        /* Compare with the exact startup or last verified snapshot. The
         * library checks the pages again immediately before the write. */
        int code=number(argv[2],4095),automatic=number(argv[3],1);
        if(!nv.enabled || strcmp(image,argv[1]) || !ld_save(&nv,code,automatic)){
            ld_linux_close();
            return 5;
        }
    }
    ld_linux_close();
    printf("%d %d %d %d %d %u ",nv.slot,nv.saved.code,nv.saved.automatic,
           nv.saved.seq,nv.enabled,nv.writes);
    for(unsigned i=0;i<16;i++)printf("%02x",nv.image[i]);
    puts("");
    return 0;
}
