"""Verify the actual Zynq, FDT, legacy uImage and initramfs, with no board attached."""
from pathlib import Path
import array
import hashlib
import struct
import sys
import zlib
import zipfile

root=Path(__file__).resolve().parents[1]
sd=root/"sd"
sys.path.insert(0,str(root/"build"))


def elf_image(path):
    data=path.read_bytes()
    assert data[:6]==b"\x7fELF\x01\x01" and data[18:20]==b"\x28\x00"
    phoff,=struct.unpack_from("<I",data,28)
    stride,count=struct.unpack_from("<HH",data,42)
    image=[]
    for i in range(count):
        kind,start,vaddr,addr,size=struct.unpack_from("<5I",data,phoff+i*stride)
        if kind==1 and size:
            image.append(data[start:start+size])
    assert len(image)==1
    return image[0]

def check_boot():
    data=(sd/"boot.bin").read_bytes()
    header=struct.unpack_from("<40I",data)
    assert header[8:10]==(0xaa995566,0x584c4e58)
    assert sum(header[8:19])&0xffffffff==0xffffffff
    assert header[12]+header[13]<=len(data)
    last=0
    for i,label in enumerate(("fsbl.elf","system_top.bit","u-boot.elf")):
        ph=struct.unpack_from("<16I",data,header[39]+64*i)
        assert sum(ph)&0xffffffff==0xffffffff, label
        begin,size=4*ph[5],4*ph[0]
        assert begin>=last and begin+size<=len(data)
        last=begin+size
        part=data[begin:last]
        if i==1:
            assert ph[6]&0x30==0x20 and b"\x66\x55\x99\xaa" in part[:128]
            bit=(root/"board"/label).read_bytes()
            # Catch a stale hardware handoff even if bootgen used the right bitstream.
            with zipfile.ZipFile(root/"board/FMscope.xsa") as hw:
                payloads=[entry for entry in hw.namelist() if entry.endswith(".bit")]
                assert len(payloads)==1 and hw.read(payloads[0])==bit, "FPGA image differs from the XSA"
            assert 0<len(bit)-size<512
            start=bit.index(bytes.fromhex("aa995566"))-part.index(bytes.fromhex("665599aa"))
            count,=struct.unpack_from(">I",bit,start-4)
            assert bit[start-5]==ord("e") and len(bit)==start+count
            words=array.array("I",bit[start:])
            assert words.itemsize==4
            words.byteswap()
            # Zynq bootgen rounds the partition to 32 bytes with configuration NOPs.
            assert 0<=size-count<32 and (size-count)%4==0
            assert words.tobytes()+struct.pack("<I",0x20000000)*((size-count)//4)==part
        else:
            assert ph[6]&0x30==0x10
            if i==0:assert (begin,size)==header[12:14]
            if i==2:assert ph[4]==0x4000000
            assert part==elf_image(root/"board/stock"/label)
        print("Zynq",label,hex(begin),size,"bytes, header and payload OK")
def check_image(name,kind):
    data=(sd/name).read_bytes()
    hdr=bytearray(data[:64])
    magic,crc,_,size,_,_,dcrc,os,arch,imgtype,compression=struct.unpack_from(">7I4B",hdr)
    assert magic==0x27051956 and (os,arch,imgtype)==(5,2,kind)
    hdr[4:8]=bytes(4)
    assert zlib.crc32(hdr)==crc and len(data)==size+64 and zlib.crc32(data[64:])==dcrc
    print(name,size,"bytes, header and data CRC OK")
    return data[64:]

check_boot()
check_image('uImage',2)
check_image('uramdisk.image.gz',3)
