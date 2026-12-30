"""Independent OfficeArt, Calc relationships, geometry and raster checks."""
import base64
import io
import posixpath
import random
import struct
import xml.etree.ElementTree as ET
import zlib
from zipfile import ZipFile

from PIL import Image, ImageDraw
from verify import workbook, records, u16, u32, column, NS


def picture(fmt, size, color, **opts):
    if color=="noise":
        im=Image.frombytes("RGB",size,random.Random(982).randbytes(size[0]*size[1]*3))
    else:
        im=Image.new("RGB",size,color)
        ImageDraw.Draw(im).rectangle((1,1,size[0]//2,size[1]//2),fill="black")
    f=io.BytesIO()
    im.save(f,format=fmt,**opts)
    return f.getvalue()


def img(raw, kind="png", fold=None):
    payload=base64.b64encode(raw).decode()
    if fold:
        assert len(payload)>76
        payload=fold.join(payload[i:i+76] for i in range(0,len(payload),76))
    return '<img alt="FAKE" src="data:image/'+kind+';base64,'+payload+'">'


def data_uris(create):
    # A valid one-pixel PNG with two required padding characters.
    png=("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8Dw"
         "HwAFAAH/iZk9HQAAAABJRU5ErkJggg==")
    prefix="data:image/png;base64,"

    def check(name, sources, embedded, media, bad, unsupported):
        cells="".join('<td>F<img alt="FAKE" src="'+src+'">A' for src in sources)
        row=["FA"]*embedded+["F[图片: FAKE]A"]*(bad+unsupported)
        create(name,"<table><tr>"+cells+"</table>",[("Table1",[row],[])],
               f"{embedded} 张图片已嵌入（{media} 份媒体），{bad+unsupported} 张图片未嵌入"
               f"（损坏 {bad}，不支持 {unsupported}，外部 0，超限 0）")

    check("uri-valid",[
        prefix+png,
        "DaTa:ImAgE/PnG;BaSe64,"+png,
        prefix+" \t"+png[:5]+"\r\n \t"+png[5:-1]+"\n=\r",
        prefix+png[:7]+"&#9;&#x20;&#13;&#xA;"+png[7:-2]+"&#61;&#10;=&#32;",
        prefix+png[:9]+"&Tab;&NewLine;"+png[9:],
        "&#9;data&#58;image/png;base64&#44;\n"+png,
    ],6,1,0,0)
    check("uri-bad",[
        prefix+png[:3]+"\n@"+png[3:],
        prefix+png[:3]+"&nbsp;"+png[3:],
        prefix+png[:3]+"\u00a0"+png[3:],
        prefix+png.rstrip("="),
        prefix+png[:-1]+"\n",
        prefix+png+" \t=",
        prefix+png[:-3]+"h\n==",  # Nonzero pad bits, same decoded bytes.
        prefix+png[:12]+"=\r\n"+png[13:],
        "data:image/jpeg;base64,\n"+png,
        prefix+" \t&#10;\r\n",
        prefix[:-1],
    ],0,0,11,0)
    check("uri-unsupported",[
        "data:image/png;charset=utf-8;base64,"+png,
        "data:image/p ng;base64,"+png,
        "data:image/webp;base64,"+png,
    ],0,0,0,3)
    print("PASS data URI 空白与实体、大小写、媒体去重、填充和 MIME 分类")


def sized_png(png, size):
    # Insert a valid tEXt chunk before IEND to hit the decoded byte limit exactly.
    length=size-len(png)-12
    chunk=b"tEXt"+b"FAKE\0".ljust(length,b"x")
    return png[:-12]+struct.pack(">I",length)+chunk+struct.pack(">I",zlib.crc32(chunk))+png[-12:]


def pixels(raw):
    with Image.open(io.BytesIO(raw)) as im:
        return im.size, im.convert("RGBA").tobytes()


def children(data):
    at=0
    while at<len(data):
        header, kind, size=struct.unpack_from("<HHI",data,at)
        at+=8
        assert at+size<=len(data)
        yield kind, header>>4, data[at:at+size]
        at+=size
    assert at==len(data)


def native_shapes(path):
    """Read the description and ClientAnchor of each object in a one-sheet fixture."""
    stream=workbook(path)
    off,=[u32(v,0) for k,v in records(stream) if k==0x85]
    recs=list(records(stream,off))
    (kind,_,drawing),=children(b"".join(v for k,v in recs if k==0xec))
    assert kind==0xf002
    _,(_,_,group)=children(drawing)
    items=[]
    for _,_,shape in list(children(group))[1:]:
        _,opt,anchor,_=children(shape)
        assert opt[:2]==(0xf00b,3) and u16(opt[2],12)==0x8381 and anchor[0]==0xf010
        items.append((opt[2][18:-2].decode("utf-16le"),struct.unpack("<9H",anchor[2])))
    assert len(items)==sum(k==0x5d for k,v in recs)
    return recs,items


def attribute_slashes(create, png):
    # H6. Only a slash outside the attribute value introduces a self-closing tag.
    endings=['FAKE/>','FAKE/ >','"FAKE/"/>','FAKE />','/>']
    alts=["FAKE/","FAKE/","FAKE/","FAKE","/"]
    src="data:image/png;base64,"+base64.b64encode(png).decode()
    html='<table><tr>'+''.join('<td>A<img src="example.png" alt='+v+'B' for v in endings)
    html+='<td>A<img src=/>B<td>X<br/>Y<tr>'
    html+=''.join('<td><img src="'+src+'" alt='+v for v in endings)+'</table>'
    grid=[["A[图片: "+v+"]B" for v in alts]+["A[图片]B","X Y"],[""]*5]
    path=create("attribute-slashes",html,[("Table1",grid,[])],
                "5 张图片已嵌入（1 份媒体），6 张图片未嵌入（损坏 0，不支持 0，外部 6，超限 0）")
    assert [alt for alt,_ in native_shapes(path)[1]]==alts
    return path,alts


def numeric_references(create, png):
    # H7. Include the five controls without a replacement in the HTML table.
    mapped="€\x81‚ƒ„…†‡ˆ‰Š‹Œ\x8dŽ\x8f\x90‘’“”•–—˜™š›œ\x9džŸ"
    decimal=[f"&#{i};" for i in range(128,160)]
    hex_refs=[f"&#x{i:X};" for i in range(128,160)]
    html="<table><caption>X&#x85;&#128;Y</caption>"
    for refs in (decimal,hex_refs):
        html+="<tr>"+"".join("<td>"+v for v in refs)
    html+=('<tr><td>X\x85Y<td>X\x80Y<td><svg><![CDATA[&#133; &#x85; X\x85Y]]></svg>'
           '<td>A \t&#10;&nbsp; B<td><img alt="'+"".join(decimal)+'"><td>'+
           img(png).replace('alt="FAKE"','alt="'+"".join(hex_refs)+'"')+"</table>")
    grid=[list(mapped),list(mapped),["X Y","X\x80Y","&#133; &#x85; X Y","A B",
                                     "[图片: "+mapped+"]",""]]
    path=create("c1",html,[("X…€Y",grid,[])],"1 张图片已嵌入（1 份媒体），1 张图片未嵌入")
    assert [alt for alt,_ in native_shapes(path)[1]]==[mapped]
    return path,[mapped]


def tall_pictures(create):
    # L5. The first row includes the one-pixel sample size and all 14 audit
    # heights. The next two force opposite rounding errors in both directions.
    rows=[([(1,1)]+[(48,h) for h in (1,10,30,50,64,72,100,128,180,200,256,320,400,500)],2000),
          ([(1,1),(48,3)],17*55), ([(48,2),(48,7)],18*55), ([],2000)]
    html="<table>"
    expected=[]
    grid=[]
    for r,(sizes,n) in enumerate(rows):
        html+="<tr>"
        for c,(w,h) in enumerate(sizes):
            raw=picture("PNG",(w,h),"noise")
            expected.append((c,r,4,4,w,h,raw))
            html+="<td>"+img(raw)
        html+="<td>"+"A"*n
        grid.append([""]*len(sizes)+["A"*n])
    path=create("tall-pictures",html+"</table>",[("Table1",grid,[])],
                "19 张图片已嵌入（18 份媒体），0 张图片未嵌入")
    check_vertical(path,expected,[511,408,432,544])
    return path,expected


def high_edges(create):
    # L5. Keep the audit's unscaled images and ideal positions fixed,
    # including the neighbouring images that determine the minimum row height.
    rows=[("th","FAKE",36,[143,497]), ("td","FAKE",28,[390,495]),
          ("td","",4,[439]), ("td","",4,[440]), ("td","",4,[441]),
          ("td","",4,[291])]  # Calc's additional rounding of both edges
    expected=[]
    html="<table>"
    grid=[]
    for r,(tag,text,y,sizes) in enumerate(rows):
        html+="<tr>"
        grid.append([text]+[""]*(len(sizes)-1))
        for c,h in enumerate(sizes):
            raw=picture("PNG",(48,h),"noise")
            html+=("<td>" if c else "<"+tag+">"+text)+img(raw)
            expected.append((c,r,4,4 if c else y,48,h,raw))
    path=create("high-edges",html+"</table>",[("Table1",grid,[])],
                "8 张图片已嵌入（8 份媒体），0 张图片未嵌入")
    check_vertical(path,expected,[507,504,448,449,450,300])
    return path,expected


def check_vertical(path, expected, rows):
    recs,shapes=native_shapes(path)
    heights=[u16(v,6)/15 for k,v in recs if k==0x208]
    assert heights==rows,heights
    errors=[]
    for (_,a),(c,r,_,y,_,h,_) in zip(shapes,expected,strict=True):
        assert a[1]==a[5]==c and a[3]==a[7]==r and 0<=a[4]<a[8]<256
        top,bottom=(a[i]*heights[r]/256 for i in (4,8))
        errors.append((abs(top-y),abs(bottom-y-h),abs(bottom-top-h)))
    assert all(max(e)<1 for e in errors),errors
    print(f"PASS XLS {path.stem}，上端点、下端点、高度最大误差",
          *(round(max(e),4) for e in zip(*errors)),"px")


def wide_pictures(create):
    # L8. Keep the original pixel targets independent of the grid model.
    # The 74/80 pair exposes an extra end division on Calc import.
    for name,cols,cases in (("wide-merges",[8]*256,[(n,59*n-10) for n in (2,10,20,50,256)]),
                            ("unequal-ends",[74,80],[(2,1082),(2,721)])):
        grid,merges,expected=[],[],[]
        html="<table>"
        if name=="unequal-ends":
            grid.append(["x"*71,"x"*77])
            html+="<tr><td>"+"<td>".join(grid[0])
        for n,w in cases:
            r=len(grid)
            raw=picture("PNG",(w,24),"orange")
            html+=f"<tr><td colspan={n}>"+img(raw)
            grid.append([""]*n)
            merges.append(f"A{r+1}:{column(n)}{r+1}")
            expected.append((0,r,4,4,w,24,raw))
        path=create(name,html+"</table>",[("Table1",grid,merges)],
                    f"{len(cases)} 张图片已嵌入（{len(cases)} 份媒体），0 张图片未嵌入")
        recs,shapes=native_shapes(path)
        assert [u16(v,4)/256 for k,v in recs if k==0x7d]==cols
        widths=[(v*111-1)/15 for v in cols]
        errors=[]
        for (_,a),(n,w) in zip(shapes,cases,strict=True):
            assert a[1]==0 and a[5]==n-1 and max(a[2],a[6])<1024
            left=widths[0]*a[2]/1024
            right=sum(widths[:n-1])+widths[n-1]*a[6]/1024
            errors.append(max(abs(left-4),abs(right-4-w),abs(right-left-w)))
        assert max(errors)<=1,errors
        print(f"PASS XLS {name}，左右端点及图宽最大误差 {max(errors):.3f} px")
        yield path,expected


def drawing_group(g):
    ix=next(i for i,(k,v) in enumerate(g) if k==0xeb)
    parts=[g[ix][1]]
    while g[ix+1][0]==0x3c:
        ix+=1
        parts.append(g[ix][1])
    assert all(len(p)==8224 for p in parts[:-1])
    (kind,_,root),=children(b"".join(parts))
    assert kind==0xf000
    group=list(children(root))
    assert [k for k,_,_ in group]==[0xf006,0xf001,0xf00b,0xf11e]
    return group,len(parts)


def unpack_art(path, sources):
    stream=workbook(path)
    g=list(records(stream))
    group,count=drawing_group(g)
    assert count>=3
    assert struct.unpack("<8I",group[0][2])==(2050,3,7,2,1,5,2,2)
    media=list(children(group[1][2]))
    assert group[1][1]==len(media)==4
    for i,(kind,fmt,data) in enumerate(media):
        assert kind==0xf007 and fmt==data[0]==(5 if i==1 else 6)
        assert u32(data,24)==(2 if i==0 else 1) and u32(data,20)==len(data)-36
        (blip,_,payload),=children(data[36:])
        assert blip==(0xf01d if i==1 else 0xf01e) and payload[:16]==data[2:18]
        if i!=2:
            assert payload[17:]==sources[i]
        assert pixels(payload[17:])==pixels(sources[i])
    for idx,off in enumerate(v for k,v in g if k==0x85):
        recs=list(records(stream,u32(off,0)))
        parts=[v for k,v in recs if k==0xec]
        assert len(parts)==(4 if idx==0 else 1)
        pairs=[(k,v) for k,v in recs if k in (0xec,0x5d)]
        assert [k for k,_ in pairs]==[0xec,0x5d]*len(parts)
        (typ,_,drawing),=children(b"".join(parts))
        assert typ==0xf002
        (typ,did,dg),(_,_,shapes)=children(drawing)
        assert typ==0xf008 and did==idx+1
        assert struct.unpack("<II",dg)==(len(parts)+1,did*1024+len(parts))
        tree=list(children(shapes))
        assert len(tree)==len(parts)+1
        for j,(_,_,shape) in enumerate(tree[1:],1):
            obj=pairs[2*j-1][1]
            assert len(obj)==26 and struct.unpack_from("<4H",obj)==(21,18,8,j)
            fsp,opt,anchor,end=children(shape)
            assert fsp[:2]==(0xf00a,75) and u32(fsp[2],0)==1024*did+j
            assert opt[0]==0xf00b and u16(opt[2],0)==0x4104 and u32(opt[2],2)==j
            assert anchor[0]==0xf010 and end==(0xf011,0,b"")
            flags,c,x,r,y,c2,x2,r2,y2=struct.unpack("<9H",anchor[2])
            assert not flags and c==c2 and r==r2 and x<x2<1024 and y<y2<256
    print("PASS XLS 图组、分段、5 组 OBJ 与形状、4 份 BLIP 引用及原图字节和像素")


def rels(z, part):
    base, name=posixpath.split(part)
    links=ET.fromstring(z.read(posixpath.join(base,"_rels",name+".rels")))
    assert all(link.get("TargetMode","Internal")=="Internal" for link in links)
    return {link.get("Id"):posixpath.normpath(posixpath.join(base,link.get("Target"))).lstrip("/")
            for link in links}


def check_export(path, expected, media):
    rid="{http://schemas.openxmlformats.org/officeDocument/2006/relationships}"
    seen=set()
    errors=[]
    with ZipFile(path.with_suffix(".xlsx")) as z:
        assert len([p for p in z.namelist() if p.startswith("xl/media/")])==media
        assert len([p for p in z.namelist() if p.startswith("xl/drawings/drawing")])==len(expected)
        for i,items in enumerate(expected,1):
            sheet=f"xl/worksheets/sheet{i}.xml"
            page=ET.fromstring(z.read(sheet))
            drawing=rels(z,sheet)[page.find(NS+"drawing").get(rid+"id")]
            shapes=ET.fromstring(z.read(drawing))
            assert len(shapes)==len(items)
            widths={}
            for col in page.iter(NS+"col"):
                for j in range(int(col.get("min"))-1,int(col.get("max"))):
                    widths[j]=(round(float(col.get("width")))*111-1)/15
            heights={int(row.get("r"))-1:float(row.get("ht"))*4/3 for row in page.iter(NS+"row")}
            for a,(c,r,x,y,w,h,raw) in zip(shapes,items):
                assert a.tag.endswith("}twoCellAnchor") and a.get("editAs")=="oneCell"
                assert next(a.iterfind(".//{*}cNvPr")).get("descr")=="FAKE"
                pic=next(a.iterfind(".//{*}blip"))
                target=rels(z,drawing)[pic.get(rid+"embed")]
                seen.add(target)
                assert pixels(z.read(target))==pixels(raw)
                coords=[]
                for node in a[:2]:
                    col,dx,row,dy=[int(t.text) for t in node]
                    assert col>=c and row>=r
                    coords.append((sum(widths[j] for j in range(c,col))+dx/9525,
                                   sum(heights[j] for j in range(r,row))+dy/9525))
                assert (int(a[0][0].text),int(a[0][2].text))==(c,r)
                (x1,y1),(x2,y2)=coords
                got=(x1,y1,x2,y2,x2-x1,y2-y1)
                want=(x,y,x+w,y+h,w,h)
                error=max(abs(v-t) for v,t in zip(got,want))
                # Direct shape extents do not rely on a column width estimate.
                ext=a.find(".//{*}xfrm/{*}ext")
                actual=int(ext.get("cx"))/9525
                error=max(error,abs(actual-w))
                assert error<=1,(path.name,i,got,want,actual)
                errors.append(error)
        assert len(seen)==media
    print(f"PASS Calc {path.stem}，{len(expected)} 表 {len(errors)} 图 {media} 媒体，内部引用、像素、锚点与尺寸，最大误差 {max(errors):.3f} px")


def jpeg_matrix(example, run):
    # Same 360 encodings as the audit batch, checked in one workbook.
    cases=[]
    for mode in ("L","RGB","CMYK"):
        for sub in (0,1,2):
            for size in ((1,1),(33,17),(128,128),(2,219),(201,3)):
                for progressive in (True,False):
                    for color in ("black","noise"):
                        if size==(1,1):
                            im=Image.new(mode,size)
                        else:
                            im=Image.open(io.BytesIO(picture("PNG",size,color))).convert(mode)
                        for restart in (0,4):
                            buf=io.BytesIO()
                            im.save(buf,"JPEG",progressive=progressive,subsampling=sub,
                                    quality=94,restart_marker_blocks=restart)
                            cases.append(buf.getvalue())
    assert len(cases)==360
    # Component IDs need not increase numerically. Only their frame positions matter.
    remapped=bytearray(picture("JPEG",(20,24),"green"))
    frame=remapped.index(b"\xff\xc0")
    scan=remapped.index(b"\xff\xda")
    for i,ident in enumerate((7,2,5)):
        remapped[frame+10+3*i]=remapped[scan+5+2*i]=ident
    assert pixels(remapped)[0]==(20,24)
    cases.append(bytes(remapped))
    src=example("jpeg-matrix","<table>"+"".join("<tr><td>"+img(raw,"jpeg") for raw in cases)+"</table>")
    dst=src.with_suffix(".xls")
    report=run(src,dst,"--force")
    unique=list(dict.fromkeys(cases))
    assert f"361 张图片已嵌入（{len(unique)} 份媒体），0 张图片未嵌入" in report,report
    stream=workbook(dst)
    g=list(records(stream))
    group,_=drawing_group(g)
    off,=[u32(v,0) for k,v in g if k==0x85]
    assert sum(k==0x5d for k,v in records(stream,off))==len(cases)
    for (tag,fmt,item),raw in zip(children(group[1][2]),unique,strict=True):
        assert (tag,fmt)==(0xf007,5)
        (blip,_,payload),=children(item[36:])
        assert blip==0xf01d and payload[17:]==raw
    print("PASS 360 张顺序和渐进 JPEG 及非递增分量 ID 对照，核对 OBJ 数和原始媒体字节")


def jpeg_scans(create):
    # M6. The same synthetic 20x24 green rectangle and SOS edit as the audit.
    good=picture("JPEG",(20,24),"green",progressive=True)
    sequential=picture("JPEG",(20,24),"blue")  # Calc deduplicates identical pixels
    noise=picture("JPEG",(33,27),"noise",progressive=True,restart_marker_blocks=2)
    starts=[]
    pos=0
    while (pos:=good.find(b"\xff\xda",pos))!=-1:
        pos+=2
        starts.append(pos+int.from_bytes(good[pos:pos+2],"big"))
    dc,ac,refine=starts[0],starts[1],starts[5]
    assert good[dc-3:dc]==b"\x00\x00\x01" and good[ac-3:ac]==b"\x01\x05\x02"
    assert good[refine-3:refine]==b"\x01\x3f\x21"

    def edit(offset, value):
        return good[:offset]+bytes([value])+good[offset+1:]

    invalid=[
        edit(dc-1,0xf1),   # Ah > 13
        edit(dc-1,0x0e),   # Al > 13
        edit(dc-1,0x21),   # refinement before initial DC
        edit(dc-2,1),      # DC mixed with AC
        good[:dc-3]+b"\x01\x05"+good[dc-1:],  # interleaved AC
        edit(dc-4,0x30),   # undefined DC Huffman table
        edit(ac-4,0x03),   # undefined AC Huffman table
        edit(ac-2,64),     # spectral range
        edit(refine-1,0x20),  # skipped refinement bit
        edit(refine-1,0x10),  # wrong previous bit
        edit(refine-1,0x00),  # repeated initial band
        good[:ac]+good[ac+1:],  # truncated AC data, markers still intact
        good[:refine]+b"\x00"+good[refine:],  # extra entropy byte
        good[:-3]+good[-2:],  # shortened last scan with EOI
    ]
    # M6. Keep used codes intact when adding an illegal symbol at length 16.
    for raw in (sequential,good):
        sos=raw.index(b"\xff\xda")
        dht=raw.index(b"\xff\xc4")
        assert raw[sos+4]==3 and raw[dht+4]==0
        end=dht+21+sum(raw[dht+5:dht+21])
        extra=bytearray(raw)
        extra[dht+2:dht+4]=(int.from_bytes(raw[dht+2:dht+4],"big")+1).to_bytes(2,"big")
        extra[dht+20]+=1
        extra[end:end]=b"\xff"
        invalid.extend([
            raw[:sos+7]+raw[sos+9:sos+11]+raw[sos+7:sos+9]+raw[sos+11:],
            raw[:sos+7]+raw[sos+5:sos+7]+raw[sos+9:],  # duplicate component
            raw[:dht+4]+b"\x20"+raw[dht+5:],  # illegal DHT class
            raw[:end-1]+b"\xff"+raw[end:],  # last DC category (unused in sequential)
            bytes(extra),
            raw[:sos]+b"\xff\xc3\x00\x02"+raw[sos:],  # unexpected SOF3
            raw[:sos]+b"\xff\xcf\x00\x02"+raw[sos:],
            raw[:sos]+b"\xff\xc4\x00\x02"+raw[sos:],  # empty DHT
        ])
    # Never-selected tables preceding SOF, including a run reserved for progressive AC.
    for table,sym in ((0x03,12),(0x13,0x0b),(0x13,0x10),(0x23,0),(0x04,0)):
        unused=b"\xff\xc4\x00\x14"+bytes([table,1])+bytes(15)+bytes([sym])
        invalid.append(sequential[:2]+unused+sequential[2:])
    n=len(invalid)
    cases=[good,sequential,noise]+invalid
    path=create("jpeg-scans","<table>"+"".join("<tr><td>A"+img(raw,"jpeg")+"B" for raw in cases)+"</table>",
                [("Table1",[["AB"]]*3+[["A[图片: FAKE]B"]]*n,[])],
                f"3 张图片已嵌入（3 份媒体），{n} 张图片未嵌入（损坏 {n}，不支持 0，外部 0，超限 0）")
    stream=workbook(path)
    sheet,=[u32(v,0) for k,v in records(stream) if k==0x85]
    assert sum(k==0x5d for k,_ in records(stream,sheet))==3
    assert all(raw in stream for raw in (good,sequential,noise))
    assert all(raw not in stream for raw in invalid)
    print(f"PASS 渐进与顺序 JPEG 原字节和 OBJ，{n} 种帧、表及扫描异常均占位并计损坏")
    return path, (good,sequential,noise)


def codec_boundaries(create):
    from image_cases import (jpeg_boundaries, jpeg_tables, palette_boundaries, png_chunks,
                             png_ancillary, png_metadata_cases)
    for name,kind,fixtures in (("jpeg-blocks","jpeg",jpeg_boundaries),
                                ("jpeg-tables","jpeg",jpeg_tables),
                                ("png-chunks","png",png_chunks),
                                ("png-ancillary","png",png_ancillary),
                                ("png-metadata","png",png_metadata_cases),
                                ("png-indices","png",palette_boundaries)):
        good,bad=fixtures()
        for raw in good:
            pixels(raw)  # independent decoder for the positive controls
        n,m=len(good),len(bad)
        html="<table>"+"".join("<tr><td>A"+img(raw,kind)+"B" for raw in good+bad)+"</table>"
        path=create(name,html,[("Table1",[["AB"]]*n+[["A[图片: FAKE]B"]]*m,[])],
                    f"{n} 张图片已嵌入（{n} 份媒体），{m} 张图片未嵌入（损坏 {m}，不支持 0，外部 0，超限 0）")
        shapes=native_shapes(path)[1]
        assert [a[3] for _,a in shapes]==list(range(n))
        group,_=drawing_group(list(records(workbook(path))))
        for (_,fmt,data),raw in zip(children(group[1][2]),good,strict=True):
            assert fmt==(5 if kind=="jpeg" else 6)
            (_,_,payload),=children(data[36:])
            assert payload[17:]==raw
        print(f"PASS {name}，{n} 张有效图的原始字节与 OBJ，{m} 张异常图均占位并计损坏")


def media_structure(create):
    """M13, M14 and L9 fixed fixtures with explicit status/count checks."""
    from image_cases import chunk
    png=base64.b64decode(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8Dw"
        "HwAFAAH/iZk9HQAAAABJRU5ErkJggg==")
    unknown=chunk(b"faKe",b"FAKE")
    legal_pre=png[:33]+unknown+png[33:]
    legal_post=png[:-12]+unknown+png[-12:]
    bad_punct=png[:33]+chunk(b"fa!e",b"FAKE")+png[33:]
    bad_digit=png[:-12]+chunk(b"f1Ke",b"FAKE")+png[-12:]
    bad_leading=png[:33]+chunk(b"9aKe",b"FAKE")+png[33:]
    bad_ihdr=png[:8]+png[8:33]+png[8:]
    apng=(png[:33]+chunk(b"acTL",struct.pack(">II",1,0))+
          chunk(b"fcTL",struct.pack(">5I2H2B",0,1,1,0,0,1,10,0,0))+png[33:])
    gif=base64.b64decode("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAkQBADs=")
    gif_extra=gif[:-5]+bytes.fromhex("0444014401003b")
    raws=[png,legal_pre,legal_post,gif,bad_punct,bad_digit,bad_leading,bad_ihdr,gif_extra]
    html=("<table><tr>"+"".join("<td>"+img(raw,"gif" if i in (3,8) else "png")
                                for i,raw in enumerate(raws))+"<td>"+img(apng)+"</table>")
    good=4
    bad=len(raws)-good
    grid=[[""]*good+["[图片: FAKE]"]*(bad+1)]
    create("media-structure",html,[("Table1",grid,[])],
           f"{good} 张图片已嵌入（{good} 份媒体），{bad+1} 张图片未嵌入"
           f"（损坏 {bad}，不支持 1，外部 0，超限 0）")
    print("PASS PNG 非法块名/重复 IHDR、APNG 分类、GIF 结束码尾随数据和正常 GIF 回归")


def gif_controls(create):
    # M17. The control applies to the next rendering block, even across a comment.
    gif=base64.b64decode("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAkQBADs=")
    header,frame=gif[:19],gif[19:-1]
    opaque=bytes.fromhex("21 f9 04 00 00 00 00 00")
    clear=bytes.fromhex("21 f9 04 01 00 00 00 00")
    comment=b"\x21\xfe\x04FAKE\0"
    app=b"\x21\xff\x0bFAKEAPP1001\0"
    text_header=bytes.fromhex("21 01 0c 0000 0000 0100 0100 01 01 01 00")
    text=text_header+b"\x01F\x01A\0"
    # Two global colours, four local colours. Ignore the index when disabled.
    local=frame[:9]+b"\x81"+header[13:]+bytes(6)+frame[10:]
    index2=clear[:-2]+b"\x02\0"
    good=[opaque+frame,clear+frame,clear+comment+frame,clear+app+frame,
          clear+text+opaque+frame,clear+text+frame,frame+clear+text,
          index2+local,opaque[:-2]+b"\xff\0"+frame]
    bad=[prefix+frame for prefix in (opaque+clear,clear+opaque,clear+comment+opaque,
                                    opaque*2,clear+app+opaque)]
    bad += [index2+frame,clear[:-2]+b"\xff\0"+frame,clear[:-2]+b"\x04\0"+local,
            frame+clear,frame+clear+app,frame+clear+text_header[:-1],
            frame+clear+text_header+b"\x03X",frame+clear+text[:-1]]
    for size in (0,1,11,13):
        broken=b"\x21\x01"+bytes([size])+(b"X"*size+b"\0" if size else b"")
        bad += [clear+broken+opaque+frame,frame+clear+broken,broken+frame]
    blocks=good+bad+[clear+frame+opaque+frame]
    html="<table>"+"".join("<tr><td>A"+img(header+b+b";","gif")+"B" for b in blocks)+"</table>"
    n,m=len(good),len(bad)
    grid=[["AB"]]*n+[["A[图片: FAKE]B"]]*(m+1)
    path=create("gif-controls",html,[("Table1",grid,[])],
                f"{n} 张图片已嵌入（2 份媒体），{m+1} 张图片未嵌入（损坏 {m}，不支持 1，外部 0，超限 0）")
    assert [a[3] for _,a in native_shapes(path)[1]]==list(range(n))
    group,_=drawing_group(list(records(workbook(path))))
    for (_,fmt,data),alpha,refs in zip(children(group[1][2]),[255,0],[6,3],strict=True):
        (kind,_,payload),=children(data[36:])
        assert fmt==6 and kind==0xf01e and u32(data,24)==refs
        assert pixels(payload[17:])==((1,1),bytes([0,0,0,alpha]))
    print(f"PASS M17 GIF 纯文本头与数据、注释及应用扩展、透明度及 OBJ，{n} 张有效、{m} 张损坏、1 张多帧")


def images(expected, example, run, sample):
    def create(name, html, grid, stats):
        src=example(name,html)
        path=src.with_suffix(".xls")
        report=run(src,path,"--force")
        assert stats in report,report
        expected[path]=grid
        return path

    png=picture("PNG",(24,16),"red")
    jpg=picture("JPEG",(20,24),"green")
    gif=picture("GIF",(32,20),"blue")
    noise=picture("PNG",(72,72),"noise")
    pictures=create("pictures",
        "<table><caption>FAKE1</caption><tr><th>FAKE<th>IMG<th>IMG<tr><td>1<td>"+
        img(png,fold="\n")+img(jpg,"jpeg",fold="\r\n")+"<td>"+img(gif,"gif")+"<tr><td>2<td>"+img(noise)+
        "</table><table><caption>FAKE2</caption><tr><th>FAKE<th>IMG<tr><td>3<td>"+img(png)+"</table>",
        [("FAKE1",[["FAKE","IMG","IMG"],["1","",""],["2","",""]],[]),
         ("FAKE2",[["FAKE","IMG"],["3",""]],[])],
        "5 张图片已嵌入（4 份媒体），0 张图片未嵌入")
    unpack_art(pictures,[png,jpg,gif,noise])
    print("PASS PNG 每 76 字符 LF 折行、JPEG 每 76 字符 CRLF 折行，5 张嵌入、4 份媒体")
    data_uris(create)
    slashes,alts=attribute_slashes(create,png)
    c1,mapped=numeric_references(create,png)
    tall,positions=tall_pictures(create)
    high,edges=high_edges(create)
    merged=list(wide_pictures(create))
    scans,originals=jpeg_scans(create)
    codec_boundaries(create)
    media_structure(create)
    gif_controls(create)
    jpeg_matrix(example,run)
    wide=picture("PNG",(200,90),"orange")
    big=picture("PNG",(1184,400),"green")
    trans=picture("GIF",(32,20),"red",transparency=0)
    mixed=create("mixed",
        "<table><tr><td rowspan=2 colspan=2>"+img(wide)+"<td>FAKE"+img(trans,"gif")+
        "正文<tr><td>X<tr><td>"+img(big)+"</table>",
        [("Table1",[["","","FAKE正文"],["","","X"],[""]],["A1:B2"])],
        "3 张图片已嵌入（3 份媒体）")
    animated=picture("GIF",(12,12),"blue",save_all=True,append_images=[Image.new("RGB",(12,12),"red")])
    bad=bytearray(png)
    size=int.from_bytes(bad[33:37],"big")
    bad[41+size-1]^=1
    bad[41+size:45+size]=zlib.crc32(bad[37:41+size]).to_bytes(4,"big")
    invalid=[img(jpg[:-12]+jpg[-2:],"jpeg"),img(png[:-5]),img(jpg[:-2],"jpeg"),img(bytes(bad)),img(png,"jpeg"),
             img(gif[:-2],"gif"),'<img alt="FAKE" src="data:image/png;base64,AA@=">',
             img(animated,"gif"),img(png,"webp"),'<img alt="FAKE" src="example.png">',
             '<img alt="FAKE" src="https://example.invalid/FAKE.png">',
             img(b"x"*(2*1024*1024+1))]
    create("fallback","<table><tr><td>A"+"".join(invalid)+"B</table>",
           [("Table1",[["A"+"[图片: FAKE]"*len(invalid)+"B"]],[])],
           "12 张图片未嵌入（损坏 7，不支持 2，外部 2，超限 1）")
    create("limits","<table><tr><td>"+img(png)*9+"</table>",
           [("Table1",[["[图片: FAKE]"]],[])],
           "8 张图片已嵌入（1 份媒体），1 张图片未嵌入（损坏 0，不支持 0，外部 0，超限 1）")

    limit=2*1024*1024
    exact=img(sized_png(png,limit),fold="\r\n")
    extra=img(sized_png(png,limit+1),fold="\n")
    charset=exact.replace(";base64,", ";charset=utf-8;base64,")
    src=example("folded-limit","<table><tr><td>"+exact+extra+charset+"</table>")
    out=run(src,src.with_suffix(".xls"),"--force")
    assert "1 张图片已嵌入（1 份媒体），2 张图片未嵌入（损坏 0，不支持 1，外部 0，超限 1）" in out,out

    # Count limits, with tiny repeated pixels so this stays a small test.
    rows="<tr>"+("<td>"+img(png)*5)*10
    block="<table>"+rows*10+"</table>"
    src=example("image-count",block*2+"<table><tr><td>"+img(png)+"</table>")
    out=run(src,src.with_suffix(".xls"),"--force")
    assert "1000 张图片已嵌入（1 份媒体），1 张图片未嵌入" in out and "超限 1" in out
    print("PASS 8 图/格、500 图/表、1000 图/簿与 2 MiB 文件限额")
    def inspect():
        for path,descriptions in ((slashes,alts),(c1,mapped)):
            with ZipFile(path.with_suffix(".xlsx")) as z:
                drawing=ET.fromstring(z.read("xl/drawings/drawing1.xml"))
                assert [v.get("descr") for v in drawing.iterfind(".//{*}cNvPr")]==descriptions
        print("PASS C1 全部 32 个十进制与十六进制引用、字面字符、CDATA、表名、占位和对象说明")
        print("PASS 未加引号的 alt 和 src 末尾斜杠、占位、外部计数及 XLS 和 Calc 对象说明")
        check_export(tall,[positions],18)
        check_export(high,[edges],8)
        for path,items in merged:
            check_export(path,[items],len(items))
        check_export(scans,[[(0,0,4,28,20,24,originals[0]),(0,1,4,28,20,24,originals[1]),
                            (0,2,4,28,33,27,originals[2])]],3)
        check_export(pictures,[[(1,1,4,4,24,16,png),(1,1,32,4,20,24,jpg),(2,1,4,4,32,20,gif),
                                 (1,2,4,4,72,72,noise)],[(1,1,4,4,24,16,png)]],4)
        check_export(mixed,[[(0,0,4,4,200,90,wide),(2,0,4,28,32,20,trans),
                              (0,2,4,4,584,197,big)]],3)
        with ZipFile(sample.with_suffix(".xlsx")) as z:
            assert pixels(z.read("xl/media/image1.png"))==((1,1),bytes((255,0,0,255)))
    return inspect
