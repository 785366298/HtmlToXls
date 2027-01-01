"""End-to-end checks using independent CFB/BIFF reads and Calc export."""
import base64
import io
import os
import posixpath
import re
import resource
import signal
import sys
import struct
import subprocess
import tempfile
from html import escape
from pathlib import Path
from xml.etree import ElementTree as ET
from zipfile import ZipFile

from PIL import Image, ImageChops

sys.path.insert(0, str(Path("tests").resolve()))
from calc_export import export

BUILD = Path("build")
READ = BUILD / "readback"
READ.mkdir(exist_ok=True)
CLI = BUILD / "html2xls_cli"
SAMPLE = Path("samples/synthetic.html")


def convert(name, source=None, report=None):
    if source is None:
        path = SAMPLE
    else:
        path = BUILD / (name + ".html")
        path.write_text(source, encoding="utf-8")
    dest = BUILD / (name + ".xls")
    result = subprocess.run([CLI, path, dest, "--force"], capture_output=True,
                            text=True, timeout=90)
    assert result.returncode == 0, (name, result.stdout)
    if report is not None:
        actual = [int(v) for v in re.findall(r"\d+", result.stdout)]
        assert actual == report, (name, actual, report)
    return dest


def records(path):
    raw = path.read_bytes()
    assert raw[:8] == bytes.fromhex("D0CF11E0A1B11AE1")
    assert struct.unpack_from("<H", raw, 30)[0] == 9

    def sector(s):
        return raw[(s+1)*512:(s+2)*512]

    nf, directory = struct.unpack_from("<II", raw, 44)
    ids = list(struct.unpack_from("<109I", raw, 76))
    nxt, count = struct.unpack_from("<II", raw, 68)
    for _ in range(count):
        group = struct.unpack("<128I", sector(nxt))
        ids.extend(group[:-1])
        nxt = group[-1]
    assert len(ids) >= nf
    fat = []
    for k in ids[:nf]:
        fat.extend(struct.unpack("<128I", sector(k)))
    entry = sector(directory)[128:256]
    assert entry[:16].decode("utf-16le") == "Workbook"
    k, size = struct.unpack_from("<IQ", entry, 116)
    stream = bytearray()
    while k != 0xfffffffe:
        assert len(stream) < size
        stream += sector(k)
        k = fat[k]
    assert size <= len(stream) < size+512
    pos, eof, sheets = 0, 0, 0
    while pos+4 <= size:
        tag, length = struct.unpack_from("<HH", stream, pos)
        assert length <= 8224 and pos+4+length <= size
        data = stream[pos+4:pos+4+length]
        if tag == 0x85:
            off = struct.unpack_from("<I", data)[0]
            assert stream[off:off+2] == b"\x09\x08"
            sheets += 1
        if tag == 0xe0:
            assert struct.unpack_from("<H", data, 2)[0] == 0
            assert data[4] & 8 == 0
        assert tag not in (6, 0x203, 0x204)
        yield tag, data
        pos += length+4
        if tag == 10:
            eof += 1
            if eof == sheets+1:
                return
    raise AssertionError("missing EOF")


def check_biff(path, n, pics, media):
    rows = list(records(path))
    tags = [t for t, _ in rows]
    assert tags.count(0x85) == n == tags.count(0x41)
    assert tags.count(0x5d) == pics == tags.count(0xec)
    assert all(b[0] & 8 for t, b in rows if t == 0x23e)
    assert tags.count(0xfc) == 1
    if pics:
        idx = tags.index(0xeb)
        payload = bytearray(rows[idx][1])
        while rows[idx+1][0] == 60:
            idx += 1
            payload += rows[idx][1]
        assert struct.unpack_from("<I", payload, 4)[0] == len(payload)-8
        store = 16 + struct.unpack_from("<I", payload, 12)[0]
        assert struct.unpack_from("<H", payload, store)[0] >> 4 == media
        return payload


def check_redirects():
    # The workbook fits. Only the redirected log reaches the file size cap.
    limit = 65536

    def cap():
        signal.signal(signal.SIGXFSZ, signal.SIG_IGN)
        resource.setrlimit(resource.RLIMIT_FSIZE, (limit, limit))

    with tempfile.TemporaryDirectory(dir=BUILD, prefix="notify-") as temp:
        src = Path(temp) / "FAKE.html"
        src.write_text('<table><tr><td>前<img alt="FAKE" src="data:image/png;base64,AAAA">后<td>NEXT</table>',
                       encoding="utf-8")
        for name, room in [("control", limit), ("full", 0), ("short", 8)]:
            log, dest = src.with_name(name+".txt"), src.with_name(name+".xls")
            log.write_bytes(b" " * (limit-room))
            with log.open("ab") as stream:
                result = subprocess.run([CLI, src, dest], preexec_fn=cap, timeout=15,
                                        stdout=stream, stderr=subprocess.PIPE)
            message = log.read_bytes()[limit-room:]
            if name == "control":
                assert result.returncode == 0 and not result.stderr
                assert "未嵌入 1" in message.decode() and "损坏 1" in message.decode()
                check_biff(dest, 1, 0, 0)
                original, summary = dest.read_bytes(), message
            else:
                assert result.returncode == 1 and message == summary[:room], name
                assert "工作簿已生成" in result.stderr.decode() and result.stderr.endswith(summary)
                assert dest.read_bytes() == original and not list(Path(temp).glob(".htmltoxls-*"))
        read_fd, write_fd = os.pipe()
        os.close(read_fd)
        dest = src.with_name("pipe.xls")
        with os.fdopen(write_fd, "wb") as closed_pipe:
            result = subprocess.run([CLI, src, dest], timeout=15, stdout=closed_pipe, stderr=subprocess.PIPE)
        assert result.returncode == 1 and result.stderr.endswith(summary) and dest.read_bytes() == original
    print("CLI: 0/8-byte stdout failures and closed pipe returned 1, full counts on stderr, identical workbooks")


check_redirects()


def calc(files, fmt, *, output=None, timeout=100):
    return export(files, fmt, READ if output is None else output, timeout=timeout)


def check_calc_retry(source):
    with tempfile.TemporaryDirectory(dir=BUILD, prefix="retry-") as temp:
        output = Path(temp)
        pdf = output / (source.stem+".pdf")
        lock = output / (".~lock."+pdf.name+"#")
        marker = b",FAKE,EXAMPLE,01.01.2026 12:00,;"
        lock.write_bytes(marker)
        pdf.write_bytes(b"previous")
        try:
            calc([source], "pdf", output=output, timeout=0)
        except subprocess.TimeoutExpired:
            assert pdf.read_bytes() == b"previous" and lock.read_bytes() == marker
        else:
            raise AssertionError("expected an interrupted Calc export")
        calc([source], "pdf", output=output)
        assert pdf.read_bytes().startswith(b"%PDF-") and lock.read_bytes() == marker
        assert len(pdf_pages(pdf)) == 1
    print("Calc retry: timeout preserved previous output, fresh PDF despite existing lock")


def pdf_pages(pdf):
    data = subprocess.check_output(["pdftotext", "-bbox", pdf, "-"], timeout=30)
    return ET.fromstring(data).findall(".//{*}page")


def page_text(page):
    # Fallback fonts can reorder text in pdftotext's plain output. Estimate
    # each baseline from its box, then read left to right within each line.
    words = page.findall(".//{*}word")
    neighbor, = [float(w.get("xMin")) for w in words if w.text == "NEXT"]
    positions = []
    for word in words:
        if word.text != "NEXT":
            assert float(word.get("xMax")) < neighbor, word.attrib
            y = 0.8*float(word.get("yMax")) + 0.2*float(word.get("yMin"))
            positions.append((y, float(word.get("xMin")), word.text))
    lines = []
    for y, x, text in sorted(positions):
        if not lines or y - lines[-1][0] > 3.5:
            lines.append((y, []))
        lines[-1][1].append((x, text))
    return "".join(t for _, line in lines for _, t in sorted(line))


def render(pdf, page, dpi):
    data = subprocess.check_output(["pdftoppm", "-r", str(dpi), "-f", str(page),
                                    "-l", str(page), "-singlefile", pdf], timeout=60)
    return Image.open(io.BytesIO(data)).convert("RGB")


def xml(z, path):
    return ET.fromstring(z.read("xl/"+path+".xml"))


def shared_strings(z):
    return ["".join(si.itertext()) for si in xml(z, "sharedStrings")]


