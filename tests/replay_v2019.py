"""Replay the archived mixed layout and metadata probes with fresh XLS, PDF and XLSX output."""
from collections import Counter
import csv
from zipfile import ZipFile

from replay_v2015 import dims, export, gridpos, image, lib, rasterpage, root, rows, words
from replay_v2016 import narrow
from replay_v2018 import box, illustrated, occlusion

archive = root / "audit-scratch-v2019/mirror/extra"
out = lib.P = root / "build/audit-v2019"
out.mkdir(exist_ok=True)


def media():
    counts, fixed = Counter(), Counter()
    for folder in ("media19", "rgb19"):
        for row in rows(folder, archive):
            ok = int(row["expected"])
            image(folder, row["name"], ok, archive=archive)
            counts[ok] += 1
            if not ok and int(row["v19"]):
                fixed[row.get("group", "rgb")] += 1
    assert counts == {0: 66, 1: 36} and fixed == {"jpeg-shape": 16, "icc-desc": 12, "rgb": 8}
    print(f"102 PNGs: 66 broken with placeholders and no media, OBJ or anchors, 36 intact. Fixed {dict(fixed)}.")


def boundaries():
    cases = rows("scan19", archive)
    assert len(cases) == 600
    books = [illustrated(f"mix19-{i}", archive) for i in range(0, len(cases), 100)]
    files = [b.f for b in books]
    pdfs = export(files, "pdf", out / "calc", timeout=480)
    sheets = export(files, "xlsx", out / "calc", timeout=480)
    gaps, errors, restored, covered, regressions = [], [], [], [], []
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
                    if lines <= 14:
                        err = max(abs(w-96), abs(h-232), abs(cw-96), abs(ch-232))
                        assert err <= 1, (k, err)
                        errors.append(err)
                        if float(row["height"]) < 231:
                            restored.append(k)
                            if float(row["oldheight"]) >= 231:
                                regressions.append(k)
                    else:
                        assert lines in (23, 24) and 0 < h < 231 and 0 < ch < 231, (k, h, ch)
                        if float(row["height"]) >= 231:
                            covered.append(k)
                    emit([k, row["role"], lines, w, h, cw, ch, gap, row["status"]])
            print(f"Checked {len(gaps)} pages")
    assert totals == {12: 336, 13: 107, 14: 3, 23: 121, 24: 33}
    assert restored == [int(r["case"]) for r in rows("allsmall19", archive)] and len(restored) == 109
    assert regressions == [45, 129, 131, 140, 141, 281, 284, 291, 292, 330, 331, 480, 481]
    assert covered == [int(r["case"]) for r in rows("alllong19", archive)] and len(covered) == 16
    print(f"600 pages: 446 full size (109 restored including all 13 regressions), 154 scaled "
          f"(16 previously obscured). Max XLS/Calc error {max(errors):.5f} px, min gap {min(gaps):.5f} px.")


if __name__ == "__main__":
    media()
    narrow("delta19", [(17, h) for h in (0, 96, 232) for _ in range(3)], archive=archive, out=out)
    occlusion("alllong19", 16, archive=archive, out=out)
    boundaries()
