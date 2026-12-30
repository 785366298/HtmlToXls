"""Deterministic JPEG and PNG fixtures with known sample values."""
import io
import random
import re
import struct
import zlib

from PIL import Image


def segment(marker, data):
    return bytes([255,marker])+struct.pack(">H",2+len(data))+data


def jpeg_tables():
    # M6. Change DHT and SOS together, preserving every code and entropy byte.
    buf=io.BytesIO()
    Image.new("L",(8,8),127).save(buf,"JPEG",quality=85)
    base=buf.getvalue()
    dq=base.index(b"\xff\xdb")
    frame=base.index(b"\xff\xc0")
    dc=base.index(b"\xff\xc4")
    ac=base.index(b"\xff\xc4",dc+2)
    sos=base.index(b"\xff\xda")
    assert dq+69==frame and base[dq+4]==base[dc+4]==base[sos+6]==0 and base[ac+4]==16
    wide=segment(0xdb,b"\x10"+struct.pack(">64H",*base[dq+5:frame]))
    good,bad=[],[]
    for mode in (0xc0,0xc1):
        raw=bytearray(base)
        raw[frame+1]=mode
        for d,a in ((0,0),(1,1),(2,0),(0,3),(3,2)):
            pic=raw.copy()
            pic[dc+4],pic[ac+4],pic[sos+6]=d,16+a,16*d+a
            (good if mode==0xc1 or max(d,a)<=1 else bad).append(bytes(pic))
        # Undefined table, wide DQT before SOF, and redefinition before SOS.
        raw=bytes(raw)
        bad.extend([raw[:sos+6]+b"\x20"+raw[sos+7:],raw[:dq]+wide+raw[frame:],
                    raw[:sos]+wide+raw[sos:]])
        good.append(raw[:dq]+wide+raw[dq:])  # replaced with 8-bit before use
        extra=segment(0xc4,b"\x02"+raw[dc+5:ac])
        (bad if mode==0xc0 else good).append(raw[:frame]+extra+raw[frame:])
    # The baseline Huffman restriction does not apply to quantization IDs.
    pic=bytearray(base)
    pic[dq+4]=pic[frame+12]=3
    good.append(bytes(pic))
    # SOF2 can use DC 2 and AC 3. DC refinement has no Huffman selector.
    buf=io.BytesIO()
    Image.new("L",(8,8),127).save(buf,"JPEG",progressive=True,quality=85)
    pic=bytearray(buf.getvalue())
    for marker in re.finditer(b"\xff[\xc4\xda]",bytes(pic)):
        pos=marker.start()
        if pic[pos+1]==0xc4:
            pic[pos+4]=0x13 if pic[pos+4] else 2
        elif pic[pos+7]:
            pic[pos+6]=3
        elif not pic[pos+9]>>4:
            pic[pos+6]=0x20
    good.append(bytes(pic))
    return good,bad


def jpeg_boundaries():
    def cmyk(size, progressive=False):
        buf=io.BytesIO()
        Image.new("CMYK",(size,size),(127,)*4).save(buf,"JPEG",subsampling=0,progressive=progressive)
        return buf.getvalue()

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


def chunk(tag, data):
    return struct.pack(">I",len(data))+tag+data+struct.pack(">I",zlib.crc32(tag+data))