def grid(z, index, shared=None):
    if shared is None:
        shared = shared_strings(z)
    sheet = xml(z, "worksheets/sheet"+str(index))
    result = {}
    for c in sheet.findall(".//{*}c"):
        assert c.find("{*}f") is None
        value = c.findtext("{*}v")
        if value is not None:
            assert c.get("t") == "s", (c.attrib, value)
            result[c.get("r")] = shared[int(value)]
        else:
            result[c.get("r")] = ""
    return sheet, result


def drawings(z, index):
    stem = "drawing"+str(index)
    doc = xml(z, "drawings/"+stem)
    relations = ET.fromstring(
        z.read("xl/drawings/_rels/"+stem+".xml.rels"))
    targets = {}
    for rel in relations:
        assert rel.get("TargetMode", "Internal") == "Internal"
        targets[rel.get("Id")] = posixpath.normpath("xl/drawings/"+rel.get("Target"))
    result = []
    for shape in doc:
        ref = next(iter(shape.find(".//{*}blip").attrib.values()))
        img = Image.open(io.BytesIO(z.read(targets[ref])))
        extent = shape.find(".//{*}xfrm/{*}ext")
        width, height = [int(extent.get(k))/9525 for k in ("cx", "cy")]
        desc = shape.find(".//{*}cNvPr").get("descr")
        start = shape.find("{*}from")
        y = int(start.findtext("{*}rowOff"))/9525
        x = int(start.findtext("{*}colOff"))/9525
        result.append((desc, img, width, height, x, y))
    return result


def make_image(w, h, kind="PNG", color="blue", **kwargs):
    buf = io.BytesIO()
    Image.new("RGB", (w, h), color).save(buf, kind, **kwargs)
    return buf.getvalue()


def tag(data, alt="FAKE"):
    kind = {137:"png", 71:"gif", 255:"jpeg"}[data[0]]
    return f'<img alt="{alt}" src="data:image/{kind};base64,{base64.b64encode(data).decode()}">'


sample = convert("synthetic", report=[1, 3, 1, 1, 0, 0, 0, 0, 0, 0])
png = base64.b64decode(re.search(rb"base64,([^\"]+)", SAMPLE.read_bytes())[1])
assert png in check_biff(sample, 1, 1, 1)
check_calc_retry(sample)

a = make_image(32, 40)
b = make_image(48, 33, "JPEG", "red", progressive=True)
c = make_image(24, 36, "GIF", "green")
d = make_image(29, 439, "PNG", "yellow")
long = "😀中"*10922+"Z"
html = ("<table><caption>FAKE/1</caption><tr><th>A<th>B<th>C"
        "<tr><td rowspan='2' colspan='2'>图文"+tag(a,"图&#x85;")+tag(b)+"<td>"+tag(c)+
        "<tr><td>"+tag(d)+"</table><table><caption>fake1</caption><tr><td>"+tag(a)+
        "<td>=2+2<td>'0001<tr><td>"+long+"</table>")
multi = convert("multi", html, [2, 5, 5, 4, 0, 0, 0, 0, 0, 0])
payload = check_biff(multi, 2, 5, 4)
assert payload.count(a) == 1 and b in payload and d in payload and c not in payload
texts = ["FAKE-"+mid+"-END" for mid in
         ("%20"*15, "%"*30, "&"*40, "&"*55, "&"*65, "…"*30, "—"*30,
          "⸺"*30, "⸻"*30, "⸺"*80, "⸻"*80)]
texts.extend("FAKE-"+ch*count+"-END" for ch in "‱Ⅷ⇔⟺⑳Æ※" for count in (30,45))
texts.extend("FAKE-"+ch*count+"-END" for ch in "↔↦↹⇌№☑☐☏▣☂℃℉✓✔✖✿℅™←→" for count in (20,30))
glyphs = ("↔№☑℃→™⟺Ⅷ‱⸺⸻…—⇄⇆⤔⟼⟷⟹⏩℞℗℘ℹ✉⚠⚙⬅⬆⬇⭢⭤⬜⬛"
          "±≠≈≤≥⊕∈∩∪⊆∴∵⊗≔⌘∏⋆∫∬∠≪≫⋯ЖШЩЮФДЫМΩΔΘ–•§¶×ßæœ€$#*+=~^_|%&")
assert len(glyphs) == 88
texts.extend("FAKE-"+ch*n+"-END" for ch in glyphs for n in (30,45))
wide = "⁂⁉⅒ↈↀↂ₩😀"
texts.extend("FAKE-"+ch*n+"-END" for ch in wide for n in (30,45))
combinations = ["⁂⁉⅒₩😀"*6, "⅒ↈↀↂ₩"*6]
texts.extend("FAKE-"+s+"-END" for s in combinations)
visible = ["FAKE-"+ch*30+"-EHD" for ch in "⬅⬆⬇⬜⬛⏩"+wide]
visible.extend("FAKE-"+s+"-EHD" for s in combinations)
# Check both lengths for the wider digraphs, fallback glyphs and currency signs.
extra = "ŴǄǇǊǱǢǼʤǶΜΨϢ⁘⁙⁓₪₨₼⋘⋙⨌"
texts.extend("FAKE-"+g*n+"-END" for g in extra for n in (30, 45))
visible.extend("FAKE-"+g*(45 if g in "Ψ₪" else 30)+"-EHD" for g in extra)
extended = ["FAKE-"+g*(30 if g in "℻⁗" else 42) for g in "ƜƢɯɰɱʣʥẀẂẄẆẈ℻⁗Ŵ"]
extended.extend("FAKE-"+g*(30 if g in "⸎⸏Ⓜ" else 42) for g in "ԽախպლᐌᐒᐓᴂᴔⱮⱲⱳ⸎⸏Ⓜ")
extended.extend("FAKE-"+g*41 for g in "ᐫᐮᑃᓊᓜᓨᔞᔡᘵᘻᙜᲓḿṂᵯ")
# Compare the complete 32-glyph set, including partially clipped tails.
extended.extend("FAKE-"+g*42 for g in "ᢻᢼᣀᣂᣆᣋᣌᣍᣏᣐႠႣႧႫႭႰႳႴᎤᎲᎺᏊᏪᏬ֍֎ᐫᐮᲓᵯ中A")
# Keep all 25 audit glyphs in both weights, reusing existing controls.
for glyph in ("⳪⳼ⴱⴲⴼⵀⵁⵋⵔⵕⵙⵚ⸭ᢻᐮᣆᎺ֍Ⴇ⸎ⱮᲓᙱ中A"
              "ƕƯȸȹϣฌໜ༄࿐ሔመሜሠኈኰጠᎈᚃᚎᚘæμ"):
    prefix = "FAKE-"+glyph*42
    if prefix not in extended:
        extended.append(prefix)
texts.extend(prefix+"-END" for prefix in extended)
visible.extend(prefix+"-EHD" for prefix in extended)
texts.extend(visible)
display = []
for head in (False, True):
    html = "".join("<table><tr>"+("<th>" if head else "<td>")+x.replace("&", "&amp;")+
                   "<td>NEXT</table>" for x in texts)
    display.append(convert("heads" if head else "display", html))
# In a single run spanning all eight symbols, Calc may overlay fallback
# fonts in the PDF. Verify the cell contents independently of the raster.
cross_cases = [(role, "FAKE-"+wide*4+"-"+tail) for role in ("td", "th") for tail in ("END", "EHD")]
cross = convert("fallback", "".join(f"<table><tr><{role}>{label}<td>NEXT</table>"
                                    for role, label in cross_cases))
calc([sample, multi, cross], "xlsx")
with ZipFile(READ / "synthetic.xlsx") as z:
    book = xml(z, "workbook")
    assert [s.get("name") for s in book.find("{*}sheets")] == ["导出示例"]
    assert "$1:$1" in book.find(".//{*}definedName").text
    sheet, values = grid(z, 1)
    assert sheet.find("{*}dimension").get("ref") == "A1:L3"
    setup = sheet.find("{*}pageSetup")
    assert setup.get("fitToWidth") == "1" and setup.get("orientation") == "landscape"
    expected = [
        ["Issuer", "Name", "Type", "QR Code", "UUID", "Note", "Favorite", "Algo",
         "Digits", "Secret", "Counter", "PIN"],
        ["Example Corp", "user@example.com", "TOTP", "", "00000000-1111-2222-3333-444444444444",
         "中文备注 & 符号 <测试>", "true", "SHA1", "6", "FAKESECRETEXAMPLE000", "-", "-"],
        ["", "00123", "HOTP", "", "12345678901234567890", "", "false", "SHA256", "8",
         "FAKESECRETEXAMPLE111", "42", "0000"]]
    assert values == {chr(65+i)+str(j):x for j,row in enumerate(expected,1)
                      for i,x in enumerate(row)}, values
    xfs = xml(z, "styles").find("{*}cellXfs")
    for cell in sheet.findall(".//{*}c"):
        xf = xfs[int(cell.get("s"))]
        align = xf.find("{*}alignment")
        assert align.get("vertical") == "center"
        assert align.get("horizontal") == ("center" if cell.get("r").endswith("1") else "left")
    (desc, img, w, h, x, y), = drawings(z, 1)
    assert desc == "示例二维码" and img.size == (1,1)
    assert max(abs(w-1), abs(h-1), abs(x-4), abs(y-4)) <= 1
    print("Calc sample: 1 sheet 3x12, 36/36 cells, embedded image + alt, alignment, print OK")
