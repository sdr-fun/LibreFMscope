"""Run U-Boot sdboot and the real ARMv7 web server on an isolated virtual card.
QEMU does not emulate BootROM, FSBL, programmable logic or AD9361."""
import subprocess,time,sys,socket,http.client,json,os
from pathlib import Path as P
root=P(__file__).resolve().parents[1]
os.chdir(root/'work')
if os.environ.get('VERIFY_PROTECTED_IMAGE'):
    import gzip, tempfile, atexit
    image=P(os.environ['VERIFY_PROTECTED_IMAGE'])
    assert image.is_file() and image.suffix=='.gz'
    with tempfile.NamedTemporaryFile(dir=P.cwd(),suffix='.img',delete=False) as out:
        virtual=P(out.name)
    atexit.register(virtual.unlink,missing_ok=True)
    if os.name=='nt':subprocess.run(['fsutil','sparse','setflag',str(virtual)],check=True)
    zeros=bytes(1024**2)
    with gzip.open(image,'rb') as src,virtual.open('r+b') as out:
        while chunk:=src.read(len(zeros)):
            if chunk==zeros:out.seek(len(chunk),1)
            else:out.write(chunk)
        assert out.tell()==3756*len(zeros)
        out.seek(4096*len(zeros)-1)
        out.write(b'\0')
    os.environ['TEST_SPLIT_FS']='1'
else:
    virtual=P("testcard.img")
    subprocess.run([sys.executable,'../tests/card.py'],check=True)
qemu=os.getenv('QEMU','C:/Xilinx/Vitis/2023.2/data/emulation/qemu/comp/qemu_win/qemu-system-arm.exe')
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));port=sock.getsockname()[1]
path=root/'reports/uboot.log'
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0));sshport=sock.getsockname()[1]
case=os.getenv('TEST_NETWORK','dhcp')
address={'dhcp':'192.168.26.15','static':'192.168.26.64','file':'192.168.26.73','legacy':'10.0.9.126','direct':'10.0.9.126'}[case]
network=address.rsplit('.',1)[0]+'.0/24'
cmd=[qemu,"-M","xilinx-zynq-a9","-m","1024M","-smp","1","-display","none","-monitor","none",
     "-serial","stdio","-nic",f"user,restrict=on,net={network},hostfwd=tcp:127.0.0.1:{port}-{address}:80,hostfwd=tcp:127.0.0.1:{sshport}-{address}:22",
     "-kernel",str(root/"board/stock/u-boot.elf"),"-drive",f"file={virtual.name},if=sd,format=raw,snapshot=on","-no-reboot"]
if case=='direct':
    cmd[cmd.index('-nic')+1]='none'
def query(url,payload=None):
    con=http.client.HTTPConnection("127.0.0.1",port,timeout=4)
    try:
        if payload is None: con.request("GET",url)
        else:con.request("POST",url,json.dumps(payload),{"Content-Type":"application/json"})
        resp=con.getresponse()
        data=resp.read()
        assert resp.status==200, str(data[:100])
        return data
    finally:
        con.close()
