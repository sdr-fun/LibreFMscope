"""Create a blank journaled filesystem on a disposable QEMU drive only.
Test-only dependencies: Alpine armv7 e2fsprogs, e2fsprogs-libs, libcom_err,
libeconf, libblkid, libgcc, libuuid packages in work/beta/fs-test/.
"""
from pathlib import Path
import tarfile, subprocess, gzip, os, struct,sys
large="--large" in sys.argv
root=Path(__file__).resolve().parents[1]
folder=root/'work/beta/fs-test'
qemu=os.getenv('QEMU','C:/Xilinx/Vitis/2023.2/data/emulation/qemu/comp/qemu_win/qemu-system-arm.exe')
base=gzip.decompress((root/'sd/uramdisk.image.gz').read_bytes()[64:])
img=bytearray(base[:base.rindex(b'TRAILER!!!\0')-110])
def put(n,d,mode=0o100755):
    def pad():img.extend(bytes(-len(img)%4))
    name=n.encode()+b'\0'
    img.extend(b'070701'+''.join('%08x'%k for k in (len(img)+1,mode,0,0,1,0,len(d),0,0,0,0,len(name),0)).encode()+name)
    pad();img.extend(d);pad()
for f in folder.glob('*.apk'):
    with tarfile.open(f,'r:gz',ignore_zeros=True) as tf:
        for x in tf:
            if x.name in ('etc/mke2fs.conf','sbin/mke2fs') or x.name.startswith('usr/lib/lib'):
                if x.isfile():put(x.name,tf.extractfile(x).read())
                if x.issym():put(x.name,x.linkname.encode(),0o120777)
setup=b"""#!/bin/sh
set -e
export PATH=/bin:/sbin
/bin/busybox --install -s /bin
mount -t proc proc /proc
mount -t sysfs sys /sys
mount -t devtmpfs dev /dev
exec </dev/console >/dev/console 2>&1
sleep 1
[ "$(cat /sys/block/mmcblk0/size)" = 524288 ]
/sbin/mke2fs -F -O ^orphan_file -t ext4 -L FMSDATA -m 1 -E lazy_itable_init=0,lazy_journal_init=0 /dev/mmcblk0
mount -t ext4 -o data=ordered /dev/mmcblk0 /sd
echo FMscope-v1 > /sd/.fmscope-volume
sync
umount /sd
echo EXT4_TEST_READY
reboot -f
"""
if large:
    setup=setup.replace(b'524288',b'8388608').replace(b'-F -O',b'-F -b 4096 -O').replace(b'-E lazy_',b'-E nodiscard,lazy_').replace(b'journal_init=0 /dev/mmcblk0\n',b'journal_init=0 /dev/mmcblk0 896000\n')
put('fixture',setup)
put('TRAILER!!!',b'',0)
(folder/'fixture.gz').write_bytes(gzip.compress(img,compresslevel=2))
(folder/'zImage').write_bytes((root/'sd/uImage').read_bytes()[64:])
card=folder/'disposable.img'
with card.open('xb'):pass
if large and os.name=='nt':subprocess.run(['fsutil','sparse','setflag',str(card)],check=True)
with card.open('r+b') as f:
    f.seek((4096 if large else 256)*1024*1024-1)
    f.write(b'\0')
if large and os.name=='nt':subprocess.run(['fsutil','sparse','setrange',str(card),'0','4294967296'],check=True)
cmd=[qemu,'-M','xilinx-zynq-a9','-m','1024M','-smp','1','-display','none','-monitor','none','-serial','stdio','-nic','none','-kernel','zImage','-dtb',str(root/'sd/system.dtb'),'-initrd','fixture.gz','-drive','file=disposable.img,if=sd,format=raw','-append','console=ttyPS0,115200 maxcpus=1 loglevel=4 rdinit=/fixture panic=1','-no-reboot']
with (folder/'fixture.log').open('wb') as f:
    subprocess.run(cmd,cwd=folder,stdout=f,stderr=subprocess.STDOUT,timeout=200)
assert b'EXT4_TEST_READY' in (folder/'fixture.log').read_bytes()
with card.open('rb') as f:
    f.seek(1024)
    sb=f.read(1024)
    assert sb[56:58]==b'\x53\xef' and struct.unpack_from('<I',sb,92)[0]&4
length=(3500 if large else 256)*1024*1024
assert struct.unpack_from('<I',sb,4)[0]*(1024<<struct.unpack_from('<I',sb,24)[0])==length
target='data-3500.gz' if large else 'test-ext4.gz'
with card.open('rb') as src, gzip.open(folder/target,'wb',compresslevel=3) as dst:
    for _ in range(length//(1024*1024)):dst.write(src.read(1024*1024))
card.unlink()
print('PASS journaled ext4 test fixture')

