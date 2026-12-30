"""Deterministic JPEG scan and indexed PNG fixtures with known sample values."""
import io
import random
import struct
import zlib

from PIL import Image


def jpeg_boundaries():
    def cmyk(size, progressive=False):
        buf=io.BytesIO()
        Image.new("CMYK",(size,size),(127,)*4).save(buf,"JPEG",subsampling=0,progressive=progressive)
        return buf.getvalue()

    def segment(marker, data):
        return bytes([255,marker])+struct.pack(">H",2+len(data))+data

    # Each constant CMYK block uses DC=0 and EOB. Repack the exact number
    # of blocks so even the invalid cases have the correct entropy length.
    base=cmyk(8)
    sof=base.index(b"\xff\xc0")
    sos=base.index(b"\xff\xda")
    assert base[sos+16:-2]==bytes.fromhex("28a28a")

    def scans(factors, groups):
        frame=bytearray(base[:sos])
        frame[sof+11:sof+23:3]=bytes(factors)
        for group in groups:
            selectors=b"".join(base[sos+5+2*i:sos+7+2*i] for i in group)
            frame+=segment(0xda,bytes([len(group)])+selectors+b"\0\x3f\0")
            count=1 if len(group)==1 else sum((factors[i]>>4)*(factors[i]&15) for i in group)
            bits="001010"*count
            bits+="1"*(-len(bits)%8)
            frame+=int(bits,2).to_bytes(len(bits)//8,"big")
        return bytes(frame)+b"\xff\xd9"

    all_four=[(0,1,2,3)]
    good=[scans([0x22,0x22,0x11,0x11],all_four),
          scans([0x22]*4,[(0,1),(2,3)]),  # 8 blocks per scan, 16 in frame
          scans([0x44]*4,[(0,),(1,),(2,),(3,)])]  # one block per MCU
    bad=[scans([0x22,0x22,0x21,0x11],all_four),scans([0x22]*4,all_four)]
    for progressive in (False,True):
        raw=cmyk(16,progressive)
        start=raw.index(b"\xff\xc2" if progressive else b"\xff\xc0")
        scan=raw.index(b"\xff\xda")
        assert raw[scan+4]==raw[start+9]==4
        over=bytearray(raw)
        over[start+11:start+23:3]=b"\x22"*4
        bad.append(bytes(over))
        # Valid unused conditioning pairs and opaque APP/COM payloads.
        extra=segment(0xcc,b"\x00\x10\x13\x3f")+segment(0xed,b"example")+segment(0xfe,b"FAKE")
        good.extend([raw,raw[:scan]+extra+raw[scan:]])
        invalid=[(0xcc,v) for v in (b"",b"\x00",b"\x00\x10\x13",b"\x04\x10",b"\x20\x10",
                                    b"\x00\x01",b"\x10\x00",b"\x00\x10\x13\x40")]
        invalid.extend([(0xdb,b""),(0xc8,b""),(0xdd,b"\0"),(0xdc,b"\0"),(0xdf,b"")])
        for tag,data in invalid:
            bad.append(raw[:scan]+segment(tag,data)+raw[scan:])
    return good,bad


def indexed_png(depth, entries, interlace, filt, raster):
    def chunk(tag, data):
        return struct.pack(">I",len(data))+tag+data+struct.pack(">I",zlib.crc32(tag+data))

    height,width=len(raster),len(raster[0])
    ihdr=struct.pack(">IIBBBBB",width,height,depth,3,0,0,interlace)
    palette=b"".join(bytes([i,255-i,0]) for i in range(entries))
    adam7=[(0,0,8,8),(4,0,8,8),(0,4,4,8),(2,0,4,4),(0,2,2,4),(1,0,2,2),(0,1,1,2)]
    data=bytearray()
    for x,y,dx,dy in adam7 if interlace else [(0,0,1,1)]:
        if x>=width:
            continue
        prev=None
        for line in raster[y::dy]:
            # Padding deliberately contains all ones, often an invalid index.
            bits="".join(f"{v:0{depth}b}" for v in line[x::dx])
            bits+="1"*(-len(bits)%8)
            row=int(bits,2).to_bytes(len(bits)//8,"big")
            data.append(filt)
            for i,value in enumerate(row):
                a=row[i-1] if i else 0
                b=prev[i] if prev else 0
                c=prev[i-1] if i and prev else 0
                paeth=min((a,b,c),key=lambda v:abs(a+b-c-v))
                prediction=(0,a,b,(a+b)//2,paeth)[filt]
                data.append((value-prediction)%256)
            prev=row
    packed=zlib.compress(data)
    return (b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",ihdr)+chunk(b"PLTE",palette)+
            chunk(b"IDAT",packed[:3])+chunk(b"IDAT",packed[3:])+chunk(b"IEND",b""))


def palette_boundaries():
    good=[indexed_png(8,n,0,0,[[n-1]]) for n in (1,2)]
    bad=[indexed_png(8,1,0,0,[[1]]),indexed_png(8,2,0,0,[[255]]),
         indexed_png(1,3,0,0,[[0]])]
    rng=random.Random(113)
    for depth,entries in ((1,1),(2,3),(4,11),(8,131)):
        for interlace in (0,1):
            for filt in range(5):
                raster=[[rng.randrange(entries) for _ in range(19)] for _ in range(17)]
                raw=indexed_png(depth,entries,interlace,filt,raster)
                with Image.open(io.BytesIO(raw)) as im:
                    assert im.tobytes()==b"".join(bytes(row) for row in raster)
                good.append(raw)
                # Include interior packed samples, the last real sample and
                # each Adam7 subimage. All cases have valid CRC and zlib.
                for x,y in ([(16,16),(12,16),(16,12),(14,16),(16,14),(17,16),(18,15)]
                            if interlace else [(9,8),(18,16)]):
                    old=raster[y][x]
                    raster[y][x]=entries
                    bad.append(indexed_png(depth,entries,interlace,filt,raster))
                    raster[y][x]=old
    return good,bad
