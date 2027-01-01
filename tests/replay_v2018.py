"""Reconvert the archived synthetic inputs and check fresh Calc output."""
from collections import Counter
import csv
from zipfile import ZipFile

from PIL import ImageChops

from replay_v2015 import Book, convert, dims, export, gridpos, image, lib, rasterpage, root, rows, words
from replay_v2016 import narrow
from base208 import edit, move_x

archive = root / "audit-scratch-v2018/mirror/extra"
out = lib.P = root / "build/audit-v2018"
out.mkdir(exist_ok=True)


def media():
    results, fixed = Counter(), Counter()
    for row in rows("media18", archive):
        ok = int(row["expected"] == "ok")
        image("media18", row["case"], ok, archive=archive)
        results[ok] += 1
        if row["expected"] != row["got"]:
            fixed[row["group"]] += 1
    assert fixed == {"missing": 2, "bkpt": 6, "lumi": 6}
    for order in ("le", "be"):
        for mode in ("complete", "offset", "length", "none"):
            ok = int(mode == "complete")
            image("noimage18", order+"-"+mode, ok, archive=archive)
            results[ok] += 1
    assert results == {0: 62, 1: 38}
    print("100 PNGs: 62 broken, 38 originals intact. Checked placeholders, counts, media, OBJ and anchors.")


def illustrated(stem, archive=archive, folder="layout"):
    src = archive / folder / (stem+".html")
    path, report = convert(stem, src.read_bytes())
    book, old = Book(path), Book(src.with_suffix(".xls"))
    assert book.names == old.names and book.strings == old.strings and book.media == old.media
    assert len(book.sheets) == book.objs == old.objs == report[2] and not report[4]
    for sh, original in zip(book.sheets, old.sheets, strict=True):
        assert sh["cell"] == original["cell"] and sh["cell"][0, 1] == "NEXT"
    return book


def box(im):
    r, g, b = im.split()
    mask = ImageChops.subtract(ImageChops.add(r, b), g).point(lambda v: 255*(v >= 230))
    return mask.getbbox()


def boundaries():
    cases = rows("boundary18", archive)
    assert len(cases) == 457
    books = [illustrated("boundary"+str(i)) for i in range(0, len(cases), 140)]
    files = [b.f for b in books]
    pdfs = export(files, "pdf", out / "calc", timeout=480)
    sheets = export(files, "xlsx", out / "calc", timeout=480)
    gaps, errors, restored, regressions, long = [], [], [], [], []
    with (out / "boundary.tsv").open("w", encoding="utf-8") as f:
        emit = csv.writer(f, delimiter="\t").writerow
        emit("case lines width height calcW calcH gap restored".split())
        for book, pdf, sheet in zip(books, pdfs, sheets, strict=True):
            with ZipFile(sheet) as z:
                for i, (sh, a, obs) in enumerate(zip(book.sheets, book.anchors, words(pdf), strict=True), 1):
                    k = len(gaps)
                    row = cases[k]
                    assert int(row["index"]) == k and int(row["lines"]) == obs[1], (k, obs[1])
                    assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[2] < 0, k
                    x, y, right, bottom = gridpos(sh, a)
                    w, h = right-x, bottom-y
                    cw, ch = dims(z, i)
                    gap = box(rasterpage(pdf, i, 96))[1]-obs[3]
                    assert gap > 0, (k, gap)
                    gaps.append(gap)
                    if obs[1] <= 14:
                        err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
                        assert err <= 1, (k, err)
                        if obs[1] <= 13:
                            errors.append(err)
                            if float(row["h"]) < 231:
                                restored.append(k)
                                if float(row["prevh"]) >= 231:
                                    regressions.append(k)
                    else:
                        assert obs[1] in (23, 24) and 0 < h < 231 and 0 < ch < 231, (k, h, ch)
                        long.append(k)
                    emit([k, obs[1], w, h, cw, ch, gap, int(k in restored)])
    assert (len(gaps), len(errors), len(long)) == (457, 337, 85)
    assert restored == [int(r["case"]) for r in rows("scaled18", archive)] and len(restored) == 49
    assert regressions == [134, 201, 213, 216, 219, 222]
    print(f"457 pages: 337 short (49 restored including all 6 regressions), 35 intermediate, "
          f"85 scaled long. Max short XLS/Calc error {max(errors):.5f} px, min gap {min(gaps):.5f} px.")


def occlusion(stem="long18", count=66, *, archive=archive, out=out, folder="layout"):
    book = illustrated(stem, archive, folder)
    moved = edit(book, "right", move_x)
    assert moved.sheets == book.sheets and len(book.sheets) == count
    for a, b in zip(book.anchors, moved.anchors, strict=True):
        assert [y-x for x, y in zip(a, b)] == [0, 600, 0, 0, 0, 600, 0, 0]
    pdf, control = export([book.f, moved.f], "pdf", out / "calc", timeout=480)
    printed = list(words(pdf))
    assert printed == list(words(control))
    for i, (sh, row, obs) in enumerate(zip(book.sheets, rows(stem, archive), printed, strict=True), 1):
        assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[1] == int(row["lines"]) and obs[2] < 0
        normal, shifted = (rasterpage(p, i, 144) for p in (pdf, control))
        x, y, end, bottom = box(normal)
        left, top, _, lower = box(shifted)
        assert end < left and (y, bottom) == (top, lower) and y/1.5 > obs[3]
        # Look for exposed black body text or white header text inside the old footprint.
        r, g, b = shifted.crop((x+3, y+3, end-3, bottom-3)).split()
        if row["role"] == "td":
            ink = sum(ImageChops.lighter(r, ImageChops.lighter(g, b)).histogram()[:40])
        else:
            ink = sum(ImageChops.darker(r, ImageChops.darker(g, b)).histogram()[216:])
        assert ink == 0, (stem, i, ink)
    print(f"{count} long pages: moving the image horizontally exposed no text at 144 dpi.")


if __name__ == "__main__":
    media()
    for h in (0, 96, 232):
        pairs = [(int(r["lines"]), h) for r in rows("pixels18", archive)
                 if r["mode"] == "v18" and int(r["height"]) == h]
        assert len(pairs) == 9
        narrow("delta"+str(h), pairs, archive=archive, out=out)
    occlusion()
    boundaries()
