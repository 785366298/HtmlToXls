"""Replay the archived synthetic layout and PNG probes without changing any archive files."""
import base64
from collections import Counter
import csv
from pathlib import Path
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2012"
out = root / "build/audit-v2012"
out.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import (Book, colorbox, convert, diff, dims, edit, export, gridpos,
                     lib, move_x, rasterpage, words)

lib.P = out


def photo_mask(im):
    # Only the red/blue panel, excluding the dark blue header and borders.
    r, g, b = im.split()
    return ImageChops.multiply(ImageChops.lighter(r, b).point(lambda v: 255*(v >= 245)),
                               g.point(lambda v: 255*(v <= 5)))


def rows(stem):
    with (archive / (stem+"12.tsv")).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def images():
    counts = Counter()
    for row in rows("media"):
        stem, ok = row["name"], int(row["want"])
        raw = (archive / "metadata" / (stem+".html")).read_bytes()
        png = base64.b64decode(raw.split(b"base64,")[1].split(b'"')[0], validate=True)
        path, report = convert(stem, raw)
        book = Book(path)
        assert report == (1, 1, ok, ok, 1-ok, 1-ok, 0, 0, 0, 0), (stem, report)
        assert book.objs == book.media.count(png) == ok and bool(book.media) == bool(ok), stem
        text = "前后" if ok else "前[图片: FAKE]后"
        assert book.sheets[0]["cell"] == {(0, 0): text, (0, 1): "NEXT"}, stem
        counts[row["scope"] == "icc", ok, int(row["got"])] += 1
    assert counts == {(False, 1, 1): 30, (False, 0, 1): 34, (False, 0, 0): 4,
                      (True, 1, 1): 3, (True, 0, 1): 9, (True, 0, 0): 3}
    print("M4/M5 passed. Exif 38 broken (34 newly rejected), 30 intact. "
          "ICC 12 broken (9 newly rejected), 3 intact.")


def workbook(stem):
    src = archive / "layout" / (stem+".html")
    path, report = convert(stem, src.read_bytes())
    b, old = Book(path), Book(src.with_suffix(".xls"))
    assert b.strings == old.strings and b.names == old.names and b.media == old.media
    assert not report[4] and b.objs == report[2] == old.objs
    for sh, orig in zip(b.sheets, old.sheets, strict=True):
        assert sh["cell"] == orig["cell"] and sh["cell"][0, 1] == "NEXT"
    return b


def read_text(b, pdf):
    pages = list(words(pdf))
    for i, (sh, (text, _, dx, _)) in enumerate(zip(b.sheets, pages, strict=True), 1):
        assert text == sh["cell"][0, 0].replace(" ", "") and dx < 0, (pdf, i, dx)
    return pages


def pairs(stem, count, repairs):
    data = rows(stem)
    a, b = [workbook(stem+c) for c in "NH"]
    assert len(data) == len(a.sheets) == count and a.anchors == b.anchors
    books = [a, b]
    if stem in ("edge", "regression"):
        books.extend(edit(x, "shift", move_x) for x in (a, b))
    pdfs = export(books)
    pages = [read_text(x, pdf) for x, pdf in zip(books, pdfs)]
    changes, fixed, shifted = [], 0, 0
    with (out / (stem+".tsv")).open("w", encoding="utf-8") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow(["page", "glyph", "lines", "oldPixels", "pixels", "shiftPixels"])
        for i, (r, s, t) in enumerate(zip(data, a.sheets, b.sheets, strict=True), 1):
            assert all(s[k] == t[k] for k in ("width", "height", "xf"))
            x, y = s["cell"][0, 0], t["cell"][0, 0]
            assert [p for p in zip(x, y, strict=True) if p[0] != p[1]] == [("N", "H")]
            first, second = [rasterpage(p, i) for p in pdfs[:2]]
            px, box = diff(first, second)
            assert px >= 65, (stem, i, px)
            old = int(r.get("delta", r.get("pixels")))
            fixed += old < 65
            moved = None
            if int(r.get("img", 0)):
                mask = photo_mask(first)
                photo = mask.getbbox()
                assert box[3] < photo[1], (stem, i, box, photo)
                if len(books) == 4:
                    left, right = [rasterpage(p, i) for p in pdfs[2:]]
                    moved, _ = diff(left, right)
                    assert pages[0][i-1] == pages[2][i-1] and photo_mask(left).getbbox()[0] > photo[2]
                    assert ImageChops.difference(first, second).tobytes() == ImageChops.difference(left, right).tobytes()
                    header = r["role"] == "th"
                    ink = left.convert("L").point(lambda v: 255*(v > 200 if header else v < 125))
                    assert not ImageChops.multiply(mask, ink).getbbox(), (stem, i)
                    shifted += 1
            changes.append(px)
            writer.writerow([i, r["glyph"], pages[0][i-1][1], old, px, moved])
    assert fixed == repairs
    print(f"{stem} passed. {count} pairs, {fixed} repaired, {min(changes)}–{max(changes)} pixels at 144 dpi, "
          f"{shifted} shifted controls.")


def panels():
    b = workbook("size12")
    pdf, = export([b])
    xlsx, = export([b], "xlsx")
    assert len(b.anchors) == 60
    errors, gaps, repaired = [], [], 0
    with ZipFile(xlsx) as z, (out / "panels.tsv").open("w", encoding="utf-8") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow("page glyph n lines width height calcW calcH gap error".split())
        for i, (r, obs) in enumerate(zip(rows("size"), read_text(b, pdf), strict=True), 1):
            x, y, right, end = gridpos(b.sheets[i-1], b.anchors[i-1])
            cw, ch = dims(z, i)
            box, pixels = colorbox(rasterpage(pdf, i, 96))
            gap = box[1]-obs[3]
            err = max(abs(right-x-96), abs(end-y-232), abs(cw-96), abs(ch-232))
            assert gap > 0 and obs[1] == int(r["lines"]), (i, gap, obs[1])
            if obs[1] <= 13:
                assert err <= 1 and pixels >= 95*230, (i, err, pixels)
                repaired += float(r["err"]) > 1
                errors.append(err)
                gaps.append(gap)
            else:
                assert obs[1] >= 23 and 0 < end-y < 231 and 0 < ch < 231, (i, ch)
            writer.writerow([i, r["glyph"], r["n"], obs[1], right-x, end-y, cw, ch, gap, err])
    assert len(errors) == 37 and repaired == 11
    print(f"L1 passed. 37 full panels (11 repaired), max XLS/Calc error {max(errors):.5f} px, "
          f"min gap {min(gaps):.5f} px. 23 scaled controls with positive gaps.")


if __name__ == "__main__":
    images()
    panels()
    for case in [("circle", 38, 18), ("regression", 18, 15), ("edge", 108, 21),
                 ("tail", 154, 2), ("wrap", 72, 0)]:
        pairs(*case)
    side = workbook("side12")
    pdf, = export([side])
    obs = read_text(side, pdf)
    assert len(obs) == len(side.anchors) == 192
    assert all(photo_mask(rasterpage(pdf, i, 96)).getbbox()[1] > page[3] for i, page in enumerate(obs, 1))
    assert not list(out.rglob(".htmltoxls-*"))
    print("192 mixed body/header pages with independent NEXT and positive gaps.")