with ZipFile(READ / "multi.xlsx") as z:
    assert [s.get("name") for s in xml(z, "workbook").find("{*}sheets")] == ["FAKE1", "fake1 (2)"]
    sheet, values = grid(z, 1)
    assert values["A2"] == "图文" and sheet.find(".//{*}mergeCell").get("ref") == "A2:B3"
    sheet2, values = grid(z, 2)
    assert values["B1"] == "=2+2" and values["C1"] == "'0001" and values["A2"] == long
    pics = drawings(z, 1)+drawings(z, 2)
    assert len(pics) == 5 and pics[0][0] == "图…"
    for (_, img, w, h, x, y), raw in zip(pics, (a, b, c, d, a)):
        expected = Image.open(io.BytesIO(raw))
        assert img.size == expected.size and img.convert("RGB").tobytes() == expected.convert("RGB").tobytes()
        assert max(abs(w-img.width), abs(h-img.height)) <= 1, (w,h,img.size)
    print("Calc multi: 2 sheets, 5 pictures / 4 BLIPs, pixels, merge, 32767 UTF-16 units OK")
# A single 568-sheet export can exceed four minutes on a busy host.
# Keep a separate bound per export, doubled for the larger image panels.
large_timeout = 480
calc([sample, cross], "pdf")
for path in display:
    calc([path], "pdf", timeout=large_timeout)
text = subprocess.check_output(["pdftotext", READ / "synthetic.pdf", "-"], timeout=15).decode()
assert "00123" in text and "12345678901234567890" in text
for path in display:
    pdf = READ / (path.stem+".pdf")
    pages = pdf_pages(pdf)
    assert len(pages) == len(texts)
    for expected, page in zip(texts, pages):
        actual = page_text(page)
        assert actual == expected, (pdf, expected, actual)
    # A clipped header can still contain the entire PDF text. Changing a
    # single equal-width letter must also change the rendered pixels.
    for tail in visible:
        a = render(pdf, texts.index(tail[:-3]+"END")+1, 144)
        b = render(pdf, texts.index(tail)+1, 144)
        change = ImageChops.difference(a,b)
        assert change.getbbox(), (pdf,tail)
        if tail[:-4] in extended:
            # Partial clipping also changes pixels. The unobstructed N/H
            # change in this set covers at least 65 pixels at 144 dpi.
            assert sum(change.convert("L").histogram()[1:]) >= 65, (pdf,tail)
print(f"Calc PDF: sample, {2*len(texts)} exact body/header pages with NEXT, {2*len(visible)} visible END/EHD pairs")
pdf = READ / "fallback.pdf"
pages = pdf_pages(pdf)
assert len(pages) == len(cross_cases)
with ZipFile(READ / "fallback.xlsx") as z:
    for i, (_, label) in enumerate(cross_cases, 1):
        assert grid(z,i)[1] == {"A1":label, "B1":"NEXT"}
        assert page_text(pages[i-1]).endswith(label[-4:])
        if i%2 == 0:
            assert ImageChops.difference(render(pdf,i-1,144),render(pdf,i,144)).getbbox()
print("Calc mixed fallback fonts: 4 exact cell pairs in XLSX, 2 visible END/EHD pairs in PDF")

panels = {h: make_image(96, h, color="red") for h in (96, 232)}
labels = [("FAKE-"+g*n+"-END", 96, 1) for g,n in [("↑",880),("✓",880),("→",880),("↑",60)]]
labels.extend(("FAKE-"+g*700+"-END", 232, 1) for g in "∈Ж⊗")
# Change only the first letter of the final segment. The text layer
# survives even when a picture covers the letter or Calc clips the row.
word_pairs = []
# Keep the exact raster check for the existing square-panel controls.
square_controls = {label for label,h,_ in labels if h == 96}
for height in (96, 0):
    for g, n, runs, sep, down in [
        ("0",42,15," ",1), ("0",42,18," ",1), ("0",42,18,"-",1), ("A",34,18,"/",1),
        ("Ŵ",26,18," ",1), ("→",22,7," ",1), ("→",22,10," ",1), ("→",22,18," ",1),
        ("0",42,40," ",2),
        ("Ɱ",28,18," ",1), ("ᴂ",28,18,"-",1), ("Ⱳ",28,18,"/",1), ("Խ",28,18,"-",1),
        ("ლ",28,18,"/",1), ("ᐒ",28,18," ",1), ("Ɱ",28,40," ",2), ("Ⱳ",28,40,"/",2),
    ]:
        word_pairs.append(len(labels)+1)
        for letter in "NH":
            last = letter + g*(n if g == "→" else n-5) + "-END"
            label = (g*n+sep)*(runs-1)+last
            labels.append((label, height, down))
            if g == "0" and sep == " " and height == 96 and down == 1:
                square_controls.add(label)
    for g, n, runs, sep, down in [
        ("O",28,18,"-",1), ("G",28,18,"-",1), ("Q",28,18,"/",1), ("G",28,18,"/",1),
        ("Ю",22,18," ",1), ("Ẅ",28,18," ",1), ("0",79,10,"-",1), ("A",67,10,"/",1),
        ("G",28,40,"/",2),
    ]:
        word_pairs.append(len(labels)+1)
        for letter in "NH":
            labels.append(((g*n+sep)*(runs-1)+letter+g*(n-1)+"-END", height, down))
# The Unicode hyphen can be a full-width character between ideographs.
# Check the last printed letter and measure the gap to the picture.
for n, runs in [(21,8), (21,14), (21,16), (21,18), (21,20), (21,22), (43,10)]:
    word_pairs.append(len(labels)+1)
    prefix = ("中"*n+"‐")*(runs-1)+"N"+"中"*(n-5)+"-E"
    labels.extend((prefix+letter+"D", 96, 1) for letter in "NH")
for g, n in [("0",37),("0",38),("A",30),("A",31),("B",30),("1",38),("W",21),("X",29),
             ("中",20),("∈",23),("⊗",23),("Ж",23),("↑",33),("✓",25),
             ("C",29),("D",29),("M",26),("m",26),("a",37),("a",38),
             ("F",29),("F",30),("F",31),("T",30),("T",31),("T",32),
             ("中",21),("x",37),("x",39),("W",23),("↑",35),("✓",26),("∈",25),("⊗",25),
             ("b",38),("s",43),("J",37),("I",73),("Ш",23),("⊗",26),("↦",26),("Æ",21),
             ("œ",22),("l",74),("r",60),("f",56),("i",85),("Ψ",24),("Ω",24),("Ł",31)]:
    labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
# Each of these 24-segment inputs prints on 12 lines. Include both
# endpoints of every observed interval, especially the wide fallback fonts.
before = len(labels)
for chars, lo, hi in [
        ("t",64,66), ("y",39,41), ("Z",29,31), ("R",29,30), ("w",28,30),
        ("éáüñö_",37,38), ("ç",41,43), ("ß",32,34), ("Д",27,29), ("Ε",30,32),
        ("α",29,31), ("βσ",33,35), ("θ",35,37), ("Ɱ",22,24), ("Խ",22,23),
        ("ᐒ",22,22), ("⸎",18,20), ("!",75,77), (".:;",74,76)]:
    for g in chars:
        for n in range(lo,hi+1):
            labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
assert len(labels)-before == 71
# The 80 twelve-line and 14 thirteen-line cases all have enough room
# for the original panel. The long controls are in TestPanelWrapBoundaries.
before = len(labels)
for chars, lo, hi in [
        ("r",65,65), ("ij",98,98), ("É",29,29), ("β",38,38), ("θ",39,39),
        ("Д",32,32), ("⸎",21,21), ("Å",31,32), ("æ",23,24), ("î",69,71),
        ("í",73,75), ("šćλγ",41,43), ("Ż",33,35), ("ąа£¥?#$",37,39),
        ("Ο",26,28), ("Π",28,30), ("Δ",30,32), ("μ",35,37), ("Я",29,30),
        ("БЗ",31,33), ("+=~",37,37), ("*",53,55), ("()",62,64), ("…",20,21),
        ("—",20,22), ("≠",32,34)]:
    for g in chars:
        for n in range(lo,hi+1):
            labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
