"""Build one AMD64 COFF .rsrc object for the Go internal linker, offline."""
from io import BytesIO
from pathlib import Path
from struct import pack, pack_into

from PIL import Image, ImageDraw

ROOT = Path("cmd/desktop")
VERSION = "2.0.20.0"


def pad(data):
    return data + bytes(-len(data) % 4)


def wide(text):
    return (text + "\0").encode("utf-16le")


def block(key, value=b"", children=()):
    string = isinstance(value, str)
    if string:
        value = wide(value)
    data = pad(bytes(6) + wide(key)) + value
    for child in children:
        data = pad(data) + child
    return pack("<HHH", len(data), len(value) // (2 if string else 1),
                int(string or not value)) + data[6:]


def version():
    major, minor, patch, revision = map(int, VERSION.split("."))
    ms, ls = (major << 16) | minor, (patch << 16) | revision
    info = pack("<13I", 0xFEEF04BD, 0x10000, ms, ls, ms, ls,
                63, 0, 0x40004, 1, 0, 0, 0)
    fields = dict(FileDescription="HtmlToXls v"+VERSION.rsplit(".", 1)[0], FileVersion=VERSION,
                  InternalName="HtmlToXls", OriginalFilename="HtmlToXls.exe",
                  ProductName="HtmlToXls", ProductVersion=VERSION)
    table = block("080404B0", children=[block(k, v) for k, v in fields.items()])
    translation = block("Translation", pack("<HH", 0x804, 1200))
    return block("VS_VERSION_INFO", info, [
        block("StringFileInfo", children=[table]),
        block("VarFileInfo", children=[translation])])


def icons():
    # Folded document with a spreadsheet grid, drawn at 4x resolution.
    image = Image.new("RGBA", (1024, 1024))
    d = ImageDraw.Draw(image)
    d.rounded_rectangle((28, 28, 996, 996), 226, "#163F88")
    d.rounded_rectangle((234, 150, 786, 872), 60, "white")
    d.polygon([(575, 145), (799, 145), (799, 369)], "#163F88")
    d.polygon([(574, 150), (786, 362), (574, 362)], "#9FBFF5")
    d.rounded_rectangle((305, 425, 715, 790), 26, "#088168")
    for x in (438, 576):
        d.line((x, 425, x, 790), "white", 23)
    for y in (540, 669):
        d.line((305, y, 715, y), "white", 23)
    images = {}
    sizes = [16, 20, 24, 32, 40, 48, 64, 128, 256]
    group = pack("<HHH", 0, 1, len(sizes))
    for key, size in enumerate(sizes, 1):
        f = BytesIO()
        image.resize((size, size), Image.Resampling.LANCZOS).save(f, "PNG")
        images[key] = f.getvalue()
        group += pack("<BBBBHHIH", size % 256, size % 256, 0, 0,
                      1, 32, len(images[key]), key)
    return images, group


def coff(resources):
    data = bytearray()
    relocations = []

    def allocate(size):
        offset = len(data)
        data.extend(bytes(size))
        return offset

    def directory(entries):
        offset = allocate(16 + 8 * len(entries))
        pack_into("<H", data, offset + 14, len(entries))
        for i, (key, value) in enumerate(sorted(entries.items())):
            if isinstance(value, dict):
                dest = 0x80000000 | directory(value)
            else:
                dest = allocate(16)
                pack_into("<II", data, dest, len(data), len(value))
                data.extend(pad(value))
                relocations.append(pack("<IIH", dest, 0, 3))
            pack_into("<II", data, offset + 16 + 8*i, key, dest)
        return offset

    directory({t: {i: {0x804: b} for i, b in items.items()}
               for t, items in resources.items()})
    reloc = b"".join(relocations)
    start = 60 + len(data)
    header = pack("<HHIIIHH", 0x8664, 1, 0, start + len(reloc), 1, 0, 0)
    section = pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(data), 60,
                   start, 0, len(relocations), 0, 0x40300040)
    symbol = pack("<8sIhHBBI", b".rsrc", 0, 1, 0, 3, 0, 4)
    return header + section + data + reloc + symbol


if __name__ == "__main__":
    images, group = icons()
    obj = coff({3: images, 14: {1: group}, 16: {1: version()},
                24: {1: (ROOT / "app.manifest").read_bytes()}})
    (ROOT / "resources_windows_amd64.syso").write_bytes(obj)
