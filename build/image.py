"""Build the SD boot files. Run from the project root using Python 3."""
import sys,os,subprocess,shutil,struct,zlib,gzip,tarfile,io,hashlib
from pathlib import Path as P
root=P(__file__).resolve().parents[1]
os.chdir(root)
stock=P('board/stock')
pldir=P(os.getenv('PL_BUILD','work/led141'))
P('work').mkdir(exist_ok=True)
P('sd').mkdir(exist_ok=True)
P('reports').mkdir(exist_ok=True)
def run(*a,**kw):
    print(*a,flush=True)
    subprocess.run(a,check=True,**kw)
def tool(var,default):return os.getenv(var,default)
def compile_go():
    run(sys.executable,'-B','tests/text_style.py')
    go=tool("GO",shutil.which("go") or "go")
    run(go,'build','-trimpath','-ldflags','-s -w','-o','../work/fmscope','.',cwd="sw",env=dict(os.environ,GOOS='linux',GOARCH='arm',GOARM='7',CGO_ENABLED='0'))
def ld():
    cc=tool("ARM_CC","C:/Xilinx/Vitis/2021.1/gnu/aarch32/nt/gcc-arm-linux-gnueabi/bin/arm-linux-gnueabihf-gcc.exe")
    run(cc,'-std=c11','-Wall','-Wextra','-O2','-static','-s','linux/ld/fm_ld.c','-o',stock/'fm-ld')
def dtb():
    dtc=tool('DTC','C:/Xilinx/Vitis/2023.2/data/emulation/qemu/comp/qemu_win/dtc.exe')
    with open('reports/dtc.log','w') as f:run(dtc,'-I','dts','-O','dtb','-o','sd/system.dtb','board/system.dts',stderr=f)
    shutil.copyfile('sd/system.dtb','sd/devicetree.dtb')
def buildpl():
    pldir.mkdir(exist_ok=True,parents=True)
    run(tool('VIVADO','C:/Xilinx/Vivado/2021.1/bin/vivado.bat'),'-mode','batch','-source',str(root/'build/create.tcl'),'-tclargs','build',cwd=pldir)
def boot():
    bit=pldir/'vivado/FMscope.runs/impl_1/system_top.bit'
    if bit.is_file():
        if not (pldir/'FMscope.xsa').is_file():raise RuntimeError('Incomplete FPGA build')
        shutil.copyfile(bit,'board/system_top.bit')
        shutil.copyfile(pldir/'FMscope.xsa','board/FMscope.xsa')
    run(tool('BOOTGEN','C:/Xilinx/Vitis/2021.1/bin/bootgen.bat'),'-arch','zynq','-image','build/boot.bif','-w','on','-o','sd/boot.bin')
