"""Reconvert the archived synthetic PNG and layout probes with the current CLI."""
from collections import Counter
import csv
from zipfile import ZipFile

from replay_v2015 import dims, export, gridpos, image, lib, rasterpage, root, rows, words
from replay_v2016 import narrow
from replay_v2018 import box, illustrated, occlusion

archive = root / "audit-scratch-v2020/mirror/extra"
out = lib.P = root / "build/audit-v2020"
out.mkdir(exist_ok=True)


def media():
    counts, fixed = Counter(), Counter()
    for row in rows("media20", archive):
        ok = int(row["expected"])
        image("media20", row["case"], ok, archive=archive)
        counts[ok] += 1
        if not ok and int(row["v20"]):
            fixed[row["group"]] += 1
    assert counts == {0: 74, 1: 32} and fixed == {"YCbCr": 20, "ICC": 18}
    print(f"106 PNGs: 74 broken with placeholders and no media, OBJ or anchors, 32 intact. Fixed {dict(fixed)}.")


def boundaries():
    cases = rows("scan20", archive)
    assert len(cases) == 288
    books = [illustrated(f"batch{i}", archive, "mix") for i in range(0, len(cases), 96)]
    files = [b.f for b in books]
    pdfs = export(files, "pdf", out / "calc", timeout=480)
    sheets = export(files, "xlsx", out / "calc", timeout=480)
    gaps, errors, restored, covered = [], [], [], []
    totals = Counter()
    with (out / "boundary.tsv").open("w", encoding="utf-8") as f:
        emit = csv.writer(f, delimiter="\t").writerow
        emit("case role lines width height calcW calcH gap previous".split())
        for book, pdf, sheet in zip(books, pdfs, sheets, strict=True):
            with ZipFile(sheet) as z:
                for i, (sh, anchor, obs) in enumerate(zip(book.sheets, book.anchors, words(pdf), strict=True), 1):
                    k = len(gaps)
                    row = cases[k]
                    text, lines, edge, bottom = obs
                    assert int(row["id"]) == k and int(row["lines"]) == lines, (k, lines)
                    assert text == sh["cell"][0, 0].replace(" ", "") and edge < 0, k
                    x, y, right, lower = gridpos(sh, anchor)
                    w, h = right-x, lower-y
                    cw, ch = dims(z, i)
                    gap = box(rasterpage(pdf, i, 96))[1]-bottom
                    assert gap > 0, (k, gap)
                    totals[lines] += 1
                    gaps.append(gap)
                    if lines <= 13:
                        err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
                        assert err <= 1, (k, err)
                        errors.append(err)
                        if float(row["h"]) < 231:
                            restored.append(k)
                    else:
                        assert lines in (23, 24) and 0 < h < 231 and 0 < ch < 231, (k, h, ch)
                        if float(row["h"]) >= 231:
                            covered.append(k)
                    emit([k, row["role"], lines, w, h, cw, ch, gap, row["status"]])
            print(f"Checked {len(gaps)} pages")
    assert totals == {12: 165, 13: 43, 23: 67, 24: 13}
    assert restored == [int(r["id"]) for r in rows("small20", archive)] and len(restored) == 49
    assert covered == [int(r["id"]) for r in rows("cover20", archive)] and len(covered) == 16
    print(f"288 pages: 208 full size (49 restored), 80 scaled (16 previously obscured). "
          f"Max XLS/Calc error {max(errors):.5f} px, min gap {min(gaps):.5f} px.")


if __name__ == "__main__":
    media()
    narrow("delta20", [(17, h) for h in (0, 96, 232) for _ in range(3)], archive=archive, out=out, folder="mix")
    occlusion("cover20", 16, archive=archive, out=out, folder="mix")
    boundaries()
