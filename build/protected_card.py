"""Build a clean dual-partition image. No device I/O, no user data.
Run tests/ext4_fixture.py and tests/ext4_fixture.py --large first, then
run this script with pyfatfs on PYTHONPATH. Verify the SD manifest first.
"""
from pathlib import Path
import tempfile,hashlib,struct,os,gzip,sys,subprocess,re
root=Path(__file__).resolve().parents[1]
fixtures=root/'work/beta/fs-test'
version=re.search(r'const publicVersion = "([0-9.a-z-]+)"',(root/'sw/monitor.go').read_text(encoding="utf-8"))[1]
out=root/'output/beta'
out.mkdir(parents=True,exist_ok=True)
path=out/('LibreFMscope-'+version+'-4GB-ext4.img.gz')
mib=1024**2
boot=256*mib
data=3500*mib
for line in (root/'reports/sd.sha256').read_text().splitlines():
    sha,name=line.split('  ')
    assert hashlib.sha256((root/'sd'/name).read_bytes()).hexdigest()==sha
with tempfile.TemporaryDirectory(dir=root/'work') as folder:
    subprocess.run([sys.executable,'-B',root/'tests/card.py'],cwd=folder,
                   env=dict(os.environ,TEST_SPLIT_FS=str(fixtures/'test-ext4.gz')),check=True)
    with (Path(folder)/'testcard.img').open('rb') as fat, gzip.open(fixtures/'data-3500.gz','rb') as ext, gzip.open(path,'wb',compresslevel=5) as f:
        mbr=bytearray(fat.read(512))
        assert struct.unpack_from('<I',mbr,470)[0]==boot//512 and mbr[466]==0x83
        struct.pack_into('<I',mbr,474,data//512)
        f.write(mbr)
        f.write(fat.read(mib-512))
        for _ in range(boot//mib-1):f.write(fat.read(mib))
        for _ in range(data//mib):f.write(ext.read(mib))
        assert not ext.read(1)
with gzip.open(path,'rb') as f:
    mbr=f.read(512)
    assert mbr[510:]==b'\x55\xaa'
    assert struct.unpack_from('<II',mbr,454)==(2048,(boot-mib)//512)
    assert struct.unpack_from('<II',mbr,470)==(boot//512,data//512)
    f.seek(boot+1024)
    sb=f.read(1024)
    assert sb[56:58]==b'\x53\xef' and sb[120:127]==b'FMSDATA'
    assert struct.unpack_from('<I',sb,92)[0]&4
    assert struct.unpack_from('<I',sb,4)[0]*(1024<<struct.unpack_from('<I',sb,24)[0])==data
    while f.read(256*1024):pass
    assert f.tell()==boot+data
digest=hashlib.sha256(path.read_bytes()).hexdigest()
(out/(path.name+'.sha256')).write_text(digest+'  '+path.name+'\n',encoding='ascii')
print('PASS',path.name,boot+data,'bytes, SHA256',digest)

