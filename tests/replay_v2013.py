"""Replay the archived synthetic inputs with the current CLI and fresh Calc exports."""
import base64
from collections import Counter
import csv
from pathlib import Path
import sys
from zipfile import ZipFile

from PIL import ImageChops

root = Path(__file__).resolve().parents[1]
archive = root / "audit-scratch-v2013/mirror/extra"
out = root / "build/audit-v2013"
out.mkdir(exist_ok=True)
sys.path.insert(0, str(root / "audit-scratch-v208"))
from base208 import Book, convert, dims, export, gridpos, lib, rasterpage, words

lib.P = out


def rows(name):
    with (archive / name).open(encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def misplaced():
    seed, _ = convert("seed", (root / "samples/synthetic.html").read_bytes())
    old = seed.read_bytes()
    for i in range(3):
        for where in ("table", "group", "row"):
            stem = f"{where}-{i}"
            original = (archive / "paths" / (stem+".html")).read_bytes()
            src = out / (stem+".html")
            src.write_bytes(original)
            for force in (False, True):
                dst = out / (stem+".xls")
                if force:
                    dst.write_bytes(old)
                else:
                    dst.unlink(missing_ok=True)
                code, msg = lib.run(src, dst, *(["--force"] if force else []))
                assert code == 1 and "img" in msg and "单元格" in msg, (stem, force, msg)
                assert src.read_bytes() == original and not list(out.glob(".htmltoxls-*"))
                assert (dst.read_bytes() == old if force else not dst.exists()), (stem, force)
        stem = f"cell-{i}"
        path, report = convert(stem, (archive / "paths" / (stem+".html")).read_bytes())
        b = Book(path)
        ok = int(i == 0)
        assert report == (1, 1, ok, ok, 1-ok, 0, int(i == 1), int(i == 2), 0, 0)
        assert b.objs == len(b.anchors) == ok and bool(b.media) == bool(ok)
        assert b.sheets[0]["cell"] == {(0, 0): "A" if ok else "A[图片: FAKE]", (0, 1): "NEXT"}
    print("H1 passed. 18/18 rejected, inputs and prior XLS intact, no new or temporary files. "
          "3 in-cell controls passed.")


def images():
    totals, repaired = Counter(), Counter()
    for row in rows("media13.tsv"):
        name, ok = row["name"], int(row["expect"])
        data = (archive / "media" / (name+".html")).read_bytes()
        png = base64.b64decode(data.split(b"base64,")[1].split(b'"')[0], validate=True)
        path, report = convert(name, data)
        b = Book(path)
        assert report == (1, 1, ok, ok, 1-ok, 1-ok, 0, 0, 0, 0), (name, report)
        assert b.objs == len(b.anchors) == b.media.count(png) == ok and bool(b.media) == bool(ok), name
        assert b.sheets[0]["cell"] == {(0, 0): "前后" if ok else "前[图片: FAKE]后", (0, 1): "NEXT"}, name
        totals[ok] += 1
        if not ok and int(row["embedded"]):
            repaired[row["set"]] += 1
    assert totals == {0: 106, 1: 40}
    assert repaired == {"value": 22, "gamma": 6, "undefined": 10, "trc": 18, "curve": 6}
    print("M1/M2/M3 passed. 146 PNGs, 106 broken (22+16 Exif and 24 ICC newly rejected), "
          "40 originals intact. Counts, objects, media, placeholders and NEXT verified.")


def panels():
    src = archive / "layout/mix13.html"
    path, report = convert("mix13", src.read_bytes())
    b, old = Book(path), Book(src.with_suffix(".xls"))
    assert report == (116, 116, 116, 1, 0, 0, 0, 0, 0, 0)
    assert b.names == old.names and b.strings == old.strings and b.media == old.media
    assert b.objs == len(b.anchors) == 116
    pdf, = export([b])
    xlsx, = export([b], "xlsx")
    errors, gaps, repairs, scaled = [], [], [], []
    with ZipFile(xlsx) as z, (out / "panels.tsv").open("w", encoding="utf-8") as f:
        writer = csv.writer(f, delimiter="\t")
        writer.writerow("page tag glyph n lines width height calcW calcH error gap pixels repaired".split())
        cases = zip(rows("full13.tsv"), b.sheets, old.sheets, b.anchors, words(pdf), strict=True)
        for i, (row, sh, orig, anchor, obs) in enumerate(cases, 1):
            assert i == int(row["page"]) and sh["cell"] == orig["cell"]
            assert sh["cell"][0, 1] == "NEXT" and obs[2] < 0
            assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[1] == int(row["lines"]), i
            x, y, right, end = gridpos(sh, anchor)
            w, h = right-x, end-y
            cw, ch = dims(z, i)
            err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
            # The blue header and the red/blue seam both defeat single-channel tests.
            r, g, blue = rasterpage(pdf, i, 96).split()
            mask = ImageChops.subtract(ImageChops.add(r, blue), g).point(lambda v: 255*(v >= 230))
            gap = mask.getbbox()[1]-obs[3]
            pixels = mask.histogram()[255]
            assert gap > 0, (i, gap)
            fixed = int(row["changed"])
            if obs[1] in (12, 13):
                assert err <= 1 and pixels >= 94*230, (i, err, pixels)
                errors.append(err)
                gaps.append(gap)
                if fixed:
                    assert pixels > 3*int(row["oldPixels"]) and float(row["oldError"]) > 1
                    repairs.append((err, gap))
            else:
                assert not fixed and obs[1] in (23, 24) and 0 < h < 231 and 0 < ch < 231, i
                scaled.append(gap)
            writer.writerow([i, row["tag"], row["glyph"], row["n"], obs[1], w, h, cw, ch,
                             err, gap, pixels, fixed])
    assert (len(errors), len(repairs), len(scaled)) == (86, 13, 30)
    print(f"L1 passed. 13 repaired, max XLS/Calc error {max(e for e, _ in repairs):.5f} px, "
          f"min gap {min(g for _, g in repairs):.5f} px. 86 full panels, max error {max(errors):.5f} px, "
          f"min gap {min(gaps):.5f} px. 30 scaled controls, min gap {min(scaled):.5f} px.")


if __name__ == "__main__":
    misplaced()
    images()
    panels()
