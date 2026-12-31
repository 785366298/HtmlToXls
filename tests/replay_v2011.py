"""Replay the archived synthetic HTML with the current CLI.

Use fixed expectations for the classifications and layout checks.
Write all new workbooks, exports and measurements under build/.
"""
import base64
import csv
from pathlib import Path
import subprocess
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2011"
output = root / "build/audit-v2011"
output.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import (Book, colorbox, convert, diff, dims, export, gridpos,
                     lib, panel, rasterpage, words)

lib.P = output


def rows(name):
    with (archive / (name+".tsv")).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def images():
    exif = rows("exif11")
    extra = [r for r in exif if r["scope"] != "prior"]
    assert len(exif) == 170 and len(extra) == 92
    assert sum(r["want"] == "0" for r in extra) == 58
    other = rows("bytes11")
    assert len(other) == 54
    for folder, data, left, right in [("exif-cases", exif, "左", "右"), ("bytes", other, "前", "后")]:
        for r in data:
            stem = r["name"]
            ok = int(r["want"]) if "want" in r else int(r["expect"] == "ok")
            limit = int(r.get("expect") == "limit")
            html = (archive / folder / (stem+".html")).read_bytes()
            raw = base64.b64decode(html.split(b"base64,")[1].split(b'"')[0], validate=True)
            path, counts = convert(stem, html)
            b = Book(path)
            assert counts == (1, 1, ok, ok, 1-ok, 1-ok-limit, 0, 0, 0, limit), (stem, counts)
            assert b.objs == b.media.count(raw) == ok and bool(b.media) == bool(ok), stem
            text = left + ("" if ok else "[图片: FAKE]") + right
            assert b.sheets[0]["cell"] == {(0, 0): text, (0, 1): "NEXT"}, stem
    print("M1 and M4 passed. 170 Exif (58 new broken, 34 new valid), 54 byte cases including 4 truncated ICC profiles.")


def workbook(folder, stem):
    src = archive / folder / (stem+".html")
    path, counts = convert(stem, src.read_bytes())
    b = Book(path)
    original = Book(src.with_suffix(".xls"))
    assert b.strings == original.strings and b.names == original.names
    assert b.media == original.media and counts[2] == b.objs == original.objs
    for s, old in zip(b.sheets, original.sheets, strict=True):
        assert s["cell"] == old["cell"] and s["cell"][0, 1] == "NEXT"
    return b


def text(b, pdf):
    pages = list(words(pdf))
    for i, (s, (txt, _, dx, _)) in enumerate(zip(b.sheets, pages, strict=True), 1):
        expected = s["cell"][0, 0].replace(" ", "")
        assert dx < 0, (pdf, i, dx)
        if txt != expected and "ༀ" in expected:
            # bbox sometimes collapses adjacent Tibetan syllables.
            raw = subprocess.check_output(["pdftotext", "-raw", "-f", str(i), "-l", str(i),
                                           pdf, "-"], text=True, timeout=15)
            txt = "".join(raw.split()).replace("NEXT", "")
        assert txt == expected, (pdf, i, txt, expected)
    return pages


def pairs(folder, stems, count):
    a, b = [workbook(folder, s) for s in stems]
    assert len(a.sheets) == count and a.anchors == b.anchors
    pdfs = export([a, b])
    for book, pdf in zip([a, b], pdfs):
        text(book, pdf)
    changes = []
    for i, (s, t) in enumerate(zip(a.sheets, b.sheets, strict=True), 1):
        assert all(s[k] == t[k] for k in ("width", "height", "xf"))
        x, y = s["cell"][0, 0], t["cell"][0, 0]
        assert [p for p in zip(x, y, strict=True) if p[0] != p[1]] == [("N", "H")]
        first, second = [rasterpage(pdf, i) for pdf in pdfs]
        pixels, box = diff(first, second)
        assert pixels >= 65, (folder, i, pixels)
        if folder == "wrap" and i % 3 == 2:
            r, g, blue = first.split()
            photo = ImageChops.multiply(ImageChops.lighter(r, blue).point(lambda v: 255*(v >= 245)),
                                         g.point(lambda v: 255*(v <= 5)))
            assert box[3] < photo.getbbox()[1], (i, box)
        changes.append(pixels)
    print(f"{folder} passed. {count} pairs, {min(changes)} to {max(changes)} changed pixels at 144 dpi.")


def panels():
    b = workbook("panels", "short")
    data = [r for r in rows("sizescreen") if int(r["lines"]) <= 13 and float(r["height"]) < 231]
    assert len(data) == b.objs == 113 and b.media.count(panel(96, 232)) == 1
    pdf, = export([b])
    xlsx, = export([b], "xlsx")
    measurements = []
    with ZipFile(xlsx) as z:
        for i, (r, obs) in enumerate(zip(data, text(b, pdf), strict=True), 1):
            assert obs[1] == int(r["lines"])
            x, y, right, end = gridpos(b.sheets[i-1], b.anchors[i-1])
            cw, ch = dims(z, i)
            box, pixels = colorbox(rasterpage(pdf, i, 96))
            gap = box[1]-obs[3]
            error = max(abs(right-x-96), abs(end-y-232), abs(cw-96), abs(ch-232))
            assert error <= 1 and gap > 0 and pixels >= 95*230, (i, error, gap, pixels)
            measurements.append((i, r["glyph"], r["n"], right-x, end-y, cw, ch, pixels, error, gap))
    with (output / "panels.tsv").open("w", encoding="utf-8") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow("page glyph n width height calcWidth calcHeight pixels maxError gap".split())
        writer.writerows(measurements)
    print(f"L1 passed. 113/113 full panels, max XLS/Calc error {max(r[-2] for r in measurements):.5f} px, "
          f"min gap {min(r[-1] for r in measurements):.5f} px.")


if __name__ == "__main__":
    images()
    pairs("tails", ["tail-END", "tail-EHD"], 56)
    pairs("wrap", ["wrap-N", "wrap-H"], 42)
    panels()
    assert not list(output.rglob(".htmltoxls-*"))
