"""Run a signed upgrade on an isolated disposable FAT volume, never on a physical board."""
import os,subprocess,sys,shutil,tempfile,json,re
from pathlib import Path
src=Path(__file__).resolve().parents[1]
go=os.getenv('GO','go')
full='--system' in sys.argv
app_first='--app-first' in sys.argv
if app_first and not full:raise SystemExit('--app-first requires --system')
if '--split' in sys.argv:
    if not os.getenv('CHECK_SSH'):raise RuntimeError('Split test requires CHECK_SSH=1')
    os.environ['TEST_SPLIT_FS']=str(src/'work/beta/fs-test/test-ext4.gz')
with tempfile.TemporaryDirectory(dir=src/'work') as tmp:
    root=Path(tmp)
    for name in ['work','reports','tests','build','linux']:
        (root/name).mkdir()
    shutil.copytree(src/'board/stock',root/'board/stock')
    shutil.copytree(src/'sd',root/'sd')
    for f in ['build/IP.txt','linux/init','linux/initial-shadow','linux/passwd','linux/ssh-start','linux/dhcp-event','build/image.py']:
        shutil.copyfile(src/f,root/f)
    old=src/'sw/update.go'
    code=old.read_text(encoding="utf-8-sig")
    release=int(re.search(r'const appRevision = (\d+)',code)[1])
    replacement=root/'previous.go'
    replacement.write_text(code.replace(f'const appRevision = {release}',f'const appRevision = {release-1}'),encoding='utf-8')
    overlay=root/'overlay.json'
    overlay.write_text(json.dumps({'Replace':{str(old):str(replacement)}}))
    subprocess.run([go,'build','-trimpath','-overlay',overlay,'-ldflags','-s -w','-o',root/'work/fmscope','.'],cwd=src/'sw',check=True,env=dict(os.environ,GOOS='linux',GOARCH='arm',GOARM='7',CGO_ENABLED='0'))
    subprocess.run([sys.executable,'build/image.py','ram'],cwd=root,check=True)
    pkg='LibreFMscope.fms' if full else 'LibreFMscope.fmu'
    shutil.copyfile(src/'work'/pkg,root/'work/next.fmu')
    if full:
        if app_first:
            shutil.copyfile(src/'work/LibreFMscope.fmu',root/'work/app.fmu')
        # QEMU starts directly at U-Boot, so a marked stand-in can verify
        # both boot.bin replacement and the previous-system copy.
        with (root/'sd/boot.bin').open('ab') as b:b.write(b'QEMU-only')
    card=(src/'tests/card.py').read_text(encoding='utf-8-sig').replace('size=128*mib','size=256*mib')
    (root/'tests/card.py').write_text(card,encoding='utf-8')
    boot=(src/'tests/boot.py').read_text(encoding='utf-8-sig')
    block="""
        pkg=P("next.fmu").read_bytes()
        def install(blob,expected):
            con=http.client.HTTPConnection("127.0.0.1",port,timeout=45)
            try:
                con.request("POST","/api/update",blob,headers={"Content-Type":"application/octet-stream"})
                res=con.getresponse()
                info=json.loads(res.read())
                assert res.status==expected,info
                return info
            finally:con.close()
        ver=json.loads(query('/api/update'))['revision']
        print('Initial application',ver,flush=True)
        assert install(pkg[:-1]+bytes([pkg[-1]^1]),400)['error']
        print('Invalid signature rejected',flush=True)
        result=install(pkg,200)
        assert result['revision']==ver+1
        for i in range(75):
            time.sleep(1)
            try:
                if json.loads(query('/api/update'))['revision']==ver+1:break
            except (OSError,http.client.HTTPException):
                pass
        else:raise RuntimeError('Updated application not responding')
        assert query('/live.js')==(root/"sw/web/live.js").read_bytes()
        assert install(pkg,400)['error']
        print('PASS verified release',ver+1,'installed on virtual SD, restarted application, repeated release refused')
"""
    if full:
        if os.environ.get("CHECK_SSH"):
            import secrets
            os.environ["CHECK_PASSWD"]="1"
            os.environ["TEST_CHANGE_PASSWORD"]=secrets.token_urlsafe(22)
        boot=boot.replace(',snapshot=on','')
        if app_first:
            # Loading just the FMU must not prevent installing the matching
            # bitstream. Keep the receiver's boot revision for comparison.
            block=block.replace('pkg=P("next.fmu")','pkg=P("app.fmu")')+"""
        assert json.loads(query('/api/update'))['needsSystem']
        pkg=P("next.fmu").read_bytes()
        result=install(pkg,200)
        assert result["revision"]==ver+1
        print("PASS matching system accepted after app-only upgrade",flush=True)
"""
        else:
            block=block.split('        for i in range(75):')[0]
        block=block.replace('timeout=45','timeout=240')+"""
        assert result["system"]
        p.wait(timeout=60)
        print("PASS signed full update accepted, guest rebooted",flush=True)
"""
    marker='    finally:\n        if p.poll()'
    restart=boot.replace("subprocess.run([sys.executable,'../tests/card.py'],check=True)","pass")
    boot=boot.replace(marker,block+marker)
    assert "install(pkg,200)" in boot
    shutil.copytree(src/'sw/web',root/'sw/web')
    (root/'tests/boot.py').write_text(boot,encoding='utf-8')
    try:
        subprocess.run([sys.executable,'-u','tests/boot.py'],cwd=root,check=True)
        if full:
            from pyfatfs.PyFatFS import PyFatFS
            with PyFatFS(str(root/'work/testcard.img'),offset=1024**2,read_only=True) as fat:
                for name in ['system.dtb','devicetree.dtb','uImage','uEnv.txt','uramdisk.image.gz','boot.bin']:
                    assert fat.readbytes(name)==(src/'sd'/name).read_bytes(),name
                    if not os.getenv('TEST_SPLIT_FS'):
                        assert fat.readbytes('data/previous-system/'+name)==(root/'sd'/name).read_bytes(),name
                print("PASS read back all six boot files",flush=True)
            if os.getenv('TEST_SPLIT_FS'):os.environ['CHECK_RECOVERY']="1"
            restart=restart.replace(marker, f"        final=json.loads(query('/api/update'))\n        assert final['revision']=={release} and not final['needsSystem']\n"+marker)
            (root/'tests/boot.py').write_text(restart,encoding='utf-8')
            shutil.copyfile(root/'reports/uboot.log',src/'reports/beta/first-boot.log')
            if os.environ.get("CHECK_SSH"):
                del os.environ["CHECK_PASSWD"]
                os.environ["TEST_NEW_PASSWORD"]=os.environ.pop("TEST_CHANGE_PASSWORD")
            subprocess.run([sys.executable,'-u','tests/boot.py'],cwd=root,check=True)
            print("PASS updated Linux boots from the same virtual SD and reports",release)
    finally:
        if (root/'reports/uboot.log').exists():shutil.copyfile(root/'reports/uboot.log',src/('reports/beta/full-boot.log' if full else 'reports/update-boot.log'))


