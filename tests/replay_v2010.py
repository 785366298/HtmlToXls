"""Replay the fixed audit inputs with the current build. Run with python3 -B.

Keep all new files in build/. This optional check uses the archived BIFF
reader and rendering helpers, never an old converter or a regenerated case.
"""
import base64
import csv
from itertools import groupby
from pathlib import Path
import subprocess
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2010"
output = root / "build/audit-v2010"
output.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import (Book, colorbox, convert, diff, dims, edit, export, gridpos,
                     lib, move_x, panel, rasterpage, words)

lib.P = output


def rows(name):
    with (archive / (name+".tsv")).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def workbook(folder, stem):
    src = archive / folder / (stem+".html")
    path, counts = convert(stem, src.read_bytes())
    book, old = Book(path), Book(src.with_suffix(".xls"))
    assert book.strings == old.strings and book.names == old.names
    assert book.media == old.media and counts[2] == book.objs == old.objs
    for a, b in zip(book.sheets, old.sheets, strict=True):
        assert a["cell"] == b["cell"] and a["cell"][0, 1] == "NEXT"
    return book


def exif():
    data = rows("exif10")
    assert len(data) == 176 and sum(r["want"] != r["current"] for r in data) == 70
    for r in data:
        stem, ok = r["name"], int(r["want"])
        html = (archive / "exif-cases" / (stem+".html")).read_bytes()
        png = base64.b64decode(html.split(b"base64,")[1].split(b'"')[0], validate=True)
        path, counts = convert(stem, html)
        b = Book(path)
        assert counts == (1, 1, ok, ok, 1-ok, 1-ok, 0, 0, 0, 0), stem
        assert b.objs == ok and b.media.count(png) == ok and bool(b.media) == bool(ok), stem
        text = "左右" if ok else "左[图片: FAKE]右"
        assert b.sheets[0]["cell"] == {(0, 0): text, (0, 1): "NEXT"}, stem
    assert sum(int(r["want"]) for r in data) == 52
    print("M1 passed. 70 misses closed, 124 broken counted in place, 52 original PNGs retained.")


def check_text(book, pdf):
    obs = list(words(pdf))
    for i, (s, (txt, lines, dx, bottom)) in enumerate(zip(book.sheets, obs, strict=True), 1):
        expected = s["cell"][0, 0].replace(" ", "")
        assert dx < 0, (pdf, i, dx)
        if txt != expected and expected[5] in "⸼꜠":
            # Overlaid glyphs are collapsed by bbox extraction.
            raw = subprocess.check_output(["pdftotext", "-raw", "-f", str(i), "-l", str(i),
                                           pdf, "-"], text=True, timeout=15)
            assert raw.split() in ([expected, "NEXT"], ["FAKE--END", expected[5:-4], "NEXT"])
        else:
            assert txt == expected, (pdf, i, txt, expected)
    return obs


def photo_mask(pic):
    # As in wrap10 and ink10, exclude the dark blue header fill.
    r, g, blue = pic.split()
    return ImageChops.multiply(ImageChops.lighter(r, blue).point(lambda v: 255*(v >= 245)),
                               g.point(lambda v: 255*(v <= 5)))


def pairs(folder, stems, name, count, misses):
    first, second = [workbook(folder, stem) for stem in stems]
    assert first.anchors == second.anchors
    for a, b in zip(first.sheets, second.sheets, strict=True):
        assert all(a[k] == b[k] for k in ("width", "height", "xf"))
    data = rows(name)
    key = "pixels" if folder == "tails" else "delta"
    assert len(data) == len(first.sheets) == count and sum(r[key] == "0" for r in data) == misses
    pdfs = export([first, second])
    for b, pdf in zip([first, second], pdfs):
        check_text(b, pdf)
    changes = []
    for i, r in enumerate(data, 1):
        a, b = [rasterpage(pdf, i) for pdf in pdfs]
        pixels, box = diff(a, b)
        assert pixels >= 65, (name, i, pixels)
        if r.get("img") == "96":
            assert box[3] < photo_mask(a).getbbox()[1], (name, i, box)
        changes.append(pixels)
    print(f"{name} passed. {count} pairs, invisible {misses} -> 0, "
          f"{min(changes)} to {max(changes)} changed pixels at 144 dpi.")


def tall():
    b = workbook("tall", "tall-orig")
    moved = edit(b, "shift", move_x)
    assert moved.sheets == b.sheets and len(b.sheets) == 13
    pdf, control = export([b, moved])
    obs = check_text(b, pdf)
    assert obs == check_text(moved, control)
    gaps = []
    for i, (_, lines, _, bottom) in enumerate(obs, 1):
        pic = rasterpage(pdf, i)
        photo = photo_mask(pic)
        gap = photo.getbbox()[1]/1.5-bottom
        assert gap > 0, (i, gap)
        gaps.append(gap)
        ink = rasterpage(control, i).convert("L").point(lambda v: 255*(v < 32))
        assert not ImageChops.multiply(ink, photo).getbbox(), i
        x, y, right, end = gridpos(b.sheets[i-1], b.anchors[i-1])
        if lines <= 13:
            assert max(abs(right-x-96), abs(end-y-232)) <= 1
        else:
            assert lines in (23, 24) and end-y < 231
    print(f"M3 tall passed. 13 unchanged-text controls, no hidden ink, min gap {min(gaps):.2f} px.")


def panels():
    b = workbook("panels", "short")
    data = [r for r in rows("panels10") if r["variant"] == "210"]
    assert len(data) == b.objs == 144 and b.media.count(panel(96, 232)) == 1
    pdf, = export([b])
    xlsx, = export([b], "xlsx")
    measurements = []
    with ZipFile(xlsx) as z:
        for i, (r, obs) in enumerate(zip(data, check_text(b, pdf), strict=True), 1):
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
    print(f"L1 passed. 144/144 full panels, max XLS/Calc error {max(r[-2] for r in measurements):.5f} px, "
          f"min gap {min(r[-1] for r in measurements):.5f} px.")


def screens(name, count):
    data = rows(name)
    assert len(data) == count
    reused = 0
    for stem, group in groupby(data, key=lambda r: r["file"]):
        b = workbook("cases", stem)
        # Only regenerate the PDF when the actual BIFF workbook changed.
        if b.f.read_bytes() == (archive / "cases" / b.f.name).read_bytes():
            pdf = archive / "cases/calc" / (stem+".pdf")
            reused += len(b.sheets)
        else:
            pdf, = export([b])
        for i, (r, obs) in enumerate(zip(group, check_text(b, pdf), strict=True)):
            if name == "tailscreen":
                continue
            x, y, right, end = gridpos(b.sheets[i], b.anchors[i])
            assert obs[1] == int(r["lines"]) and y+90 > obs[3], (stem, i+1, obs, y)
            if name == "sizescreen" and obs[1] <= 13:
                assert max(abs(right-x-96), abs(end-y-232)) <= 1, (stem, i+1)
    print(f"{name} passed. {count} pages, {reused} reused from byte-identical workbooks.")


if __name__ == "__main__":
    exif()
    pairs("tails", ["tail-END", "tail-EHD"], "tail10", 50, 15)
    pairs("wrap", ["wrap-N", "wrap-H"], "wrap10", 42, 12)
    tall()
    panels()
    screens("tailscreen", 1658)
    screens("flowscreen", 464)
    screens("sizescreen", 228)
    assert not list(output.rglob(".htmltoxls-*"))
