"""Create a disposable MBR/FAT32 card for QEMU. Never opens a physical drive.
Use the files in sd/ for a real card so the media library can use the full space.
"""
from pyfatfs.PyFat import PyFat
from pyfatfs.PyFatFS import PyFatFS
import struct,os,gzip
import tempfile
from pathlib import Path
import shutil
import sys
sd = Path(__file__).resolve().parents[1]/"sd"
card = Path("testcard.img")
mib=1024**2
size=128*mib
split=os.getenv("TEST_SPLIT_FS")
if split:size=256*mib
with tempfile.TemporaryDirectory() as tmp:
    part=Path(tmp)/"fat32.bin"
    with part.open("wb") as f:
        f.truncate(size-mib)
    pf=PyFat()
    pf.mkfs(str(part),PyFat.FAT_TYPE_FAT32,size=size-mib,label="LIBREFM",volume_id=0x5A5A4D50)
    pf.close()
    files=sorted(sd.glob("*"), key=lambda f:f.name.lower()!="boot.bin")
    with PyFatFS(str(part)) as fs:
        if split:
            fs.makedir('data')
            fs.writebytes('FMSDATA.TAG',b'FMscope-v1\n')
        template=sd.parent/'build/IP.txt'
        if template.is_file():fs.writebytes('IP.txt',template.read_bytes())
        case=os.environ.get('TEST_NETWORK')
        if case=='file':fs.writebytes('IP.txt',b'\xef\xbb\xbf# optional\r\n192.168.26.73\r\n')
        if case in ('legacy','static') and not split:
            fs.makedir('data')
            fs.makedir('data/archive')
            if case=='static':
                fs.writebytes('data/network.json',b'{"mode":"static","name":"studio-7","address":"192.168.26.64","prefix":24,"mac":"02:01:02:03:04:05"}')
        for x in files:
            if x.is_file():
                fs.writebytes(x.name,x.read_bytes())
    # Advertise 2048 hidden sectors in the primary and backup boot sectors.
    with part.open("r+b") as f:
        for sector in (0,6):
            f.seek(sector*512+28)
            f.write(struct.pack("<I",2048))
    mbr=bytearray(512)
    mbr[446:462]=struct.pack("<B3sB3sII",128,b"\x20\x21\x00",12,b"\xfe\xff\xff",2048,(size-mib)//512)
    if split:
        mbr[462:478]=struct.pack("<B3sB3sII",0,b"\xfe\xff\xff",0x83,b"\xfe\xff\xff",size//512,size//512)
    mbr[510:]=bytes.fromhex("55aa")
    with card.open("wb") as f,part.open("rb") as source:
        f.write(mbr)
        f.seek(mib)
        shutil.copyfileobj(source,f,1024**2)
        if split:
            with gzip.open(split,"rb") as source:shutil.copyfileobj(source,f,1024**2)
            assert f.tell()==2*size
with PyFatFS(str(card),offset=mib,read_only=True) as fs:
    for x in files:
        if x.is_file():
            assert fs.readbytes(x.name)==x.read_bytes()
            print(x.name,x.stat().st_size,"OK")

