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
    for sheet in sheets:
        sheet_records = list(records(stream, sheet))
        assert sheet_records[0][0] == 0x809 and u16(sheet_records[0][1], 2) == 0x10
        window = next(v for k, v in sheet_records if k == 0x23e)
        pane = next(v for k, v in sheet_records if k == 0x41)
        assert u16(window, 0) & 8 and struct.unpack_from("<4HB", pane) == (0, 1, 1, 0, 2)
        widths = [u16(v, 4) // 256 for k, v in sheet_records if k == 0x7d]
        assert all(8 <= w <= 64 for w in widths)
        if path.stem == "synthetic":
            assert widths[4] == 38 and widths[5] == 24
            assert sum(k == 0x201 for k, _ in sheet_records) == 3
            for k, v in sheet_records:
                if k in (0xfd, 0x201):
                    xf = styles[u16(v, 4)]
                    assert u16(xf, 2) == 49
                    assert fonts[u16(xf, 0)] == (700 if u16(v, 0) == 0 else 400)


def check_stress(path, expected):
    stream = workbook(path)
    assert len(stream) > 109*128*512  # must use extension DIFAT
    globals_ = list(records(stream))
    sheet, = [u32(v, 0) for k, v in globals_ if k == 0x85]
    parts = iter(v for k, v in globals_ if k in (0xfc, 0x3c))
    part = next(parts)
    total, unique = struct.unpack_from("<II", part)
    assert total == 200000 and unique == 5000
    strings = []
    pos = 8
    for _ in range(unique):
        if pos == len(part):
            part, pos = next(parts), 0
        n, flag = struct.unpack_from("<HB", part, pos)
        assert n == 1000 and flag == 1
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
    assert strings == expected and pos == len(part) and next(parts, None) is None
    count = 0
    for code, val in records(stream, sheet):
        if code == 0x200:
            assert u32(val, 4) == 10000 and u16(val, 10) == 20
        if code == 0xfd:
            row, col, _, idx = struct.unpack("<HHHI", val)
            assert (row, col) == divmod(count, 20) and idx == count % unique
            count += 1
    assert count == total


def calc(files):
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
            path.with_suffix(".xlsx").unlink(missing_ok=True)
        version = subprocess.check_output(["soffice", "--version"], env=env, text=True)
        print(version.strip())
        cmd = ["soffice", "-env:UserInstallation="+Path(profile).as_uri(), "--headless",
               "--norestore", "--convert-to", "xlsx", "--outdir", BUILD, *files]
        p = subprocess.run(cmd, env=env, capture_output=True, timeout=120, text=True)
        assert p.returncode == 0 and all(f.with_suffix(".xlsx").is_file() for f in files), (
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
    checked = 0
    with ZipFile(path.with_suffix(".xlsx")) as z:
        def xml(name):
            return ET.fromstring(z.read("xl/"+name+".xml"))
        sheets = xml("workbook").find(NS+"sheets")
        assert [s.get("name") for s in sheets] == [s[0] for s in expected]
        shared = [string(x) for x in xml("sharedStrings")] if "xl/sharedStrings.xml" in z.namelist() else []
        for i, (name, grid, merges) in enumerate(expected, start=1):
            page = xml("worksheets/sheet"+str(i))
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
    print(f"PASS Calc 读回 {path.name}，{len(expected)} 张表，逐格一致 {checked}/{checked}")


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