assert len(labels)-before == 94

# These 144 runs occupy 8-13 lines in Calc. All have space for a full panel.
before = len(labels)
for chars, lo, hi in [
        ("¼",22,24), ("ŧ",47,49), ("–",39,39), ("°",49,51), ("§оеχε",37,39),
        ("¶",38,40), ("%М",23,25), ("@",21,21), ("!",79,79), ("|",79,81),
        ("[]¡",61,63), ("{}",63,65), ("^",44,46), ("><",37,37), ("±÷×и≤≥",35,37),
        ("•",57,59), ("¿",31,33), ("©®Ç",29,29), ("ÑÜÙ",29,30), ("О∞♥",26,28),
        ("Т√",32,34), ("Вπ",29,31), ("с",40,42), ("вяδ",36,38), ("т",42,44),
        ("κν",39,41), ("φ",32,33), ("∆♠",27,29), ("★",23,24)]:
    for g in chars:
        for n in range(lo,hi+1):
            labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
assert len(labels)-before == 144

# 113 additional space-separated runs with 5, 8, 12 or 13 printed lines.
before = len(labels)
for chars, lo, hi in [
        ("①☆",22,24), ("∑",24,26), ("∫",26,28), ("♡",24,24), ("◆",21,23),
        ("£€",40,40), ("»",36,38), ("«",35,38), ("‒“”ℓηё",37,39), ("‘’",52,54),
        ("²",45,47), ("³τ",44,46), ("ζ",42,44), ("ρξбнпр",36,38), ("ψ",29,30),
        ("Γ",32,34), ("Σ",31,33), ("з",37,39), ("г",41,43), ("ж",25,27),
        ("дй",35,37), ("к",39,41), ("л",36,37), ("у",40,42), ("ч",38,40)]:
    for g in chars:
        for n in range(lo,hi+1):
            labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
assert len(labels)-before == 113
for g, lengths in [("∂",[31,33]), ("≈",[30,32]), ("∃",[31,33]),
                   ("№",[19,21]), ("ǽ",[23]), ("∇",[30,32])]:
    for n in lengths:
        labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
assert len(labels)-before == 113+11

