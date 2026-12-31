"""Re-run the archived synthetic image and layout probes against the current CLI and fresh Calc exports."""
import base64
from collections import Counter
import csv
from pathlib import Path
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2014/mirror/extra"
out = root / "build/audit-v2014"
out.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import Book, convert, dims, export, gridpos, lib, rasterpage, words

lib.P = out


def rows(name):
    with (archive / name).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def images():
    counts = Counter()

    def check(folder, stem, ok):
        data = (archive / folder / (stem+".html")).read_bytes()
        png = base64.b64decode(data.split(b"base64,")[1].split(b'"')[0], validate=True)
        path, report = convert(stem, data)
        b = Book(path)
        assert report == (1, 1, ok, ok, 1-ok, 1-ok, 0, 0, 0, 0), (stem, report)
        assert b.objs == len(b.anchors) == b.media.count(png) == ok and bool(b.media) == bool(ok), stem
        assert b.sheets[0]["cell"] == {(0, 0): "前后" if ok else "前[图片: FAKE]后", (0, 1): "NEXT"}, stem
        counts[ok] += 1

    repaired = Counter()
    for row in rows("meta14.tsv"):
        ok = int(row["valid"])
        check("meta14", row["name"], ok)
        if not ok and int(row["embedded"]):
            repaired[row["scope"]] += 1
    assert counts == {0: 189, 1: 116}
    assert repaired == {"composite": 16, "duplicate": 5, "payload": 12, "color": 1}
    check("color14", "sig-fake", 1)
    check("color14", "sig-rTRC", 0)
    for mode in ("L", "LA", "RGB", "RGBA"):
        for space in ("GRAY", "RGB"):
            check("color14", mode+"-"+space, int(mode.startswith("L") == (space == "GRAY")))
    assert counts == {0: 194, 1: 121}
    print("M1-M4 passed. 315 PNGs, 194 broken and 121 originals intact. "
          "16 composite, 5 duplicate + isolated pair, 12 truncated, gray pilot + 8 color combinations checked.")


def widths():
    path, _ = convert("width", (archive / "book14/width.html").read_bytes())
    sheet, = Book(path).sheets
    assert sheet["cell"] == {(0, i): ch*20 for i, ch in enumerate("ＭＷW@%M")}
    assert sheet["width"] == [44, 44, 41, 41, 41, 33]
    print("L2 passed. Six COLINFO widths and cell strings unchanged.")


def layout(stem, pages):
    source = archive / "layout" / (stem+".html")
    path, report = convert(stem, source.read_bytes())
    b, old = Book(path), Book(source.with_suffix(".xls"))
    assert len(b.sheets) == pages and b.objs == old.objs == report[2] and not report[4]
    assert b.names == old.names and b.strings == old.strings and b.media == old.media
    pdf, = export([b])
    printed = list(words(pdf))
    for i, (sh, prev, obs) in enumerate(zip(b.sheets, old.sheets, printed, strict=True), 1):
        assert sh["cell"] == prev["cell"] and sh["cell"][0, 1] == "NEXT", i
        assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[2] < 0, i
    return b, pdf, printed


def panel_mask(image):
    # The panel has red and blue halves. Exclude the blue header and grid.
    r, g, b = image.split()
    return ImageChops.subtract(ImageChops.add(r, b), g).point(lambda v: 255*(v >= 230))


def panels():
    b, pdf, printed = layout("extra14", 230)
    xlsx, = export([b], "xlsx")
    fixed, errors, gaps, scaled = [], [], [], []
    with ZipFile(xlsx) as z, (out / "panels.tsv").open("w", encoding="utf-8") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow("page tag glyph n m sep lines width height calcW calcH error gap pixels repaired".split())
        cases = zip(rows("extra14.tsv"), b.sheets, b.anchors, printed, strict=True)
        for i, (row, sh, anchor, obs) in enumerate(cases, 1):
            assert i == int(row["page"]) and obs[1] == int(row["lines"]), i
            x, y, right, end = gridpos(sh, anchor)
            w, h = right-x, end-y
            cw, ch = dims(z, i)
            err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
            mask = panel_mask(rasterpage(pdf, i, 96))
            gap = mask.getbbox()[1]-obs[3]
            pixels = mask.histogram()[255]
            assert gap > 0, (i, gap)
            gaps.append(gap)
            repair = obs[1] == 12 and float(row["err"]) > 1
            if obs[1] == 12:
                assert err <= 1 and pixels >= 94*230, (i, err, pixels)
                errors.append(err)
                if repair:
                    assert pixels > 3*int(row["pixels"]), i
                    fixed.append((err, gap))
            elif obs[1] in (23, 24):
                assert 0 < h < 231 and 0 < ch < 231, i
                scaled.append(gap)
            else:
                assert obs[1] in (16, 17), i
            writer.writerow([i, row["tag"], row["glyph"], row["n"], row["m"], row["sep"],
                             obs[1], w, h, cw, ch, err, gap, pixels, int(repair)])
    assert (len(errors), len(fixed), len(scaled)) == (149, 44, 77)
    print(f"L1 passed. 44 repaired, max XLS/Calc error {max(e for e, _ in fixed):.5f} px, "
          f"min gap {min(g for _, g in fixed):.5f} px. 149 full panels, max error {max(errors):.5f} px. "
          f"77 long controls scaled. Text and NEXT intact on 230 pages, min gap {min(gaps):.5f} px.")


def letters():
    b, pdf, printed = layout("letters14", 144)
    pixels, gaps = [], []
    cases = rows("letters14.tsv")
    assert len(cases) == 72
    for j, row in enumerate(cases):
        i = 2*j+1
        left, right = b.sheets[i-1:i+1]
        assert int(row["page"]) == i and left["height"] == right["height"]
        labels = (s["cell"][0, 0] for s in (left, right))
        assert [(x, y) for x, y in zip(*labels, strict=True) if x != y] == [("N", "H")]
        a, ref = (rasterpage(pdf, page, 144) for page in (i, i+1))
        delta = ImageChops.difference(a, ref).convert("L")
        pixels.append(sum(delta.histogram()[1:]))
        if int(row["pic"]):
            top = panel_mask(a).getbbox()[1]
            assert delta.getbbox() and delta.getbbox()[3] <= top, i
            gaps.append(top*2/3-printed[i-1][3])
    assert min(pixels) >= 65 and min(gaps) > 0
    print(f"L1 tails passed. 72 N/H pairs, min {min(pixels)} changed pixels, min gap {min(gaps):.5f} px.")


if __name__ == "__main__":
    images()
    widths()
    panels()
    letters()