def initrd():
    ar=next(stock.glob("busybox-static*.deb")).read_bytes()
    pos=8
    while pos<len(ar):
        size=int(ar[pos+48:pos+58])
        if ar[pos:pos+8]==b'data.tar':break
        pos+=60+size+(size&1)
    with tarfile.open(fileobj=io.BytesIO(ar[pos+60:pos+60+size])) as tf:
        busy=tf.extractfile('./bin/busybox').read()
    image=bytearray()
    def pad():image.extend(bytes(-len(image)%4))
    def entry(n,m,data=b'',major=0,minor=0):
        name=n.encode()+b'\0'
        image.extend(b'070701'+''.join('%08x'%k for k in (len(image)+1,m,0,0,1,0,len(data),0,0,major,minor,len(name),0)).encode()+name)
        pad();image.extend(data);pad()
    for path in 'bin sbin dev proc sys sd root tmp run lib usr usr/bin usr/sbin usr/lib etc var var/run'.split():entry(path,0o40755)
    for line in (stock/'ssh/SHA256SUMS').read_text(encoding="utf-8-sig").splitlines():
        digest,filename=line.split()
        apk=stock/'ssh'/filename
        if hashlib.sha256(apk.read_bytes()).hexdigest()!=digest: raise RuntimeError(filename)
        with tarfile.open(apk,'r:gz',ignore_zeros=True) as tf:
            for f in tf:
                if f.name.startswith(('lib/','usr/lib/','usr/sbin/','usr/bin/')):
                    if f.isfile():entry(f.name,0o100755,tf.extractfile(f).read())
                    elif f.issym():entry(f.name,0o120777,f.linkname.encode())
    entry('etc/passwd',0o100644,b'root:x:0:0:Administrator:/root:/bin/sh\n')
    entry('etc/group',0o100644,b'root:x:0:\n')
    entry('etc/shells',0o100644,b'/bin/sh\n')
    entry('etc/shadow',0o100600,P('linux/initial-shadow').read_bytes().replace(b'\r',b''))
    entry('etc/motd',0o100644,b'LibreFMscope - root console. Change the factory password with fm-passwd.\n')
    # BusyBox ash can prefer its internal passwd applet to a file in PATH.
    # Give the SD-aware command its own name, and a login-shell function.
    entry('etc/profile',0o100644,b'passwd() { /bin/fm-passwd "$@"; }\n')
    entry('bin/fm-passwd',0o100755,P('linux/passwd').read_bytes().replace(b'\r',b''))
    entry('bin/dhcp-event',0o100755,P('linux/dhcp-event').read_bytes().replace(b'\r',b''))
    entry('bin/ssh-start',0o100755,P('linux/ssh-start').read_bytes().replace(b'\r',b''))
    entry('dev/console',0o20600,b'',5,1)
    entry('dev/null',0o20666,b'',1,3)
    entry('bin/busybox',0o100755,busy)
    entry('bin/sh',0o120777,b'busybox')
    entry('bin/ffmpeg',0o100755,(stock/'ffmpeg').read_bytes())
    entry('bin/fm-ld',0o100755,(stock/'fm-ld').read_bytes())
    entry('bin/fmscope',0o100755,P('work/fmscope').read_bytes())
    entry('init',0o100755,P('linux/init').read_bytes().replace(b'\r',b''))
    entry('TRAILER!!!',0)
    image.extend(bytes(-len(image)%512))
    blob=gzip.compress(image,compresslevel=5,mtime=0)
    head=bytearray(struct.pack('>7I4B32s',0x27051956,0,0,len(blob),0,0,zlib.crc32(blob),5,2,3,1,b'LibreFMscope initramfs'))
    struct.pack_into('>I',head,4,zlib.crc32(head))
    P('sd/uramdisk.image.gz').write_bytes(head+blob)
def check():
    for path in ['sd/uImage','sd/uramdisk.image.gz']:
        b=P(path).read_bytes()
        magic,hcrc,_,size,_,_,crc=struct.unpack_from('>7I',b)
        assert magic==0x27051956 and len(b)==size+64 and zlib.crc32(b[64:])==crc
        assert zlib.crc32(b[:4]+bytes(4)+b[8:64])==hcrc
    b=P('sd/boot.bin').read_bytes()
    assert b[36:40]==b'XNLX' and len(b)>4000000
    assert P('sd/system.dtb').read_bytes()==P('sd/devicetree.dtb').read_bytes()
    assert b'fmscope@43c80000' in P('sd/system.dtb').read_bytes()
    assert b'i2c@41600000' in P('sd/system.dtb').read_bytes()
    init=gzip.decompress(P('sd/uramdisk.image.gz').read_bytes()[64:])
    assert all(part in init for part in (b'bin/fm-ld',b'bin/dhcp-event',b'-network-init',b'udhcpc -f',b'udhcpc\0'))
    P('reports/sd.sha256').write_text(''.join(hashlib.sha256(p.read_bytes()).hexdigest()+'  '+p.name+'\n' for p in sorted(P('sd').glob('*')) if p.is_file()))
steps={'go':compile_go,'ld':ld,'dtb':dtb,'fpga':buildpl,'boot':boot,'ram':initrd,'check':check}
for step in sys.argv[1:] or steps:steps[step]()
