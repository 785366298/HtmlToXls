"""Pack the same Win32 .res for Zig and offline LLD, without a Windows SDK."""
from io import BytesIO
from pathlib import Path
from struct import pack
import xml.etree.ElementTree as ET
from PIL import Image, ImageDraw


def align(data):
    return data + bytes(-len(data) % 4)


def wide(value):
    return (value+"\0").encode("utf-16le")


def block(key, value=b"", children=(), text=True):
    prefix = align(bytes(6)+wide(key))
    data = prefix+value
    for child in children:
        data = align(data)+child
    return pack("<HHH",len(data),len(value)//(2 if text else 1),int(text))+data[6:]


def version(manifest):
    value = ET.fromstring(manifest).find("{*}assemblyIdentity").get("version")
    numbers = tuple(map(int,value.split(".")))
    if len(numbers)!=4 or any(n<0 or n>65535 for n in numbers):
        raise ValueError("应用清单版本必须包含四个 16 位无符号整数")
    major,minor,patch,revision = numbers
    ms,ls = (major<<16)|minor, (patch<<16)|revision
    text = ".".join(map(str,numbers))
    fixed = pack("<13I",0xfeef04bd,0x10000,ms,ls,ms,ls,0x3f,0,0x40004,1,0,0,0)
    fields = dict(FileDescription="HTML 表格转 Excel 工作簿", FileVersion=text,
                  InternalName="HtmlToXls", OriginalFilename="HtmlToXls.exe",
                  ProductName="HtmlToXls", ProductVersion=text)
    table = block("080404B0",children=[block(k,wide(v)) for k,v in fields.items()])
    lang = block("Translation",pack("<HH",0x804,1200),text=False)
    return block("VS_VERSION_INFO",fixed,[block("StringFileInfo",children=[table]),
                                         block("VarFileInfo",children=[lang])],False)


def resource(kind, ident, data):
    return pack("<IIHHHHIHHII",len(data),32,0xffff,kind,0xffff,ident,0,
                0x1030 if kind else 0,0x804 if kind==16 else 0,0,0)+align(data)


def icons():
    # A folded sheet with a white grid and a teal header. Draw once at 4x.
    sheet = Image.new("RGBA",(1024,1024))
    pen = ImageDraw.Draw(sheet)
    pen.rounded_rectangle((32,32,991,991),radius=192,fill="#173E78")
    pen.polygon([(208,160),(640,160),(816,336),(816,864),(208,864)],fill="white")
    pen.polygon([(640,160),(816,336),(640,336)],fill="#7ADBCB")
    pen.rectangle((288,384,735,495),fill="#00866E")
    for y in (544,688):
        for left,right in ((288,431),(480,735)):
            pen.rectangle((left,y,right,y+95),fill="#245490")
    sizes = (16,24,32,48,256)
    directory = pack("<HHH",0,1,len(sizes))
    images = b""
    for i,size in enumerate(sizes,1):
        f = BytesIO()
        sheet.resize((size,size),Image.Resampling.LANCZOS).save(f,"PNG")
        data = f.getvalue()
        images += resource(3,i,data)
        directory += pack("<4BHHIH",size%256,size%256,0,0,1,32,len(data),i)
    return images+resource(14,1,directory)


def generate():
    manifest = Path("HtmlToXls.manifest").read_bytes()
    data = resource(0,0,b"")+icons()+resource(16,1,version(manifest))
    data += resource(24,1,manifest)
    Path("build/html2xls.res").write_bytes(data)


if __name__=="__main__":
    generate()
