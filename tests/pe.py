"""Independent checks of the finished PE and the resource directories."""
from pathlib import Path
from struct import unpack_from, pack_into
from xml.etree import ElementTree as ET
import sys


def check(data):
    def u16(p):
        return unpack_from("<H", data, p)[0]

    def u32(p):
        return unpack_from("<I", data, p)[0]

    def wide(s):
        return (s + "\0").encode("utf-16le")

    pe = u32(60)
    assert data[:2] == b"MZ" and data[pe:pe+4] == b"PE\0\0"
    assert u16(pe+4) == 0x8664
    opt = pe+24
    assert u16(opt) == 0x20B and u16(opt+68) == 2
    sections = opt + u16(pe+20)

    def offset(rva):
        for k in range(u16(pe+6)):
            p = sections + k*40
            delta = rva - u32(p+12)
            if 0 <= delta < u32(p+16):
                return u32(p+20) + delta
        raise AssertionError("invalid RVA")

    base = offset(u32(opt+128))

    def walk(p):
        count = u16(p+12) + u16(p+14)
        for i in range(count):
            key, ptr = unpack_from("<II", data, p+16+8*i)
            yield key, base+(ptr & 0x7fffffff)

    resources = {}
    for kind, table in walk(base):
        for key, langs in walk(table):
            for _, entry in walk(langs):
                start = offset(u32(entry))
                resources[kind, key] = (start, data[start:start+u32(entry+4)])
    root, value = resources[16, 1]
    assert value[6:].startswith(wide("VS_VERSION_INFO"))
    fixed = root + ((6+len(wide("VS_VERSION_INFO"))+3) & ~3)
    assert u32(fixed) == 0xfeef04bd
    for p in (fixed+8, fixed+16):
        assert (u16(p+2), u16(p), u16(p+6), u16(p+4)) == (2, 0, 16, 0)
    for field in ["FileVersion", "ProductVersion"]:
        idx = value.index(wide(field)) + len(wide(field))
        assert value[(idx+3) & ~3:].startswith(wide("2.0.16.0"))
    title = "HtmlToXls v2.0.16"
    assert title.encode() in data[:base]  # Go window title outside the resources
    assert wide(title) in value
    manifest = ET.fromstring(resources[24, 1][1])
    assert manifest.find("{*}assemblyIdentity").get("version") == "2.0.16.0"
    assert manifest.find("{*}description").text == title
    assert manifest.find(".//{*}dpiAwareness").text == "PerMonitorV2"
    assert "Microsoft.Windows.Common-Controls" in resources[24, 1][1].decode()
    group = resources[14, 1][1]
    count = unpack_from("<H", group, 4)[0]
    assert count >= 6
    for i in range(count):
        size, icon_id = unpack_from("<IH", group, 6+14*i+8)
        icon = resources[3, icon_id][1]
        assert len(icon) == size and icon.startswith(b"\x89PNG")
    return fixed


exe = bytearray(Path(sys.argv[1]).read_bytes())
pos = check(exe)
for i in range(8):
    copy = exe.copy()
    pack_into("<H", copy, pos+8+2*i, 123)
    try:
        check(copy)
    except AssertionError:
        continue
    raise AssertionError(f"version word {i} not validated")
print("PE32+ AMD64 GUI, file/product 2.0.16.0, version mutations 8/8 rejected, icons, PerMonitorV2 OK")
