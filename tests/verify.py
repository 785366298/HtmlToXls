"""Read back real Calc exports and independently check CFB/BIFF8 structures."""
import os
from pathlib import Path
import socket
import struct
import subprocess
import tempfile
import xml.etree.ElementTree as ET
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / "build"
MAGIC = bytes.fromhex("D0 CF 11 E0 A1 B1 1A E1")
# L10/L11. Expected text, COLINFO width and wrap flag on either side of the cap.
PERCENT_CASES = [("FAKE-"+"%20"*15+"-END",69,False)] + [
    ("FAKE-"+"%"*n+"-END",width,wrap) for n,width,wrap in
    ((30,63,False),(32,66,False),(35,71,False),(40,79,False),
     (41,80,True),(45,80,True),(46,80,True))]
WIDTH_CASES = {
    "percent-width": PERCENT_CASES,
    "ampersand-width": [("FAKE-"+"&"*n+"-END",width,wrap) for n,width,wrap in
                        ((40,63,False),(53,79,False),(54,80,False),(55,80,True),(65,80,True))],
}


def u16(buf, offset):
    return struct.unpack_from("<H", buf, offset)[0]


def u32(buf, offset):
    return struct.unpack_from("<I", buf, offset)[0]


def workbook(path):
    data = path.read_bytes()
    assert data[:8] == MAGIC and len(data) % 512 == 0
    assert u16(data, 26) == 3 and u16(data, 30) == 9

    def sector(i):
        assert i < len(data) // 512 - 1
        return data[(i+1)*512:(i+2)*512]

    fat_ids = list(struct.unpack_from("<109I", data, 76))
    difat = u32(data, 68)
    for _ in range(u32(data, 72)):
        entries = struct.unpack("<128I", sector(difat))
        fat_ids.extend(entries[:-1])
        difat = entries[-1]
    assert difat == 0xfffffffe
    fat_ids = [i for i in fat_ids if i != 0xffffffff]
    assert len(fat_ids) == u32(data, 44)
    fat = [v for i in fat_ids for v in struct.unpack("<128I", sector(i))]
    assert all(fat[i] == 0xfffffffd for i in fat_ids)

    def chain(i):
        visited = set()
        while i != 0xfffffffe:
            assert i not in visited
            visited.add(i)
            yield sector(i)
            i = fat[i]

    directory = b"".join(chain(u32(data, 48)))
    assert directory[66] == 5
    item = directory[128:256]
    assert item[:u16(item, 64)-2].decode("utf-16le") == "Workbook" and item[66] == 2
    length = u32(item, 120)
    stream = b"".join(chain(u32(item, 116)))
    assert 4096 <= length <= len(stream) < length + 512
    assert stream[:8] == bytes.fromhex("09 08 10 00 00 06 05 00")
    return stream[:length]


def records(stream, start=0):
    while True:
        code, length = struct.unpack_from("<HH", stream, start)
        start += 4
        assert length <= 8224 and start + length <= len(stream)
        yield code, stream[start:start+length]
        if code == 10:
            break
        start += length