# Compare the last letter change at the same font, weight and break
# boundary on a plain row, above a picture, and across two rows.
fallback_start = len(labels)
# Alternate adjacent word lengths at the wrap threshold. For each
# separator include a single row, a picture, and a two-row merge.
for g, n, m, sep in [
        ("ⵀ",24,24,"/"), ("ⴼ",24,25,"/"), ("∈",24,25,"/"), ("Ő",28,29," "),
        ("Ő",28,28,"/"), ("Ő",28,29,"-"), ("ⵀ",23,23,"/"), ("ⴼ",24,24,"/"),
        ("∈",24,24,"/"), ("Ő",27,27," ")]:
    for runs,h,down in [(18,0,1), (18,96,1), (40,0,2)]:
        prefix = (g*n+sep+g*m+sep)*(runs//2-1)+g*n+sep
        word_pairs.append(len(labels)+1)
        labels.extend((prefix+letter+g*m+"-END",h,down) for letter in "NH")
assert len(labels)-fallback_start == 2*30
# 97 and 100 regular i's separated by a space need two lines. Change
# the last word for plain and square cases, and the word under the old
# tall picture for the final pair. Text extraction alone misses clipping.
a, b = "i"*97, "i"*100
for runs in (18, 24):
    for height in (0, 96):
        word_pairs.append(len(labels)+1)
        prefix = (a+" "+b+" ")*(runs//2-1)+a+" "
        labels.extend((prefix+letter+b[5:]+"-END",height,1) for letter in "NH")
word_pairs.append(len(labels)+1)
scaled_pages = {len(labels)+1: 126, len(labels)+2: 126}
labels.extend(((a+" "+b+" ")*11+a[:4]+letter+a[7:]+" N"+b[5:]+"-END",232,1) for letter in "NH")
previous_pairs = len(word_pairs)
panel_cases = 0
for bold in (False, True):
    if bold:
        head_start = len(labels)
        cases = [("ᐮ",16,"/"), ("ᣆ",21," "), ("Ꮊ",24," "), ("ᣀ",22,"-"),
                 ("r",57," "), ("f",68,"/"), ("i",86,"-"),
                 ("æ",24,"/"), ("μ",38," "), ("ⵋ",25," ")]
    else:
        cases = [("ᐮ",19,"/"), ("ᐮ",19,"-"), ("ᐮ",19," "), ("ᐮ",18,"/"),
                 ("ᣆ",21," "), ("Ꮊ",24," "),
                 ("æ",24,"/"), ("μ",38," "), ("æ",23,"/"), ("μ",37," "),
                 ("æ",24,"-"), ("μ",38,"-"), ("æ",24," "), ("μ",38,"/"), ("ⵋ",27," ")]
    # These runs fit in 12 printed lines. Check their native anchors,
    # Calc dimensions and PDF gaps along with the other full panels.
    for g, lengths in [("∝",[30]), ("≡",[35,36]), ("∴",[31] if bold else [31,32]), ("µ",[32,33])]:
        for n in lengths:
            labels.append(((g*n+" ")*23+"N"+g*(n-5)+"-END", 232, 1))
            panel_cases += 1
    # The next 20 regular and 24 bold panels also fit on 12 lines.
    # Alternate unequal runs and retain both delimiters when applicable.
    pairs = [("∝",61,"-"), ("≡",74,"-"), ("µ",75,"-"), ("μ",70 if bold else 75,"-")]
    for glyphs, lengths in [("∵",[29,31]), ("∠",[23]), ("∥",[38,40]),
                            ("⊂⊃⊆⊇",[24,26]), ("≪≫",[20]), ("∅",[24])]:
        pairs.extend((g,2*n," ") for g in glyphs for n in lengths)
    if bold:
        pairs.extend([("μ",71," "), ("μ",70,"/"), ("∊",46," "), ("∋",46," ")])
    assert len(pairs) == (24 if bold else 20)
    for g, total, sep in pairs:
        n, m = total//2, (total+1)//2
        label = (g*n+sep+g*m+sep)*11+g*n+sep+"N"+g*(m-5)+"-END"
        labels.append((label, 232, 1))
        panel_cases += 1
    # Near-boundary Latin and Greek runs, plus fallback math faces.
    # These 100 full-size controls cover both body and header typography.
    runs = ([("I",155), ("W",42), ("t",129), ("r",111), ("f",129), ("i",155),
             ("A",60), ("X",64), ("C",60), ("α",70), ("ω",51), ("θ",80), ("↑",79)]
            if bold else [("I",155), ("t",155), ("r",130), ("f",155), ("i",195),
                          ("A",64), ("X",64), ("C",60)])
    short = [(g, n, "-") for g, n in runs]
    short.extend((g, n, sep) for g in "≅∼∽∓∣∗" for n in (41, 44, 47) for sep in " -")
    short.extend([("≢",41," "), ("≢",41,"-"), ("≔",41," ")])
    if not bold:
        short.append(("≔",41,"-"))
    assert len(short) == (52 if bold else 48)
    for g, total, sep in short:
        n, m = total//2, (total+1)//2
        label = (g*n+sep+g*m+sep)*11+g*n+sep+"N"+g*(m-5)+"-END"
        labels.append((label, 232, 1))
        panel_cases += 1
    # Unequal runs that previously shrank the picture in 49 body and
    # 57 header cells. Check all 106 even without the archived probes.
    unequal = [("↑∣",42,45," "), ("≅∓",25,27," "), ("∓",25,27,"-"), ("∓",24,27,"/")]
    if bold:
        unequal += [
            ("XEPSVY",31,34," "), ("X",31,33,"/"), ("Ii",77,80," "), ("Ii",76,79,"/"),
            ("ft",64,66,"-"), ("ft",64,66," "), ("ft",63,66,"/"), ("r",55,57," "),
            ("α",34,37," "), ("≢",20,23,"-"), ("jl",76,79,"-"), ("jl",77,79," "),
            ("jl",76,78,"/"), ("BKHNÁÇ",29,31,"-"), ("BKÁ",29,31," "), ("BKHNÁÇ",28,31,"/"),
            ("EPSVY",31,33,"-"), ("EPSVY",30,33,"/")]
    else:
        unequal += [
            ("AXBKEPSVYÁ",31,33,"/"), ("Ift",77,80," "), ("Ift",76,79,"/"),
            ("α",36,39," "), ("α",36,38,"/"), ("≔≢",20,23,"-"), ("jl",96,99,"-"),
            ("jl",96,98,"/"), ("BKEPSVYÁ",31,33,"-"), ("BKEPSVYÁ",31,34," "), ("HNÇ",29,31,"-")]
    assert sum(len(chars) for chars, *_ in unequal) == (57 if bold else 49)
    for chars, n, m, sep in unequal:
        for g in chars:
            label = (g*n+sep+g*m+sep)*11+g*n+sep+"N"+g*(m-5)+"-END"
            labels.append((label, 232, 1))
            panel_cases += 1
    # All twenty circled numbers, including the font change after ⑩.
    length = 25 if bold else 24
    for code in range(0x2460, 0x2474):
        g = chr(code)
        word_pairs.append(len(labels)+1)
        labels.extend(((g*length+" ")*17+letter+g*length+"-END",0,1) for letter in "NH")
    # Keep the original N/H tests for the three separators. Exercise
    # both ends of the wider circled range as well as ⑲.
    for sep in " /-":
        n = length - int(sep == "/" or not bold and sep == "-")
        boundaries = [(g,n,length) for g in "⑪⑲⑳"] + [("ȸ",24,25)]
        if not bold:
            boundaries.append(("ȸ",26,27))
        for g, n, m in boundaries:
            for runs,h,down in [(18,0,1), (18,96,1), (40,0,2)]:
                prefix = (g*n+sep+g*m+sep)*(runs//2-1)+g*n+sep
                word_pairs.append(len(labels)+1)
                labels.extend((prefix+letter+g*m+"-END",h,down) for letter in "NH")
    for g,n,sep in cases:
        for runs,h,down in [(18,0,1), (18,96,1), (40,0,2)]:
            last = g*(n*3//2 if h and bold else n)
            word_pairs.append(len(labels)+1)
            labels.extend(((g*n+sep)*(runs-1)+letter+last+"-END",h,down) for letter in "NH")
assert len(word_pairs)-previous_pairs == (39+42-6) + 40 + 9*9
assert panel_cases == 13+44+100+106
assert len(labels)-fallback_start == 2*(30+5+39+42-6+40+9*9)+panel_cases

# Bold last-word changes must be visible on plain, illustrated and merged rows.
for g,n,sep in [("r",58," "), ("i",87,"-"), ("f",69,"/"), ("l",87," "), ("fill",19," ")]:
    word = g*n
    for runs,h,down in [(18,0,1), (18,96,1), (40,0,2)]:
        last = (word*2)[:int(len(word)*1.45)] if h else word[:-5]
        word_pairs.append(len(labels)+1)
        labels.extend(((word+sep)*(runs-1)+letter+last+"-END", h, down) for letter in "NH")

def check_panels(stem, labels, head_start, word_pairs, scaled_pages, fallback_start, restored):
    npics = sum(bool(h) for _,h,_ in labels)
    nrows = sum(down for _,_,down in labels)
    mixed = convert(stem, "".join(f"<table><tr><{'th' if i >= head_start else 'td'} rowspan='{down}'>"+escape(label)+
                    (tag(panels[h]) if h else "")+"<td>NEXT"+"<tr><td>"*(down-1)+"</table>"
                    for i,(label,h,down) in enumerate(labels)), [len(labels),nrows,npics,2,0,0,0,0,0,0])
    payload = check_biff(mixed, len(labels), npics, 2)
    assert all(payload.count(panel) == 1 for panel in panels.values())
    # Check ClientAnchor independently of Calc's rounded drawing extents.
    sheet_no = -1
    scaled_sizes = {}
    for t, val in records(mixed):
        if t == 0x809 and val[2] == 16:
            sheet_no += 1
        elif t == 0x7d and struct.unpack_from("<H", val)[0] == 0:
            col = (111 * (struct.unpack_from("<H", val, 4)[0] // 256)-1)/15
        elif t == 0x208:
            row = struct.unpack_from("<H", val, 6)[0]/15
        elif t == 0xec and labels[sheet_no][1] == 232:
            offset = val.index(bytes.fromhex("000010f012000000"))+10
            c1,dx1,r1,dy1,c2,dx2,r2,dy2 = struct.unpack_from("<8H", val, offset)
            assert c1 == r1 == c2 == r2 == 0
            w, h = (dx2-dx1)*col/1024, (dy2-dy1)*row/256
            if sheet_no+1 in scaled_pages:
                # Quantized horizontal and vertical edges must each match
                # the intended scale before either axis was rounded.
                target = scaled_pages[sheet_no+1]
                assert 0 < h < 231 and max(abs(w-target*96/232), abs(h-target)) <= 1, (sheet_no+1,w,h)
                scaled_sizes[sheet_no+1] = (w,h)
            else:
                assert max(abs(w-96),abs(h-232)) <= 1, (sheet_no+1,w,h)
    assert scaled_sizes.keys() == scaled_pages.keys()
    calc([mixed], "xlsx", timeout=2*large_timeout)
    calc([mixed], "pdf", timeout=2*large_timeout)
    pdf = READ / (stem+".pdf")
    pages = pdf_pages(pdf)
    assert len(pages) == len(labels)
    with ZipFile(READ / (stem+".xlsx")) as z:
        # All sheets reference the same large string table. Parse it once.
        strings = shared_strings(z)
        picture_index = 0
        for i,((label,target,down),page) in enumerate(zip(labels,pages),1):
            sheet, values = grid(z,i,strings)
            assert {k:v for k,v in values.items() if v} == {"A1":label, "B1":"NEXT"}
            if down > 1:
                assert sheet.find(".//{*}mergeCell").get("ref") == f"A1:A{down}"
            assert page_text(page) == label.replace(" ", "")
            if not target:
                continue
            picture_index += 1
            (_, img, w, h, x, y), = drawings(z,picture_index)
            expected_w, expected_h = scaled_sizes.get(i, (96,target))
            assert img.size == (96,target) and max(abs(w-expected_w),abs(h-expected_h)) <= 1, (i,w,h)
            bottom = max(float(t.get("yMax")) for t in page.findall(".//{*}word") if t.text!="NEXT") * 96/72
            red, _, blue = render(pdf,i,96).split()
            mask = ImageChops.subtract(red,blue).point(lambda v: 255 if v>40 else 0)
            x1,y1,x2,y2 = mask.getbbox()
            scale = 1
            if target == 232 and i > head_start:
                # Fit-to-width scales the whole page for the wider bold NEXT.
                # Measure it from the solid header and its one-pixel grid line,
                # independently of the picture. XLS and XLSX use unscaled sizes.
                header = ImageChops.subtract(blue,red).point(lambda v: 255 if v>90 else 0)
                _, top, _, end = header.getbbox()
                row_px = float(sheet.find(".//{*}row").get("ht"))*96/72
                scale = (end-top+1)/row_px
                assert 0.97 <= scale <= 1.01 and y1 > bottom and y2 < end, (i,scale,bottom,y1,y2)
                assert mask.histogram()[255] == (x2-x1)*(y2-y1), i
            if i in scaled_pages:
                assert y1 > bottom and max(abs(x2-x1-w*scale), abs(y2-y1-h*scale)) <= 2, (i,bottom,mask.getbbox())
                continue
            if target == 232 and i > head_start:
                assert max(abs(x2-x1-96*scale), abs(y2-y1-target*scale)) <= 1, (i,scale,mask.getbbox())
                continue
            assert y1>bottom and abs(x2-x1-96)<=1 and abs(y2-y1-target)<=2, (i,bottom,mask.getbbox())
            if label in square_controls:
                assert (x2-x1,y2-y1)==(96,96) and mask.histogram()[255]==96*96, (i,mask.getbbox())
            elif target == 96:
                # Fractional drawing endpoints may round a pixel apart at 96 dpi.
                assert abs(y2-y1-96)<=1 and mask.histogram()[255] >= 95*95, (i,mask.getbbox())
            else:
                assert mask.histogram()[255] >= 95*(target-2), (i,mask.getbbox())
    for i in word_pairs:
        delta = ImageChops.difference(render(pdf,i,144), render(pdf,i+1,144))
        assert delta.getbbox() and delta.getbbox()[3]-delta.getbbox()[1] >= 12, (i,delta.getbbox())
        if i > fallback_start:
            assert sum(delta.convert("L").histogram()[1:]) >= 65, (i,delta.getbbox())
    print(f"Calc {stem}: {npics-len(scaled_pages)} full panels ({restored} restored), "
          f"{len(scaled_pages)} scaled below text, {len(word_pairs)} visible N/H pairs")


check_panels("panels", labels, head_start, word_pairs, scaled_pages, fallback_start, 106)

# Keep each workbook below the 1,000-image limit.
labels, word_pairs, scaled_pages = [], [], {}
# At this boundary the last N/H was clipped on plain rows and fell
# directly behind the image on both square and tall illustrated rows.
for g in "fI":
    for runs, height in [(18, 0), (18, 96), (18, 232), (24, 96), (24, 232)]:
        word_pairs.append(len(labels)+1)
        if height == 232:
            # 17 or 23 lines at 16 px plus 6 px leading and 8 px margins.
            room = 511 - 8 - 6 - (runs-1)*16
            scaled_pages.update({len(labels)+1: room, len(labels)+2: room})
        prefix = (g*120+" "+"W"*11+" ")*(runs//2-1)
        for letter in "NH":
            tail = g*4+letter+g*114+" " if height else g*120+" "+letter
            labels.append((prefix+tail+"W"*6+"-END", height, 1))
for bold in (False, True):
    if bold:
        head_start = len(labels)
    # These 13 regular and 19 bold labels were printed in 12 or
    # 13 lines, leaving enough room for the unscaled tall image.
    extra = [(g, g, 28, 32, "-") for g in "DRÜÙ"]
    if bold:
        extra += [(g, g, 28, 31, "/") for g in "DRÜÙ"]
        extra += [("C", "E", 28, 35, " "), ("B", "i", 28, 83, "-")]
    for g in "ÅÉÄ":
        n = 28 if bold and g != "É" else 30
        space, hyphen, slash = (32, 32, 31) if n == 28 else (35, 34, 33 if bold else 34)
        extra.extend((g, g, n, m, sep) for sep, m in zip(" -/", (space, hyphen, slash)))
    assert len(extra) == (19 if bold else 13)
    for a, b, n, m, sep in extra:
        label = (a*n+sep+b*m+sep)*11+a*n+sep+"N"+b*(m-5)+"-END"
        labels.append((label, 232, 1))

assert len(labels) == 52 and len(word_pairs) == 10
check_panels("mixed-width", labels, head_start, word_pairs, scaled_pages, 0, 32)


# The marker is inside the first run of the last pair. Before the fix
# Calc kept it in the PDF text layer even when it was invisible on paper.
labels, word_pairs, scaled_pages = [], [], {}
for bold in (False, True):
    if bold:
        head_start = len(labels)
        changes = [("W", 37, 17, "/", 17), ("M", 22, 33, "-", 17), ("t", 19, 89, "-", 18)]
    else:
        changes = [("B", 38, 23, "/", 17), ("W", 20, 30, "/", 17), ("i", 37, 75, "-", 18),
                   ("I", 39, 56, " ", 18), ("M", 22, 33, "-", 17), ("r", 19, 89, "-", 18)]
    for b, n, m, sep, lines in changes:
        prefix = ("D"*n + sep + b*m + sep)*8 + "DD"
        suffix = "D"*(n-3) + sep + b*(m-5) + "-END"
        for h in (0, 96, 232):
            word_pairs.append(len(labels)+1)
            for marker in "NH":
                if h == 232:
                    scaled_pages[len(labels)+1] = 511-8-6-16*lines
                labels.append((prefix+marker+suffix, h, 1))

    # The 49 over-shrunk and 66 obscured pages use identical artwork.
    # Group pairs by their measured line count to check both sides of the
    # wrap threshold without requiring the archived workbooks at build time.
    if bold:
        runs = [
            ("CM BM", 34, 23, " ", 12),
            ("Ct Bt", 37, 51, " ", 13),
            ("Cr Br", 13, 88, " ", 13),
            ("CO BO", 13, 44, " ", 12),
            ("WD WÅ WK", 13, 43, "-", 12),
            ("WÉ WX", 14, 45, "-", 12),
            ("DW ÅW", 37, 17, "/", 23),
            ("DM ÅM", 22, 33, "-", 23),
            ("DM ÅM", 27, 28, "/", 23),
            ("Dt Åt", 19, 89, "-", 24),
            ("DO ÅO", 15, 41, "/", 23),
            ("ÉD ÉÅ ÉK", 23, 38, "/", 23),
            ("ÉC ÉB", 36, 26, "/", 23),
            ("ÉM", 23, 33, "/", 23),
            ("CW BW", 41, 14, "/", 23),
            ("Cr Br", 45, 28, "-", 24),
            ("CO BO", 45, 14, "-", 23),
            ("CO BO", 41, 17, "/", 23),
            ("WC WB", 10, 47, "-", 23),
            ("Wt", 11, 99, "-", 24),
        ]
    else:
        runs = [
            ("CÅ CÉ CB CK CX", 42, 20, " ", 12),
            ("CÅ CÉ CB CK CX", 35, 27, "-", 12),
            ("CW", 33, 21, " ", 12),
            ("CW", 43, 13, "-", 12),
            ("Ci", 43, 57, " ", 13),
            ("BD BC", 20, 42, " ", 12),
            ("BD BC", 27, 35, "-", 12),
            ("BW", 45, 14, "-", 12),
            ("BI Bt", 45, 49, " ", 13),
            ("BI Bt", 46, 45, "-", 13),
            ("BM", 33, 26, " ", 12),
            ("WD WC", 21, 33, " ", 12),
            ("WD WC", 13, 43, "-", 12),
            ("WÅ WÉ WB WK WX", 14, 45, "-", 12),
            ("WI Wt", 28, 62, " ", 13),
            ("WM", 33, 15, " ", 12),
            ("Wa", 22, 41, " ", 13),
            ("DÅ DÉ DB DK DX CÅ CÉ CB CK CX", 38, 23, "/", 23),
            ("DW", 20, 30, "/", 23),
            ("Di Ci", 37, 75, "-", 24),
            ("DI Dt", 39, 56, " ", 24),
            ("DM CM", 22, 33, "-", 23),
            ("DM CM", 19, 35, "/", 23),
            ("Dr", 19, 89, "-", 24),
            ("DO CO", 14, 42, "/", 23),
            ("ÅD ÅC ÉD ÉC BD BC", 22, 39, "/", 23),
            ("Åi Éi Bi", 29, 108, "-", 24),
            ("ÅM ÉM BM", 33, 25, "/", 23),
            ("ÅO ÉO BO", 28, 31, "/", 23),
            ("Wi", 21, 106, "-", 24),
            ("Wr", 11, 99, "-", 24),
        ]

    for pairs, n, m, sep, lines in runs:
        for a, b in pairs.split():
            label = (a*n+sep+b*m+sep)*11 + a*n+sep+"N"+b*(m-5)+"-END"
            if lines >= 23:
                scaled_pages[len(labels)+1] = 129 if lines == 23 else 126
            labels.append((label, 232, 1))
assert (len(labels), len(word_pairs), len(scaled_pages)) == (169, 27, 84)
check_panels("mixed-latin", labels, head_start, word_pairs, scaled_pages, 0, 49)


# A small error in a mixed pair can double or halve the line count.
# Vary only the N/H in the penultimate printed line of each pair.
def marker_panels(runs):
    for a, n, sep, b, m in runs:
        prefix = (a*n+sep+b*m+sep)*8+a*2
        suffix = a*(n-3)+sep+b*(m-5)+"-END"
        for h in (0, 96, 232):
            word_pairs.append(len(labels)+1)
            for marker in "NH":
                if h == 232:
                    scaled_pages[len(labels)+1] = 511-8-6-16*17
                labels.append((prefix+marker+suffix, h, 1))


labels, word_pairs, scaled_pages = [], [], {}
marker_panels([("D", 35, " ", "∝", 26), ("i", 96, "/", "μ", 38), ("A", 23, " ", "∝", 40)])


# Fixed synthetic inputs from the boundary sweep. Each group lists the
# first run, separator, and alternative glyphs for the second run.
def symbol_panels(runs, lines=None):
    for a, n, sep, glyphs, m in runs:
        for b in glyphs:
            label = (a*n+sep+b*m+sep)*11+a*n+sep+"N"+b*(m-5)+"-END"
            if lines:
                scaled_pages[len(labels)+1] = max(126, 511-8-6-16*lines)
            labels.append((label, 232, 1))


symbol_panels([
    ("D", 33, "-", "§", 35), ("D", 22, " ", "€", 51), ("D", 31, "-", "ø", 34),
    ("D", 37, " ", "Æ", 17), ("D", 24, "-", "æǽ", 29), ("D", 29, "-", "æǽ", 25),
    ("D", 34, " ", "∅", 22), ("D", 17, "/", "%", 34), ("D", 37, "-", "&", 20),
    ("W", 28, " ", "§", 31), ("W", 15, " ", "ø", 48), ("W", 15, " ", "æǽ", 33),
    ("W", 27, "-", "ß", 29), ("W", 26, "-", "%", 21), ("W", 12, " ", "&", 39),
    ("i", 105, "/", "∴", 31), ("i", 117, "-", "!", 62), ("i", 123, "-", "Æ", 16),
    ("i", 126, "/", "æǽ", 17), ("i", 72, " ", "ß", 45), ("i", 85, "-", "∅", 28),
    ("i", 89, "-", "∅", 27), ("i", 86, "/", "&", 29), ("i", 101, "/", "&", 25),
    ("A", 29, "-", "§", 43), ("A", 41, " ", "€", 30), ("A", 41, "-", "ø", 26),
    ("A", 39, "-", "∴", 27), ("A", 38, " ", "$", 33), ("A", 26, "-", "æǽ", 29),
    ("A", 25, " ", "∅", 31), ("A", 40, "/", "%", 18), ("A", 14, "-", "&", 41),
    ("0", 44, " ", "∴", 30), ("0", 48, " ", "æǽ", 19), ("0", 17, "-", "ß", 55),
    ("0", 27, "/", "∅", 32), ("0", 36, "-", "%", 26), ("0", 28, "-", "%", 31),
    ("0", 19, " ", "&", 40), ("r", 82, "-", "Æ", 16), ("r", 81, "/", "æǽ", 18),
    ("r", 38, "/", "æǽ", 34), ("r", 61, " ", "ß", 38), ("r", 41, "-", "∅", 34),
    ("r", 30, "/", "&", 40),
])
symbol_panels([
    ("D", 35, " ", "∝", 26), ("i", 96, "/", "μ", 38), ("A", 23, " ", "∝", 40),
    ("0", 21, "/", "∝", 44), ("r", 79, "-", "∝", 24),
], lines=23)
symbol_panels([("0", 32, " ", "μ", 45)], lines=24)
head_start = len(labels)
symbol_panels([
    ("D", 14, " ", "§", 60), ("D", 21, "/", "Æ", 25), ("D", 18, "/", "Æ", 27),
    ("D", 32, " ", "æǽ", 23), ("D", 31, "-", "ß", 34), ("D", 24, "-", "%", 29),
    ("D", 29, "-", "%", 25), ("D", 15, " ", "&", 36), ("W", 18, "-", "€$", 47),
    ("W", 11, "-", "!", 98), ("W", 25, "-", "Æ", 18), ("W", 15, " ", "ß", 48),
    ("i", 53, "-", "§", 51), ("i", 99, " ", "€$", 29), ("i", 82, " ", "Æ", 19),
    ("i", 86, " ", "Æ", 18), ("i", 85, "-", "æǽ", 22), ("i", 36, "/", "%", 37),
    ("i", 100, "-", "&", 17), ("i", 77, "-", "&", 24), ("A", 14, " ", "§", 60),
    ("A", 21, "/", "Æ", 25), ("A", 18, "/", "Æ", 27), ("A", 32, " ", "æǽ", 23),
    ("A", 31, "-", "ß", 34), ("A", 24, "-", "%", 29), ("A", 29, "-", "%", 25),
    ("A", 15, " ", "&", 36), ("0", 49, "/", "§", 28), ("0", 49, "-", "€$", 29),
    ("0", 45, "/", "ø", 29), ("0", 38, "-", "!", 66), ("0", 17, "-", "Æ", 31),
    ("0", 32, "/", "æǽ", 28), ("0", 36, "/", "&", 25), ("0", 41, "/", "&", 22),
    ("r", 71, "-", "§", 28), ("r", 36, " ", "€$", 53), ("r", 56, "-", "ø", 35),
    ("r", 36, " ", "Æ", 27), ("r", 63, "-", "æǽ", 21), ("r", 60, "/", "ß", 32),
    ("r", 30, "/", "%", 35), ("r", 60, "/", "%", 22), ("r", 62, "-", "&", 21),
    ("r", 55, "-", "&", 24),
])
symbol_panels([
    ("D", 13, "/", "∝", 47), ("D", 14, "/", "∝", 46), ("D", 14, "/", "∅", 38),
    ("W", 25, "-", "∅", 23), ("i", 91, " ", "∝", 26), ("i", 40, " ", "∅", 38),
    ("A", 13, "/", "∝", 47), ("A", 14, "/", "∝", 46), ("A", 14, "/", "∅", 38),
    ("0", 27, "-", "∅", 33),
], lines=23)
assert (len(labels), len(word_pairs), len(scaled_pages)) == (143, 9, 22)
check_panels("mixed-symbols", labels, head_start, word_pairs, scaled_pages, 0, 109)

# Mixed fallback symbols and Greek letters. Check original size for
# 49 short labels, and sufficient clearance for 16 long labels.
labels, word_pairs, scaled_pages = [], [], {}
marker_panels([("W", 24, "-", "∠", 23), ("l", 116, " ", "∠", 20), ("l", 120, "-", "β", 29)])
symbol_panels([
    ("W", 26, " ", "∋", 22), ("W", 11, " ", "π", 48), ("W", 27, "-", "∆", 29),
    ("W", 28, " ", "ω", 22), ("W", 30, "-", "Œ", 15), ("l", 57, "/", "∋", 35),
    ("l", 116, "/", "∋", 20), ("l", 85, "-", "∈", 28), ("l", 89, "-", "∈", 27),
    ("l", 107, "/", "π", 28), ("l", 72, " ", "∆", 45), ("l", 106, "/", "ω", 25),
    ("l", 95, "-", "φ", 34), ("T", 41, "-", "∋", 21), ("T", 43, " ", "∈", 20),
    ("T", 30, "-", "π", 36), ("T", 46, "/", "∆", 24), ("T", 17, " ", "φ", 51),
    ("T", 39, "/", "Œ", 19), ("r", 71, " ", "∋", 23), ("r", 43, "/", "∈", 33),
    ("r", 75, " ", "π", 27), ("r", 58, "-", "∆", 39), ("r", 51, " ", "ω", 34),
    ("r", 47, "/", "φ", 42),
])
symbol_panels([
    ("W", 24, "-", "∠", 23), ("l", 116, " ", "∠", 20), ("l", 120, "-", "β", 29),
    ("l", 89, "-", "β", 41), ("T", 26, "/", "∠", 30), ("r", 60, "-", "∠", 26),
    ("r", 38, "/", "β", 53),
], lines=23)
symbol_panels([
    ("T", 33, " ", "β", 41),
], lines=24)
head_start = len(labels)
symbol_panels([
    ("W", 30, "-", "∈", 16), ("W", 27, "-", "β", 29), ("W", 15, " ", "∆", 48),
    ("W", 23, "-", "φ", 30), ("W", 30, " ", "Œ", 14), ("l", 64, " ", "∈", 27),
    ("l", 71, " ", "∈", 25), ("l", 81, "-", "π", 27), ("l", 101, "-", "ω", 18),
    ("l", 38, " ", "φ", 46), ("l", 80, "/", "Œ", 19), ("l", 84, "/", "Œ", 18),
    ("T", 45, "/", "∈", 16), ("T", 40, " ", "π", 25), ("T", 46, "/", "β", 24),
    ("T", 41, " ", "ω", 22), ("T", 17, "/", "φ", 45), ("T", 44, "-", "Œ", 15),
    ("r", 62, "-", "∈", 20), ("r", 67, "/", "π", 22), ("r", 56, "-", "β", 35),
    ("r", 57, " ", "∆", 35), ("r", 28, "-", "φ", 45), ("r", 36, " ", "Œ", 27),
])
symbol_panels([
    ("W", 27, "/", "∋", 19), ("W", 13, " ", "∠", 35), ("l", 101, "-", "∋", 17),
    ("l", 52, "/", "∠", 32), ("T", 26, " ", "∋", 31), ("T", 43, "-", "∠", 19),
    ("r", 46, "/", "∋", 28), ("r", 57, " ", "∠", 24),
], lines=23)
assert (len(labels), len(word_pairs), len(scaled_pages)) == (83, 9, 22)
check_panels("mixed-greek", labels, head_start, word_pairs, scaled_pages, 0, 49)

# Mixed progressive/sequential streams with several subsampling factors,
# component modes and quantization tables. The original JPEG bytes must survive.
jpegs = []
for i in range(360):
    buf = io.BytesIO()
    mode = ["RGB", "L", "RGB", "CMYK", "RGB"][i % 5]
    size = (i+1, 11+i%23)
    pixels = bytes((k*83 + k//31) % 256 for k in range(size[0]*size[1]))
    img = Image.frombytes("L", size, pixels).convert(mode)
    img.save(buf, "JPEG", quality=50+i%50, progressive=bool(i%2),
             subsampling=i%3)
    jpegs.append(buf.getvalue())
batch = convert("jpeg", "<table>"+"".join("<tr><td>"+tag(v) for v in jpegs)+"</table>",
                [1,360,360,360,0,0,0,0,0,0])
payload = check_biff(batch, 1, 360, 360)
assert all(v in payload for v in jpegs)
print("JPEG: 360 original sequential/progressive streams, 360 OBJ records OK")

# Compare both BIFF ClientAnchor (decode the final grid) and the Calc export.
width_cases = [2, 10, 20, 50, 256]
heights = [(439, False), (439, True), (1, False), (1, True), (491, False)]
html = ""
for n in width_cases:
    html += f"<table><tr><td colspan='{n}'>"+tag(make_image(n*70, 10))
    html += "<tr><td>FAKE-unequal" + "<td>"*(n-1) + "</table>"
for ph, mixed in heights:
    html += "<table><tr><th>"+("FAKE" if mixed else "")+tag(make_image(8, ph))
    html += "<th>"+("FAKE"*375 if ph==1 else "NEXT")+"</table>"
tiny = (1, 497)
html += "<table><tr>"+"".join("<td>"+tag(make_image(8, h)) for h in tiny)+"</table>"
merges = [(805,441,437), (532,503,0,503), (805,441,437,0,0), (1250,441,437,439)]
merged_sources = []
for group in merges:
    html += f'<table><tr><td rowspan="{len(group)-1}">'+tag(make_image(8, group[0]))
    sources = [(0, group[0])]
    for row, ph in enumerate(group[1:]):
        html += ("<tr>" if row else "")+"<td>"
        if ph:
            html += tag(make_image(8, ph))
            sources.append((row, ph))
    html += "</table>"
    merged_sources.append(sources)
for ph in (1020, 1022, 1024):
    html += "<table><tr><td>"+tag(make_image(8,16))
    html += '<tr><td rowspan="3">'+tag(make_image(8,ph))+"<td>"+tag(make_image(8,502))
    html += ("<tr><td>"+tag(make_image(8,503)))*2+"</table>"
    merged_sources.append([(0,16),(1,ph),(1,502),(2,503),(3,503)])
for prefix, lead in (("td", False), ("th", True)):
    html += "<table><tr><"+prefix+">FAKE"
    if lead:
        html += "<tr><td>"+tag(make_image(8,503))
    html += '<tr><td rowspan="3">'+tag(make_image(8,1019))+"<td>"+tag(make_image(8,503))
    html += ("<tr><td>"+tag(make_image(8,503)))*2+"</table>"
    first = 2 if lead else 1
    merged_sources.append(([(1,503)] if lead else [])+[(first,1019)]+[(first+i,503) for i in range(3)])
# The first merged picture ends in its first row. Its unused second
# row may adjust the absolute origin of the following three-row merge.
for n, lead in [(200,0), (1,2)]:
    full = tag(make_image(8,503))
    html += "<table>"+("<tr><td>"+full)*lead
    html += '<tr><td rowspan="2">'+tag(make_image(8,100))+"<td>"+full+"<tr><td>"+"A"*n
    html += '<tr><td rowspan="3">'+tag(make_image(8,1019))+"<td>"+full+("<tr><td>"+full)*2+"</table>"
    merged_sources.append([(r,503) for r in range(lead)]+[(lead,100),(lead,503),(lead+2,1019)]+
                          [(lead+r,503) for r in range(2,5)])
anchors = convert("anchors", html)
idx = -1
tiny_index = len(width_cases)+len(heights)
tiny_count = 0
for t, val in records(anchors):
    if t == 0x809 and val[2] == 16:
        idx += 1
        cols, rows = [], []
        obj = 0
    elif t == 0x7d:
        cols.append((111 * (struct.unpack_from("<H", val, 4)[0] // 256)-1)/15)
    elif t == 0x208:
        rows.append(struct.unpack_from("<H", val, 6)[0]/15)
    elif t == 0xec:
        p = val.index(b"\x00\x00\x10\xf0\x12\x00\x00\x00")+10
        c1,dx1,r1,dy1,c2,dx2,r2,dy2 = struct.unpack_from("<8H", val,p)
        x1 = sum(cols[:c1])+cols[c1]*dx1/1024
        x2 = sum(cols[:c2])+cols[c2]*dx2/1024
        y1 = sum(rows[:r1])+rows[r1]*dy1/256
        y2 = sum(rows[:r2])+rows[r2]*dy2/256
        if idx < len(width_cases):
            target = min(width_cases[idx]*70, round(sum(cols))-8)
            assert abs(x2-x1-target) <= 1, (idx,x1,x2,target)
        elif idx == tiny_index:
            ph = tiny[tiny_count]
            tiny_count += 1
            assert y2 > y1 and max(abs(y1-4),abs(y2-4-ph),abs(y2-y1-ph)) <= 1
        elif idx > tiny_index:
            row, ph = merged_sources[idx-tiny_index-1][obj]
            obj += 1
            top = sum(rows[:row])+4
            assert max(rows)<=511 and max(abs(y1-top),abs(y2-top-ph),abs(y2-y1-ph))<=1, (idx,rows,y1,y2,ph)
        else:
            ph,mixed=heights[idx-len(width_cases)]
            top=28 if mixed else 4
            assert max(abs(y1-top),abs(y2-top-ph),abs(y2-y1-ph))<=1,(idx,y1,y2,ph)
assert tiny_count == len(tiny)
calc([anchors], "xlsx")
with ZipFile(READ / "anchors.xlsx") as z:
    for i, n in enumerate(width_cases,1):
        (_, img, w, h, x, y), = drawings(z, i)
        assert abs(w-img.width) <= 1, (i,w,img.width)
    for i,(ph,mixed) in enumerate(heights,len(width_cases)+1):
        (_, img, w, h, x, y), = drawings(z, i)
        top = 28 if mixed else 4
        assert max(abs(y-top),abs(y+h-top-ph),abs(h-ph)) <= 1,(i,y,h,ph)
    pair = drawings(z, tiny_index+1)
    assert len(pair) == len(tiny)
    for ph, (_, img, w, h, x, y) in zip(tiny, pair):
        assert ph == img.height and h > 0 and max(abs(y-4),abs(y+h-4-ph),abs(h-ph)) <= 1
    for i, sources in enumerate(merged_sources, tiny_index+2):
        pictures = drawings(z, i)
        shapes = xml(z, "drawings/drawing"+str(i))
        assert len(sources)==len(pictures)==len(shapes)
        for (row, ph), (_, img, w, h, x, y), shape in zip(sources,pictures,shapes):
            assert int(shape.findtext("{*}from/{*}row"))==row and img.height==ph
            assert max(abs(y-4),abs(y+h-4-ph),abs(h-ph))<=1, (i,row,y,h,ph)
print("XLS and Calc anchors: 2/10/20/50/256 columns, tall, mixed, 1+497 px and merged rows within 1 px")

# 10,000 x 20 x 1,000. Keep the source on disk only during this test.
with tempfile.TemporaryDirectory(dir=BUILD, prefix="stress-") as tmp:
    source, dest = Path(tmp)/"FAKE.html", Path(tmp)/"FAKE.xls"
    expected = [("FAKE-%02d" % i).ljust(1000, "X") for i in range(20)]
    row = ("<tr>"+"".join("<td>"+v+"</td>" for v in expected)+"</tr>").encode()
    with source.open("wb") as f:
        f.write(b"<table>")
        for _ in range(100):
            f.write(row*100)
        f.write(b"</table>")
    proc = subprocess.run([CLI, source, dest], timeout=180, capture_output=True, text=True)
    assert proc.returncode == 0 and "10000 行" in proc.stdout, proc.stdout
    shared, count = bytearray(), 0
    reading = False
    for kind, val in records(dest):
        if kind == 0xfc:
            reading = True
            assert struct.unpack_from("<II", val) == (200000, 20)
            shared += val[8:]
        elif kind == 0x3c and reading:
            assert val[0] == 1
            shared += val[1:]
        else:
            reading = False
        if kind == 0xfd:
            r, col, xf, sid = struct.unpack("<HHHI", val)
            assert (r,col) == divmod(count,20) and sid == col
            count += 1
    assert count == 200000
    assert shared == b"".join(struct.pack("<HB", 1000, 1) + v.encode("utf-16le") for v in expected)
    print(f"Stress: {source.stat().st_size:,} bytes, 10000 x 20 x 1000, all SST and cell references OK")
