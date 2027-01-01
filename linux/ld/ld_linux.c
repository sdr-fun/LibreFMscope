/* Linux I2C_RDWR backend for LD v1. The demo has no save command.
 * Compile with -DLD_NO_MAIN when including this file into an application. */
#define _POSIX_C_SOURCE 200809L
#include <errno.h>
#include <fcntl.h>
#include <linux/i2c.h>
#include <linux/i2c-dev.h>
#include <stdio.h>
#include <sys/ioctl.h>
#include <time.h>
#include <unistd.h>
#include "libre_dac.h"

static int ld_fd=-1;
static int ld_linux_open(const char *bus) {
    if(ld_fd>=0)return 0;
    ld_fd=open(bus,O_RDWR|O_CLOEXEC);
    if(ld_fd<0)return 0;
    if(ioctl(ld_fd,I2C_SLAVE,LD_ADDRESS)<0){
        int e=errno;close(ld_fd);ld_fd=-1;errno=e;return 0;
    }
    return 1;
}
static void ld_linux_close(void) {
    if(ld_fd>=0)close(ld_fd);
    ld_fd=-1;
}
static int rd(uint8_t off,uint8_t *p,unsigned n) {
    if(ld_fd<0 || off<LD_BASE || !n || n>256u-off)return 0;
    struct i2c_msg msg[2]={{.addr=LD_ADDRESS,.len=1,.buf=&off},
        {.addr=LD_ADDRESS,.flags=I2C_M_RD,.len=n,.buf=p}};
    struct i2c_rdwr_ioctl_data cmd={.msgs=msg,.nmsgs=2};
    return ioctl(ld_fd,I2C_RDWR,&cmd)==2;
}
static int wr(uint8_t off,const uint8_t *page) {
    if(ld_fd<0 || (off!=LD_BASE && off!=LD_BASE+LD_PAGE))return 0;
    uint8_t data[9]={off};
    memcpy(data+1,page,8);
    struct i2c_msg msg={.addr=LD_ADDRESS,.len=9,.buf=data};
    struct i2c_rdwr_ioctl_data cmd={.msgs=&msg,.nmsgs=1};
    if(ioctl(ld_fd,I2C_RDWR,&cmd)!=1)return 0;
    struct timespec left={0,10000000};
    while(nanosleep(&left,&left)<0)if(errno!=EINTR)return 0;
    return 1;
}
#ifndef LD_NO_MAIN
int main(int argc,char **argv) {
    if(argc!=2){fprintf(stderr,"usage: ld_linux /dev/i2c-N\n");return 2;}
    if(!ld_linux_open(argv[1])){perror("I2C");return 1;}
    ld_store nv;
    ld_load(&nv,rd,wr);
    printf("LD1 slot=%d code=%d auto=%d seq=%u writable=%d writes=%u\n",
        nv.slot,nv.saved.code,nv.saved.automatic,(unsigned)nv.saved.seq,nv.enabled,nv.writes);
    ld_linux_close();
    return nv.enabled || nv.slot>=0 ? 0 : 1;
}
#endif
