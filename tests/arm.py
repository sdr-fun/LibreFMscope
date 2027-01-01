"""Run both ARM MP3 encoders and RTL tests in a separate QEMU RAM disk."""
import gzip,struct,time,subprocess,sys,os
from pathlib import Path as P
root=P(__file__).resolve().parents[1]
os.chdir(root)
go=os.getenv('GO','go')
qemu=os.getenv('QEMU','C:/Xilinx/Vitis/2023.2/data/emulation/qemu/comp/qemu_win/qemu-system-arm.exe')
subprocess.run([go,'test','-c','-o','../work/check.arm','.'],cwd='sw',env=dict(os.environ,GOOS='linux',GOARCH='arm',GOARM='7',CGO_ENABLED='0'),check=True)
base=gzip.decompress(P('sd/uramdisk.image.gz').read_bytes()[64:])
img=bytearray(base[:base.rindex(b'TRAILER!!!\0')-110])
def put(n,d,mode=0o100755):
    def pad():img.extend(bytes(-len(img)%4))
    name=n.encode()+b'\0'
    img.extend(b'070701'+''.join('%08x'%k for k in (len(img)+1,mode,0,0,1,0,len(d),0,0,0,0,len(name),0)).encode()+name)
    pad();img.extend(d);pad()
put('armtest',P('work/check.arm').read_bytes())
for n in ('samples.bin','rdstest.bin'):put(n,P('work/'+n).read_bytes())
put('check',b"""#!/bin/sh
export PATH=/bin:/sbin
/bin/busybox --install -s /bin
mount -t proc proc /proc
mount -t sysfs sys /sys
mount -t devtmpfs dev /dev
exec </dev/console >/dev/console 2>&1
ip link set lo up
ip addr add 10.0.9.126/24 dev eth0
ip link set eth0 up
ip route add 224.0.0.0/4 dev eth0
ISOLATED_GUEST=1 RTL_VECTORS=/ MP3_TEST=/tmp/rec /armtest -test.v -test.run 'TestRTL|TestTwoRecorders|TestSDP|TestFrameProtocol|TestGuestDiscovery|TestGuestThreeOutputs|TestTimeReply'
echo END_CHECK
sleep 90
""")
put('TRAILER!!!',b'',0)
P('work/armtest.gz').write_bytes(gzip.compress(img,compresslevel=2))
P('work/zImage').write_bytes(P('sd/uImage').read_bytes()[64:])
cmd=[qemu,'-M','xilinx-zynq-a9','-m','1024M','-smp','1','-display','none','-monitor','none','-serial','stdio','-nic','none','-kernel','work/zImage','-dtb','sd/system.dtb','-initrd','work/armtest.gz','-append','console=ttyPS0,115200 maxcpus=1 loglevel=4 rdinit=/check','-no-reboot']
path=P("reports/arm.log")
with path.open('wb') as f:
    p=subprocess.Popen(cmd,stdout=f,stderr=subprocess.STDOUT)
    try:
        for i in range(120):
            if p.poll() is not None or b'END_CHECK' in path.read_bytes():break
            time.sleep(1)
    finally:
        if p.poll() is None:p.terminate()
        p.wait()
s=path.read_text()
assert '--- PASS: TestTwoRecorders' in s and '--- PASS: TestRTL' in s and '--- PASS: TestGuestDiscovery' in s and '--- PASS: TestGuestThreeOutputs' in s and '--- PASS: TestTimeReply' in s and 'FAIL' not in s
print('ARMv7 integration OK')