def png_chunks():
    # M10/M11. Keep checksums and raster bytes valid in every negative case.
    def png(body, color=3, depth=1):
        header=struct.pack(">IIBBBBB",1,1,depth,color,0,0,0)
        return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",header)+body+chunk(b"IEND",b"")

    def idat(data):
        return chunk(b"IDAT",data)

    def trns(data):
        return chunk(b"tRNS",data)

    palette=chunk(b"PLTE",b"\xff\0\0")
    text=chunk(b"tEXt",b"FAKE\0X")
    packed=zlib.compress(b"\0\0")
    data,empty,alpha=idat(packed),idat(b""),trns(b"\0")
    good=[png(palette+text+empty+data),png(palette+alpha+data),
          png(palette+idat(packed[:1])+empty+idat(packed[1:])+text),
          png(chunk(b"PLTE",bytes(6))+alpha+data)]
    bad=[png(palette+empty+text+data),png(palette+data+text+empty),
         png(palette+idat(packed[:1])+text+idat(packed[1:])),
         png(palette+trns(b"\0\x80")+data),png(palette+trns(b"")+data),
         png(palette+alpha+trns(b"\xff")+data),png(palette+data+alpha),
         png(alpha+palette+data),png(palette+empty+alpha+data)]
    for color,channels in ((0,1),(2,3),(4,2),(6,4)):
        for depth in ((1,2,4,8,16) if color==0 else (8,16)):
            raster=idat(zlib.compress(bytes(1+(depth*channels+7)//8)))
            if color in (4,6):
                bad.append(png(trns(bytes(2*(channels-1)))+raster,color,depth))
                continue
            valid=struct.pack(">H",(1<<depth)-1)*channels
            good.append(png(trns(valid)+raster,color,depth))
            if color==2:
                good.append(png(palette+trns(valid)+raster,color,depth))
                bad.append(png(trns(valid)+palette+raster,color,depth))
            for value in (valid[:-1],valid+b"\0"):
                bad.append(png(trns(value)+raster,color,depth))
            if depth<16:
                bad.append(png(trns(valid[:-2]+struct.pack(">H",1<<depth))+raster,color,depth))
    return good,bad


def png_ancillary():
    # M16. The same one-pixel red raster, including valid CRCs on bad metadata.
    start=b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",1,1,8,6,0,0,0))
    palette=chunk(b"PLTE",b"\xff\0\0")
    raster=chunk(b"IDAT",zlib.compress(bytes.fromhex("00ff0000ff")))
    end=chunk(b"IEND",b"")
    gamma=struct.pack(">I",45455)
    density=struct.pack(">IIB",100,100,1)
    chroma=struct.pack(">8I",31270,32900,64000,33000,30000,60000,15000,6000)
    good,bad=[],[]
    for tag,value,invalid in (
            (b"gAMA",gamma,[bytes(4),b"\x80\0\0\0"]),
            (b"sRGB",b"\0",[b"\x04"]),
            (b"pHYs",density,[b"FAKE",density[:-1]+b"\2",b"\xff"+density[1:]]),
            (b"cHRM",chroma,[b"FAKE",struct.pack(">II",60000,50000)+chroma[8:]])):
        block=chunk(tag,value)
        good.append(start+block+raster+end)
        bad.extend(start+chunk(tag,v)+raster+end for v in [value[:-1],value+b"\0",*invalid])
        bad.extend([start+block*2+raster+end,start+raster+block+end])
        (good if tag==b"pHYs" else bad).append(start+palette+block+raster+end)
    good.extend([start+chunk(b"sRGB",b"\3")+raster+end,
                 start+chunk(b"cHRM",chroma)+chunk(b"gAMA",gamma)+chunk(b"sRGB",b"\0")+
                 palette+chunk(b"pHYs",density[:-1]+b"\0")+raster+end])
    return good,bad


def png_metadata_cases():
    """M20. Keep CRC and raster valid, including at palette/bit-depth boundaries."""
    good,bad=[],[]
    palette=chunk(b"PLTE",bytes.fromhex("ff0000 0000ff"))
    end=chunk(b"IEND",b"")

    def parts(color,depth,channels):
        header=struct.pack(">IIBBBBB",1,1,depth,color,0,0,0)
        raster=bytes(1+(depth*channels+7)//8)
        return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",header),chunk(b"IDAT",zlib.compress(raster))

    for color,channels in ((0,1),(2,3),(3,1),(4,2),(6,4)):
        for depth in ((1,8) if color==3 else (1,8,16) if color==0 else (8,16)):
            start,data=parts(color,depth,channels)
            plte=palette if color==3 else b""
            bg=b"\1" if color==3 else struct.pack(">H",(1<<depth)-1)*(1 if color in (0,4) else 3)
            bits=b"\x08"*3 if color==3 else bytes([depth])*channels
            for tag,value in ((b"bKGD",bg),(b"sBIT",bits)):
                before,after=(plte,b"") if tag==b"bKGD" else (b"",plte)
                block=chunk(tag,value)
                good.append(start+before+block+after+data+end)
                bad.extend([start+before+block*2+after+data+end,start+plte+data+block+end])
                for v in (value[:-1],value+b"\0"):
                    bad.append(start+before+chunk(tag,v)+after+data+end)
            for v in (0,bits[0]+1):
                bad.append(start+chunk(b"sBIT",bits[:-1]+bytes([v]))+plte+data+end)
            if color==3:
                bad.extend([start+chunk(b"bKGD",bg)+palette+data+end,
                            start+palette+chunk(b"bKGD",b"\2")+data+end,
                            start+palette+chunk(b"sBIT",bits)+data+end])
            elif depth<16:
                bad.append(start+chunk(b"bKGD",bg[:-2]+struct.pack(">H",1<<depth))+data+end)

    start,data=parts(6,8,4)
    stamp=struct.pack(">H5B",2026,1,1,0,0,0)
    time=chunk(b"tIME",stamp)
    bg=chunk(b"bKGD",bytes(6))
    hist=chunk(b"hIST",struct.pack(">HH",1,0))
    good += [start+time+data+end,start+data+time+end,
             start+palette+bg+hist+data+end,start+bg+data+end]
    bad += [start+time+data+time+end,start+bg+palette+data+end,start+hist+data+end,
            start+palette+hist*2+data+end,start+palette+data+hist+end]
    for tag,values in ((b"bKGD",[b"X"]),(b"sBIT",[b"\x08"]),
                       (b"tIME",[b"X",stamp[:-1],stamp+b"\0",stamp[:-1]+b"\x3d"]),
                       (b"acTL",[b"X",bytes(8),bytes(9)]),(b"fcTL",[bytes(26)]),
                       (b"fdAT",[bytes(4)])):
        bad.extend(start+chunk(tag,v)+data+end for v in values)
    for n in (0,2,3,5,6):
        bad.append(start+palette+chunk(b"hIST",bytes(n))+data+end)

    # Other standard ancillary chunks have fixed fields or a bounded name
    # followed by variable-size records. A legal empty text field is allowed.
    for tag,value in ((b"cICP",bytes([1,13,0,1])),(b"cLLI",struct.pack(">II",10000,5000)),
                      (b"mDCV",struct.pack(">8H2I",32000,16500,15000,30000,7500,3000,
                                          15635,16450,1000000,1)),
                      (b"sPLT",b"FAKE\0\x08"+bytes(6)),(b"sPLT",b"FAKE\0\x10"+bytes(20))):
        good.append(start+chunk(tag,value)+data+end)
        bad.extend(start+chunk(tag,v)+data+end for v in (value[:-1],value+b"\0"))
    packed=zlib.compress(b"FAKE")
    for tag,value in ((b"tEXt",b"F\0"),(b"zTXt",b"F\0\0"+packed),
                      (b"iTXt",b"F\0\0\0\0\0"),(b"iTXt",b"F\0\1\0\0\0"+packed),
                      (b"eXIf",bytes.fromhex("49492a00 08000000 0000 00000000"))):
        good.append(start+data+chunk(tag,value)+end)
    for tag,value in ((b"tEXt",b"F"),(b"zTXt",b"F\0\0"),(b"iTXt",b"F\0\0\0\0"),
                      (b"iTXt",b"F\0\1\0\0\0"),(b"iCCP",b"F\0\0X"),(b"eXIf",bytes(7)),
                      (b"sPLT",b"F\0\x08"),(b"sPLT",b"F\0\x04"+bytes(6))):
        bad.append(start+chunk(tag,value)+data+end)
    return good,bad


def indexed_png(depth, entries, interlace, filt, raster):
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
