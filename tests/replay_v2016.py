"""Reconvert the original synthetic probes. Only the baseline expectations come from the archive."""
from collections import Counter
from zipfile import ZipFile

from PIL import ImageChops

from replay_v2015 import (Book, convert, dims, export, gridpos, image, lib, panels,
                          rasterpage, root, rows, words)

archive = root / "audit-scratch-v2016/mirror/extra"
out = lib.P = root / "build/audit-v2016"
out.mkdir(exist_ok=True)


def images():
    counts = Counter()
    for row in rows("media16", archive):
        scope, name = row["scope"], row["name"]
        if scope == "M5":  # GIF text probes from the preceding audit
            continue
        ok = int(row["want"] == "ok")
        image("media16", name, ok, archive=archive)
        if scope in ("IFD-JPEG", "IFD-strip", "ICC-type"):
            counts[scope, ok] += 1
    assert counts == {("IFD-JPEG", 0): 8, ("IFD-JPEG", 1): 2, ("IFD-strip", 0): 8,
                      ("IFD-strip", 1): 2, ("ICC-type", 0): 12, ("ICC-type", 1): 4}
    print("M1–M3 passed. 28 placeholders with no media, object or anchor and 8 intact originals.", dict(counts))


def narrow(stem, pairs, *, archive=archive, out=out, folder="layout"):
    src = archive / folder / (stem+".html")
    path, report = convert(stem, src.read_bytes())
    book, old = Book(path), Book(src.with_suffix(".xls"))
    assert book.strings == old.strings and book.media == old.media
    assert book.objs == old.objs == report[2] == 2*sum(bool(h) for _, h in pairs) and not report[4]
    pdf, = export([path], "pdf", out / "calc")
    xlsx, = export([path], "xlsx", out / "calc")
    obs = list(words(pdf))
    assert len(obs) == len(book.sheets) == len(old.sheets) == 2*len(pairs)
    anchor = 0
    with ZipFile(xlsx) as z:
        for k, (runs, ph) in enumerate(pairs):
            pics, gaps, texts = [], [], []
            for i in (2*k, 2*k+1):
                sheet = book.sheets[i]
                assert sheet["cell"] == old.sheets[i]["cell"] and sheet["cell"][0, 1] == "NEXT"
                assert sheet["height"] == book.sheets[2*k]["height"]
                texts.append(sheet["cell"][0, 0])
                text, lines, edge, bottom = obs[i]
                assert text == texts[-1].replace(" ", "") and lines == runs and edge < 0
                pics.append(rasterpage(pdf, i+1, 144))
                if ph:
                    red, green, blue = pics[-1].split()
                    mask = ImageChops.subtract(ImageChops.add(red, blue), green).point(lambda v: 255*(v >= 230))
                    gaps.append(mask.getbbox()[1]/1.5-bottom)
                    assert gaps[-1] > 0, (stem, i, gaps)
                    a = book.anchors[anchor]
                    if i % 2:
                        assert a == book.anchors[anchor-1]
                    x, y, right, lower = gridpos(sheet, a)
                    anchor += 1
                    cw, ch = dims(z, anchor)
                    if ph == 96:
                        assert max(abs(n-96) for n in (right-x, lower-y, cw, ch)) <= 1
                    else:
                        assert 0 < lower-y < 231 and 0 < ch < 231
            assert [(a, b) for a, b in zip(*texts, strict=True) if a != b] == [("N", "H")]
            delta = ImageChops.difference(*pics).convert("L")
            pixels = sum(delta.histogram()[1:])
            assert pixels >= 65, (stem, k, pixels)
            print(f"{stem} {runs} lines, image height {ph}, changed pixels {pixels}, gaps {[round(g,5) for g in gaps]}")


def layout():
    narrow("lines16", [(18, 0), (18, 96), (24, 0), (24, 96)])
    narrow("letters16", [(24, 232)])
    panels("wrap16td", (186, 141, 49, 45), archive=archive, out=out)
    panels("wrap16th", (186, 150, 57, 36), archive=archive, out=out)


if __name__ == "__main__":
    images()
    layout()