def check_format(path):
    stream = workbook(path)
    global_records = list(records(stream))
    sheets = [u32(v, 0) for k, v in global_records if k == 0x85]
    fonts = [u16(v, 6) for k, v in global_records if k == 0x31]
    styles = [v for k, v in global_records if k == 0xe0]
    assert sheets
    for index,sheet in enumerate(sheets):
        sheet_records = list(records(stream, sheet))
        assert sheet_records[0][0] == 0x809 and u16(sheet_records[0][1], 2) == 0x10
        window = next(v for k, v in sheet_records if k == 0x23e)
        pane = next(v for k, v in sheet_records if k == 0x41)
        assert u16(window, 0) & 8 and struct.unpack_from("<4HB", pane) == (0, 1, 1, 0, 2)
        widths = [u16(v, 4) // 256 for k, v in sheet_records if k == 0x7d]
        assert all(8 <= w <= 80 or w==4 for w in widths)
        assert u16(next(v for k,v in sheet_records if k==0x225),2)==360
        setup=next(v for k,v in sheet_records if k==0xa1)
        assert len(setup)==34 and u16(setup,6)==1 and u16(setup,8)==0
        assert u16(next(v for k,v in sheet_records if k==0x81),0)&256
        assert all(not (u16(x,4)&12) and u16(x,2)==0 for x in styles[16:])
        assert not u32(styles[16],10) and all(u16(x,10)==0x1111 for x in styles[17:])
        assert not any(k in (6,0x203,0x27e,0xbd) for k,_ in sheet_records)
        heights = [u16(v,6) for k,v in sheet_records if k==0x208]
        if path.stem=="long":
            assert widths[:4]==[80]*4 and heights[0]>360
            assert all(styles[u16(v,4)][6]&8 for k,v in sheet_records if k==0xfd and u16(v,2)<4)
        if path.stem=="empty":
            assert widths==[4] and heights==[360]
        if path.stem=="empty-merges":
            assert widths==[8,4,4,4,4,8,8,8,8],widths
        if path.stem in ("display","head"):
            assert widths[0]>=32 and heights[0]==480
        if path.stem in WIDTH_CASES:
            _,width,wrap=WIDTH_CASES[path.stem][index]
            cell=next(v for k,v in sheet_records if k==0xfd and u16(v,2)==0)
            assert widths[0]==width and heights==[720 if wrap else 360]
            assert bool(styles[u16(cell,4)][6]&8)==wrap
        if path.stem == "synthetic":
            assert widths[4]>=38 and widths[5]>=24 and widths[9]>=29
            assert heights==[480,360,360] and not u16(setup,10)&2
            assert sum(k in (0x201,0xfd) for k,_ in sheet_records)==36
            assert any(k==0x18 and v[15]==7 for k,v in global_records)
            assert sum(k == 0x201 for k, _ in sheet_records) == 4
            for k, v in sheet_records:
                if k in (0xfd, 0x201):
                    xf = styles[u16(v, 4)]
                    header=u16(v,0)==0
                    assert xf[6]==(0x12 if header else 0x11)
                    assert (u32(xf,14)>>26)==int(header)
                    assert fonts[u16(xf, 0)] == (700 if u16(v, 0) == 0 else 400)


def sst(globals_):
    start=next(i for i,(k,_) in enumerate(globals_) if k==0xfc)
    stop=start+1
    while stop<len(globals_) and globals_[stop][0]==0x3c:
        stop+=1
    parts=iter(v for _,v in globals_[start:stop])
    part = next(parts)
    total, unique = struct.unpack_from("<II", part)
    strings = []
    pos = 8
    for _ in range(unique):
        if pos == len(part):
            part, pos = next(parts), 0
        n, flag = struct.unpack_from("<HB", part, pos)
        assert 0<n<=32767 and flag == 1
        pos += 3
        raw = bytearray()
        while len(raw) < n*2:
            if pos == len(part):
                part, pos = next(parts), 1
                assert part[0] == 1
            take = min(n*2-len(raw), len(part)-pos)
            assert take > 0 and take % 2 == 0
            raw += part[pos:pos+take]
            pos += take
        strings.append(raw.decode("utf-16le"))
    assert pos==len(part) and next(parts,None) is None
    return total,strings


def compare_native(path, expected):
    stream=workbook(path)
    g=list(records(stream))
    total,strings=sst(g)
    sheets=[d for k,d in g if k==0x85]
    assert len(sheets)==len(expected)
    seen=0
    for sheet,(name,grid,merges) in zip(sheets,expected):
        assert sheet[8:].decode("utf-16le")==name
        cells={}
        refs=set()
        for k,d in records(stream,u32(sheet,0)):
            if k==0x200:
                assert (u32(d,4),u16(d,10))==(len(grid),max(map(len,grid))), (path.name,name)
            if k in (0xfd,0x201):
                r,c=struct.unpack_from("<HH",d)
                assert (r,c) not in cells
                cells[r,c]=strings[u32(d,6)] if k==0xfd else ""
                seen+=k==0xfd
            if k==0xe5:
                for j in range(u16(d,0)):
                    r1,r2,c1,c2=struct.unpack_from("<4H",d,2+8*j)
                    refs.add(f"{column(c1+1)}{r1+1}:{column(c2+1)}{r2+1}")
        assert refs==set(merges)
        for r,row in enumerate(grid):
            for c,val in enumerate(row):
                if path.stem=="synthetic":
                    assert (r,c) in cells
                assert cells.pop((r,c),"")==val,(path.name,name,r,c)
        assert not any(cells.values())
    assert seen==total


def check_stress(path, expected):
    stream = workbook(path)
    assert len(stream) > 109*128*512  # must use extension DIFAT
    globals_ = list(records(stream))
    sheet, = [u32(v, 0) for k, v in globals_ if k == 0x85]
    total,strings=sst(globals_)
    unique=len(strings)
    assert total==200000 and unique==5000 and strings==expected
    count = 0
    for code, val in records(stream, sheet):
        if code == 0x200:
            assert u32(val, 4) == 10000 and u16(val, 10) == 20
        if code == 0xfd:
            row, col, _, idx = struct.unpack("<HHHI", val)
            assert (row, col) == divmod(count, 20) and idx == count % unique
            count += 1
    assert count == total


def calc(files, fmt="xlsx"):
    env = dict(os.environ, HOME=str(BUILD), TMPDIR=str(BUILD),
               XDG_CACHE_HOME=str(BUILD/"cache"), XDG_CONFIG_HOME=str(BUILD/"config"),
               SAL_USE_VCLPLUGIN="svp")
    with tempfile.TemporaryDirectory(dir=BUILD) as profile:
        # Normal Linux runs use unmodified soffice. In a bind-restricted runner,
        # only the private single-instance listener needs an unnamed pipe.
        try:
            with socket.socket(socket.AF_UNIX) as probe:
                probe.bind(str(Path(profile)/"lo.sock"))
        except PermissionError:
            lib = BUILD/"lo_local.so"
            subprocess.run(["gcc", "-Wall", "-Wextra", "-Werror", "-O2", "-fPIC",
                            "-shared", ROOT/"tests/lo_local.c", "-ldl", "-o", lib], check=True)
            env["LD_PRELOAD"] = str(lib)
            print("LibreOffice: 本地 bind 受限，仅单实例监听使用匿名管道")
        for path in files:
            path.with_suffix("."+fmt).unlink(missing_ok=True)
        version = subprocess.check_output(["soffice", "--version"], env=env, text=True)
        print(version.strip())
        cmd = ["soffice", "-env:UserInstallation="+Path(profile).as_uri(), "--headless",
               "--norestore", "--convert-to", fmt, "--outdir", BUILD, *files]
        p = subprocess.run(cmd, env=env, capture_output=True, timeout=120, text=True)
        assert p.returncode == 0 and all(f.with_suffix("."+fmt).is_file() for f in files), (
            p.returncode, p.stderr, p.stdout)
        assert "repair" not in (p.stdout+p.stderr).lower() and "error:" not in p.stderr.lower()


NS = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"


def string(node):
    return "".join(t.text or "" for t in node.iter(NS+"t"))


def column(n):
    name = ""
    while n:
        n, digit = divmod(n-1, 26)
        name = chr(65+digit) + name
    return name


def compare(path, expected):
    compare_native(path,expected)
    checked = 0
    with ZipFile(path.with_suffix(".xlsx")) as z:
        def xml(name):
            return ET.fromstring(z.read("xl/"+name+".xml"))
        sheets = xml("workbook").find(NS+"sheets")
        assert [s.get("name") for s in sheets] == [s[0] for s in expected]
        shared = [string(x) for x in xml("sharedStrings")] if "xl/sharedStrings.xml" in z.namelist() else []
        for i, (name, grid, merges) in enumerate(expected, start=1):
            page = xml("worksheets/sheet"+str(i))
            if path.stem=="empty-merges":
                widths={j:round(float(col.get("width"))) for col in page.iter(NS+"col")
                        for j in range(int(col.get("min")),int(col.get("max"))+1) if j<=9}
                assert [widths[j] for j in range(1,10)]==[8,4,4,4,4,8,8,8,8]
            assert {item.get("ref") for item in page.iter(NS+"mergeCell")} == set(merges)
            actual = {}
            for cell in page.iter(NS+"c"):
                assert cell.find(NS+"f") is None
                val = cell.findtext(NS+"v")
                if val is not None:
                    assert cell.get("t") == "s", (name, cell.get("r"), "non-string")
                    actual[cell.get("r")] = shared[int(val)]
                elif cell.get("t") == "inlineStr":
                    actual[cell.get("r")] = string(cell)
            for r, row in enumerate(grid, 1):
                for c, wanted in enumerate(row, 1):
                    ref = column(c)+str(r)
                    got = actual.pop(ref, "")
                    assert got == wanted, (path.name, name, ref, len(got), len(wanted))
                    checked += 1
            assert not actual, (name, "unexpected extra cells")
    print(f"PASS XLS 与 Calc 读回 {path.name}，{len(expected)} 张表，逐格一致 {checked}/{checked}")


def compare_stress(path, expected):
    # Stream the 200,000 exported cells without building a second large tree.
    count = 0
    with ZipFile(path.with_suffix(".xlsx")) as z:
        shared = [string(x) for x in ET.fromstring(z.read("xl/sharedStrings.xml"))]
        with z.open("xl/worksheets/sheet1.xml") as source:
            for _, c in ET.iterparse(source):
                if c.tag == NS+"c":
                    row, col = divmod(count, 20)
                    assert c.get("r") == column(col+1)+str(row+1)
                    assert c.get("t") == "s" and c.find(NS+"f") is None
                    assert shared[int(c.findtext(NS+"v"))] == expected[count % len(expected)]
                    count += 1
                    c.clear()
                elif c.tag == NS+"row":
                    c.clear()
    assert count == 200000
    print("PASS Calc 压力文件读回，逐格一致 200000/200000")


def layout_checks():
    with ZipFile(BUILD/"mixed.xlsx") as z:
        page=ET.fromstring(z.read("xl/worksheets/sheet1.xml"))
        styles=ET.fromstring(z.read("xl/styles.xml"))
        xf=styles.find(NS+"cellXfs")[int(page.find(f".//{NS}c[@r='A1']").get("s"))]
        border=styles.find(NS+"borders")[int(xf.get("borderId"))]
        assert all(border.find(NS+side).get("style")=="thin" for side in ("left","right","top","bottom"))
    with ZipFile(BUILD/"synthetic.xlsx") as z:
        page = ET.fromstring(z.read("xl/worksheets/sheet1.xml"))
        wb = ET.fromstring(z.read("xl/workbook.xml"))
        assert next(wb.iter(NS+"definedName")).text.endswith("!$1:$1")
        assert next(page.iter(NS+"pageSetUpPr")).get("fitToPage")=="true"
        setup = page.find(NS+"pageSetup")
        assert [setup.get(k) for k in ("orientation","fitToWidth","fitToHeight")]==["landscape","1","0"]
        styles = ET.fromstring(z.read("xl/styles.xml"))
        for ref in ("A1","A2"):
            cell=page.find(f".//{NS}c[@r='{ref}']")
            xf=styles.find(NS+"cellXfs")[int(cell.get("s"))]
            align=xf.find(NS+"alignment")
            assert align.get("horizontal")==("center" if ref=="A1" else "left")
            assert align.get("vertical")=="center"
            border=styles.find(NS+"borders")[int(xf.get("borderId"))]
            for side in ("left","right","top","bottom"):
                edge=border.find(NS+side)
                assert edge.get("style")=="thin" and edge[0].get("rgb")=="FFC0C0C0"
            if ref=="A1":
                font=styles.find(NS+"fonts")[int(xf.get("fontId"))]
                assert font.find(NS+"b") is not None and font.find(NS+"color").get("rgb")=="FFFFFFFF"
                fill=styles.find(NS+"fills")[int(xf.get("fillId"))]
                assert fill[0].get("patternType")=="solid" and fill[0][0].get("rgb")=="FF000080"
    targets = {"display":["FAKEWWWWMMMM88WW","FAKEWM@example.com","FAKEWWWWWWWWWWWW"],
               "head":["FAKEWWWWWWWWWWWW"]*2,
               "synthetic":["FAKESECRETEXAMPLE000","FAKESECRETEXAMPLE111"]}
    for name,cases in WIDTH_CASES.items():
        targets[name]=[v for v,_,_ in cases]
    calc([BUILD/(name+".xls") for name in targets],"pdf")
    for name, wanted in targets.items():
        text=subprocess.check_output(["pdftotext","-layout",BUILD/(name+".pdf"),"-"],text=True)
        if name in WIDTH_CASES:
            for page,val in zip(text.rstrip().split("\f"),wanted,strict=True):
                assert page.count("NEXT")==1 and "".join(page.replace("NEXT","").split())==val,(val,page)
            print(f"PASS {name} Calc PDF 相邻 NEXT，{len(wanted)} 组宽度上限前后末尾 -END 完整")
            continue
        for val in wanted:
            assert text.count(val)>=wanted.count(val),(name,val,text)
    print("PASS 表头样式、边框、打印标题、横向一页宽，Calc PDF 相邻非空列 display/head/synthetic 末位完整")