with path.open('wb') as f:
    p=subprocess.Popen(cmd,stdout=f,stderr=subprocess.STDOUT,stdin=subprocess.PIPE)
    try:
        issued=False
        for i in range(90):
            if p.poll() is not None:raise Exception("QEMU stopped")
            time.sleep(1)
            log=path.read_bytes()
            if b"Hit any key" in log and not issued:
                p.stdin.write(b"\nrun sdboot\n");p.stdin.flush()
                issued=True
            if b"FMscope :80" in log:
                if case=='direct':
                    if b'FMscope direct cable' in log and b'10.0.9.126/24' in log:
                        print('PASS direct cable without DHCP')
                        sys.exit(0)
                    continue
                try:
                    page=query("/")
                    if b"LibreFM" in page:break
                except (OSError,http.client.HTTPException):
                    pass
        else:raise RuntimeError("timeout")
        assert log.count(b"Verifying Checksum ... OK")>=2 and b"system.dtb" in log
        assert (address+'/24').encode() in log and b'FMscope SD ready' in log
        net=json.loads(query('/api/network'))
        assert net['available'] and not net['pending'] and net['ip']==address+'/24',net
        assert net['active']['mode']==('dhcp' if case=='dhcp' else 'static'),net
        assert net['active']['name']==('studio-7' if case=='static' else 'fmscope'),net
        if case=='legacy':assert net['active']['mac']=='02:0a:00:09:00:7e'
        print('PASS',case,net)
        if os.getenv('TEST_SPLIT_FS'):
            assert json.loads(query('/api/update'))['protected']
            assert b'FMscope protected boot' in log
        revision = str(json.loads(query('/api/update'))['revision']).encode('ascii')
        expected = (root/"sw/web/index.html").read_bytes().replace(b"{{REVISION}}",revision)
        assert page == expected
        assert b"{{REVISION}}" not in page
        aoip = json.loads(query('/api/aoip'))
        assert not aoip['running'] and not aoip['config']['enabled'] and aoip['config']['channel']==9126
        for key in ('A','B'):
            aux=json.loads(query('/api/aoip?source='+key))
            assert not aux['running'] and not aux['config']['enabled']
        assert json.loads(query('/api/time'))['config']['server']=='time.cloudflare.com'
        assert not json.loads(query('/api/archive'))['files']
        assert query('/panel.css')==(root/'sw/web/panel.css').read_bytes()
        assert query('/live.js')==(root/'sw/web/live.js').read_bytes()
        status=json.loads(query("/api/status"))
        assert not status["demo"] and not status["streaming"] and "ad9361-phy" in status["error"],status['error']
        assert ('http://'+address+'/').encode() in query('/device.xml')
        a=json.loads(query('/api/archive'))
        assert a['free']>0
        print("PASS sdboot, CRCs, Linux, SD, IPv4, HTTP/80, UPnP XML, no fake data without hardware")
        # The guest uses a disposable overlay. Saving must not break the
        # current HTTP connection or change discovery until reboot.
        changed=dict(name='lab-radio',mode='static',address='192.168.42.8',prefix=24)
        if case=='file':
            assert net['ip_file']=='active' and net['config']['address']==address
            changed.update(address=address)
        staged=json.loads(query('/api/network',changed))
        assert staged['config']==changed and staged['active']==net['active'] and staged['pending']
        assert staged==json.loads(query('/api/network'))
        assert not json.loads(query('/api/network',net['config']))['pending']
        print('PASS stage and revert network settings over HTTP')
        if os.getenv("CHECK_SSH"):
            import paramiko
            for attempt in range(100):
                if b"Running in background" in path.read_bytes():break
                time.sleep(1)
            else:raise RuntimeError('SSH startup not confirmed')
            time.sleep(1)
            # A subsequent boot reuses the saved host key. On an emulated
            # Zynq without an RNG the first handshake can wait for Linux.
            if b"crng init done" not in path.read_bytes():
                with socket.create_connection(("127.0.0.1",sshport),timeout=10) as pending:
                    for _ in range(180):
                        if b"crng init done" in path.read_bytes():break
                        query("/api/update")
                        time.sleep(.2)
            with paramiko.SSHClient() as client:
                # Disposable QEMU guest, isolated loopback forwarding only.
                client.set_missing_host_key_policy(paramiko.AutoAddPolicy())
                client.connect("127.0.0.1",port=sshport,username="root",password=os.environ.get("TEST_NEW_PASSWORD","libre"),
                               look_for_keys=False,allow_agent=False,timeout=60,banner_timeout=90)
                _,out,err=client.exec_command("id -u && test -s /sd/data/ssh/host_ed25519 && echo OK", get_pty=True)
                assert out.read().split()==[b"0",b"OK"]
                print("PASS Dropbear, root login and PTY in private ARM test guest")
                if os.getenv("TEST_SPLIT_FS"):
                    _,out,_=client.exec_command('cat /proc/mounts')
                    mounts=out.read()
                    assert b'/sd vfat ro,' in mounts and b'/sd/data ext4 rw,' in mounts,mounts
                    print('PASS read-only FAT32 boot and writable journaled ext4')
                    if os.getenv("CHECK_RECOVERY"):
                        import hashlib
                        for name in ['system.dtb','devicetree.dtb','uImage','uEnv.txt','uramdisk.image.gz','boot.bin']:
                            _,out,_=client.exec_command('sha256sum /sd/data/previous-system/'+name)
                            assert out.read().split()[0].decode()==hashlib.sha256((root/'sd'/name).read_bytes()).hexdigest(),name
                        print('PASS all six recovery files on ext4')
                if os.getenv("CHECK_PASSWD"):
                    import secrets
                    changed=os.environ.get("TEST_CHANGE_PASSWORD",secrets.token_urlsafe(24)).encode()
                    chan=client.invoke_shell()
                    chan.settimeout(40)
                    def until(marker):
                        data=b""
                        while marker not in data.lower():
                            chunk=chan.recv(2048)
                            if not chunk:raise RuntimeError('Guest shell stopped')
                            data+=chunk
                            if b"# " in data and marker!=b"# " and marker not in data.lower():
                                raise RuntimeError(data.replace(changed,b"***")[-350:])
                    until(b"# ")
                    chan.sendall(b"passwd\n")
                    for _ in range(2):
                        until(b"password:")
                        chan.sendall(changed+b"\n")
                    until(b"saved on sd")
                    chan.close()
                    with paramiko.SSHClient() as check:
                        check.set_missing_host_key_policy(paramiko.AutoAddPolicy())
                        check.connect("127.0.0.1",port=sshport,username="root",password=changed.decode(),
                                      look_for_keys=False,allow_agent=False,timeout=12)
                        _,out,_=check.exec_command("test -s /sd/data/ssh/shadow && echo OK")
                        assert out.read().strip()==b"OK"
                    print("PASS interactive passwd, SD save, login with new password")
    finally:
        if p.poll() is None:p.terminate()
        p.wait()
