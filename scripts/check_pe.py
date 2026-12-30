"""Inspect imports and the actual PE resource tree before publishing."""
from pathlib import Path
import io
import re
import struct
import subprocess
import sys
import xml.etree.ElementTree as ET
from PIL import Image

exe = Path(sys.argv[1]) if len(sys.argv)>1 else Path("build/HtmlToXls.exe")
p = subprocess.check_output(["objdump", "-p", exe], text=True)
exe.with_name("objdump.txt").write_text(p)
if not re.search(r"file format pei-x86-64\b", p):
    raise SystemExit("PE 架构不是 x86-64")
if not re.search(r"^Subsystem\s+00000002\s+\(Windows GUI\)", p, re.M):
    raise SystemExit("PE 子系统不是 Windows GUI")
dlls = {x.upper() for x in re.findall(r"DLL Name:\s*(\S+)", p)}
system = {"KERNEL32.DLL", "USER32.DLL", "GDI32.DLL", "COMDLG32.DLL", "SHELL32.DLL"}
if dlls != system:
    raise SystemExit("DLL 检查失败 " + str(dlls ^ system))
for name in ("GetOpenFileNameW", "GetSaveFileNameW", "CreateThread", "DragQueryFileW",
             "CommandLineToArgvW", "MoveFileExW", "SetTimer", "WaitForSingleObject", "SetWindowPos"):
    if name not in p:
        raise SystemExit("缺少 Windows 接口 "+name)
if not __debug__:
    raise RuntimeError("PE verification requires assertions")
data = exe.read_bytes()
assert "HtmlToXls v1.1.2\0".encode("utf-16le") in data
pe = struct.unpack_from("<I",data,60)[0]
count = struct.unpack_from("<H",data,pe+6)[0]
table = pe+24+struct.unpack_from("<H",data,pe+20)[0]
rva, size = struct.unpack_from("<II",data,pe+24+112+16)
assert rva and size
for i in range(count):
    section=table+40*i
    if data[section:section+8].rstrip(b"\0")==b".rsrc":
        va, raw_size, ptr=struct.unpack_from("<III",data,section+12)
        assert va==rva and raw_size>=size
        res=data[ptr:ptr+size]
        break
else:
    raise SystemExit("缺少资源区")


def entries(at):
    named, ids=struct.unpack_from("<HH",res,at+12)
    assert not named and ids>0
    return dict(struct.unpack_from("<II",res,at+16+8*j) for j in range(ids))


def directory(ref):
    assert ref&0x80000000
    return entries(ref&0x7fffffff)


def payload(kind, ident):
    ref,=directory(directory(entries(0)[kind])[ident]).values()
    pos, length=struct.unpack_from("<II",res,ref)
    assert pos>=rva and length and pos+length<=rva+size
    return res[pos-rva:pos-rva+length]


group=payload(14,1)
assert struct.unpack_from("<HHH",group)==(0,1,5)
for j,n in enumerate((16,24,32,48,256)):
    width,height,_,_,planes,bits,length,ref=struct.unpack_from("<4BHHIH",group,6+j*14)
    icon=payload(3,ref)
    assert (width or 256,height or 256,planes,bits,length)==(n,n,1,32,len(icon))
    with Image.open(io.BytesIO(icon)) as im:
        im.load()
        assert im.size==(n,n) and im.mode=="RGBA"
v=payload(16,1)
assert struct.unpack_from("<6I",v,40)==(0xfeef04bd,0x10000,0x10001,0x20000,0x10001,0x20000)
for field,expected in (("FileVersion","1.1.2.0"), ("ProductVersion","1.1.2.0"),
                       ("OriginalFilename","HtmlToXls.exe")):
    key=(field+"\0").encode("utf-16le")
    offset=v.index(key)
    length=struct.unpack_from("<H",v,offset-4)[0]
    start=(offset+len(key)+3)&~3
    assert v[start:start+2*length].decode("utf-16le")==expected+"\0",field
app=ET.fromstring(payload(24,1))
assert app.find("{*}assemblyIdentity").get("version")=="1.1.2.0"
assert app.find(".//{*}dpiAwareness").text.startswith("PerMonitorV2")
assert any(a.get("name")=="Microsoft.Windows.Common-Controls" and a.get("version")=="6.0.0.0"
           for a in app.iterfind(".//{*}assemblyIdentity"))
print("PASS objdump: pei-x86-64, Windows GUI,", ", ".join(sorted(dlls)))
print("PASS PE 资源、v1.1.2 标题、文件/产品/清单版本 1.1.2.0、5 种图标、PerMonitorV2、Common Controls v6")
