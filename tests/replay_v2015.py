"""Recheck the archived synthetic image and wrap probes with the current CLI."""
import base64
from collections import Counter
import csv
from pathlib import Path
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2015/mirror/extra"
out = root / "build/audit-v2015"
out.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import Book, convert, dims, gridpos, lib, rasterpage, words
from calc_export import export

lib.P = out


def rows(stem, archive=archive):
    with (archive / (stem + ".tsv")).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def image(folder, name, ok, unsupported=0, *, archive=archive):
    src = (archive / folder / (name + ".html")).read_bytes()
    path, report = convert(name, src)
    book = Book(path)
    assert report == (1, 1, ok, ok, 1-ok, 1-ok-unsupported, 0, 0, unsupported, 0), (name, report)
    assert book.objs == len(book.anchors) == ok and bool(book.media) == bool(ok), name
    assert book.sheets[0]["cell"] == {(0, 0): "前后" if ok else "前[图片: FAKE]后", (0, 1): "NEXT"}, name
    if ok:
        if folder == "gif15":
            raw = (archive / folder / (name + ".png")).read_bytes()
        else:
            raw = base64.b64decode(src.split(b"base64,")[1].split(b'"')[0], validate=True)
        assert book.media.count(raw) == 1, name


def images():
    counts, fixed = Counter(), Counter()
    for row in rows("meta15"):
        ok = int(row["expected"])
        image("media15", row["name"], ok)
        counts[ok] += 1
        if not ok and int(row["embedded"]):
            fixed[row["scope"]] += 1
    assert counts == {0: 81, 1: 50}
    assert fixed == {"thumbnail": 4, "UTF16": 6, "legacy": 7, "iTXt": 6}
    print("M1-M4 passed. 131 PNGs, 81 broken and 50 originals intact. Repaired", dict(fixed))
    for name in ("plain", "empty", "A", "B", "bad-index", "bad-length"):
        image("gif15", name, int(name in ("plain", "empty")), int(name in ("A", "B")))
    print("M5 passed. 2 unsupported text drawings, 2 broken GIFs, 2 unchanged PNG conversions.")


def panels(stem, expected, *, archive=archive, out=out, intermediate=(17,)):
    src = archive / "layout" / (stem + ".html")
    path, report = convert(stem, src.read_bytes())
    book, old = Book(path), Book(src.with_suffix(".xls"))
    assert book.names == old.names and book.strings == old.strings and book.media == old.media
    assert len(book.sheets) == book.objs == old.objs == report[2] and report[4] == 0
    pdf, = export([path], "pdf", out / "calc", timeout=480)
    xlsx, = export([path], "xlsx", out / "calc", timeout=480)
    cases = zip(rows(stem, archive), book.sheets, old.sheets, book.anchors, words(pdf), strict=True)
    errors, gaps, long, fixed = [], [], [], []
    with ZipFile(xlsx) as z, (out / (stem + ".tsv")).open("w", encoding="utf-8") as f:
        emit = csv.writer(f, delimiter="\t").writerow
        emit("page tag glyph n m sep lines width height calcW calcH error gap repaired".split())
        for i, (row, sh, prev, anchor, obs) in enumerate(cases, 1):
            assert sh["cell"] == prev["cell"] and sh["cell"][0, 1] == "NEXT", i
            assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[2] < 0, i
            assert i == int(row["page"]) and obs[1] == int(row["lines"]), (i, obs[1], row)
            x, y, right, bottom = gridpos(sh, anchor)
            w, h = right-x, bottom-y
            cw, ch = dims(z, i)
            err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
            red, green, blue = rasterpage(pdf, i, 96).split()
            mask = ImageChops.subtract(ImageChops.add(red, blue), green).point(lambda v: 255*(v >= 230))
            gap = mask.getbbox()[1] - obs[3]
            assert gap > 0, (i, gap)
            gaps.append(gap)
            repair = obs[1] <= 13 and float(row["err"]) > 1
            if obs[1] <= 13:
                assert err <= 1, (i, err, row)
                errors.append(err)
                if repair:
                    assert mask.histogram()[255] > 3*int(row["pixels"]), i
                    fixed.append(gap)
            elif obs[1] >= 23:
                assert 0 < h < 231 and 0 < ch < 231, i
                long.append(i)
            else:
                assert obs[1] in intermediate, i
            emit([i, row["tag"], row["glyph"], row["n"], row["m"], row["sep"], obs[1],
                  w, h, cw, ch, err, gap, int(repair)])
    assert (len(gaps), len(errors), len(fixed), len(long)) == expected
    repaired_gap = f", min repaired gap {min(fixed):.5f} px" if fixed else ""
    print(f"L1 {stem} passed. {len(gaps)} pages, {len(errors)} full size, {len(fixed)} repaired, "
          f"{len(long)} long controls scaled. Max XLS/Calc error {max(errors):.5f} px, "
          f"min gap {min(gaps):.5f} px{repaired_gap}.")


if __name__ == "__main__":
    images()
    panels("latin15", (216, 160, 100, 56))
    panels("extra15", (300, 79, 0, 209))
