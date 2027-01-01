"""Reconvert the archived synthetic probes, using the current CLI and fresh Calc exports."""
import base64
from collections import Counter

from replay_v2015 import Book, convert, export, image, lib, panels, root, rows, words
from replay_v2016 import narrow

archive = root / "audit-scratch-v2017/mirror/extra"
out = lib.P = root / "build/audit-v2017"
out.mkdir(exist_ok=True)


def media():
    counts = Counter()
    for row in rows("media17", archive):
        name, want = row["case"], row["want"]
        if want == "limit":
            path, report = convert(name, (archive / "media17" / (name+".html")).read_bytes())
            assert report == (1, 1, 0, 0, 1, 0, 0, 0, 0, 1), name
            b = Book(path)
            assert b.sheets[0]["cell"] == {(0, 0): "前[图片: FAKE]后", (0, 1): "NEXT"}
            assert not (b.media or b.objs or b.anchors)
        else:
            image("media17", name, int(want == "ok"), archive=archive)
        counts[row["group"], want] += 1
    assert counts == {("JPEG", "ok"): 4, ("JPEG", "broken"): 6, ("JPEG", "limit"): 2,
                      ("strips", "ok"): 10, ("strips", "broken"): 44,
                      ("ICC-XYZ", "ok"): 2, ("ICC-XYZ", "broken"): 8,
                      ("ICC-text", "ok"): 5, ("ICC-text", "broken"): 5}
    print("Exif and ICC: intact bytes or placeholders, counts and objects verified.", dict(counts))

    src = (archive / "leak17/leak.html").read_bytes()
    path, report = convert("leak", src)
    assert report == (1, 1, 1, 1, 10, 10, 0, 0, 0, 0), report
    b = Book(path)
    raw = base64.b64decode(src.rsplit(b"base64,", 1)[1].split(b'"')[0], validate=True)
    assert b.objs == len(b.anchors) == b.media.count(raw) == 1
    assert b.sheets[0]["cell"] == {(0, 0): "[图片]"*5, (0, 1): "[图片]"*5, (0, 2): "", (0, 3): "NEXT"}
    print("Budget: 10 broken PNGs, 1 intact GOOD, no limit placeholders.")


def layout():
    path, report = convert("mixed17", (archive / "layout/mixed17.html").read_bytes())
    b = Book(path)
    pdf, = export([path], "pdf", out / "calc")
    assert len(b.sheets) == 111 and not report[4]
    for sh, obs, row in zip(b.sheets, words(pdf), rows("side17", archive), strict=True):
        assert sh["cell"][0, 1] == "NEXT" and obs[2] < 0
        assert obs[0] == sh["cell"][0, 0].replace(" ", "") and obs[1] == int(row["lines"])
        assert sh["height"][0] >= obs[1]*16, row
    print("M3: 111 mixed-width cases with room for every printed line.")
    narrow("pixels17", [(17, 0)]*2, archive=archive, out=out)
    narrow("inside17", [(lines, h) for lines in (17, 23) for h in (96, 232)]*2, archive=archive, out=out)
    panels("scan17td", (144, 84, 13, 56), archive=archive, out=out, intermediate=(14,))
    panels("scan17th", (144, 90, 19, 51), archive=archive, out=out, intermediate=(14,))


if __name__ == "__main__":
    media()
    layout()
