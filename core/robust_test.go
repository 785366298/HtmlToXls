package core

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func malformed() []string {
	return []string{
		"", "\xff", "<table>", "<table><tr><td>missing</th></tr></table>", "<table></tr></table>",
		"<table><caption>A</caption><caption>B</caption></table>", "<textarea>FAKE</textarea>" + tableOf("ok"),
		"<table><tr> <td a='<'></table>", "<table><tr><td\vcolspan=3>A</table>",
		"<table><tr><td colspan='0'></table>", "<table><tr><td rowspan='-1'></table>",
		"<table><tr><td colspan='&amp;#50;'></table>", "<table><tr><td colspan=257></table>",
		"<table><tr><td rowspan=65537></table>", "<table><tbody><tr><td rowspan=2></tbody></table>",
		"<table><tr><td>A<td rowspan=2>B<tr><td colspan=2>C</table>",
		tableOf("<script/>"), tableOf("<style>x</style/>"), tableOf("<script>1</script FAKE>"),
		tableOf("<svg><script><![CDATA[</script></svg>"), tableOf("<svg><foreignObject><style/></foreignObject></svg>"),
		tableOf("<!-->"), tableOf("<!--->"), tableOf("<!--unclosed"), tableOf("<!--x--!>"), tableOf("<!--x<!--a-->-->"),
		tableOf("<![CDATA[x"), tableOf("<!FAKE>"), tableOf("<p x='bad>"), tableOf("<b></i>"), tableOf("</b>"),
		tableOf(strings.Repeat("😀", 16384)), "<table>" + strings.Repeat("<tr>", 65537) + "</table>",
		`<!DOCTYPE html PUBLIC "x><table><tr><td>LOST</table>">` + tableOf("Y"),
		`<!DOCTYPE html SYSTEM 'x><table><tr><td>LOST</table>'>` + tableOf("Y"),
		`<!DOCTYPE html PUBLIC 'x' "y>z">` + tableOf("Y"),
		`<!DOCTYPE htmlSYSTEM "FAKE">` + tableOf("Y"), `<!DOCTYPE htmlPUBLIC 'FAKE'>` + tableOf("Y"),
		`<table><tr><td colspan="&#4294967346;">A<td>B</table>`,
		`<table><tr><td rowspan="&#x100000032;">A<td>B</table>`,
		"<table><title>BAD</title><tr><td>A</table>",
		"<table><caption><title>BAD</title></caption><tr><td>A</table>",
		"<title>DOC</title><table><tr><title>FAKE</title><td>A</table>",
		tableOf("A<table><tbody><title>BAD</title><tr><td>X</table>B"),
		"<table><tr><待填/><td>NEXT</table>",
		tableOf("A<中文>B<td>NEXT</中文>"),
	}
}
func TestRejectAndProtect(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "FAKE.html"), filepath.Join(dir, "FAKE.xls")
	write := func(p, s string) {
		t.Helper()
		if e := os.WriteFile(p, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(dst, "OLD")
	missing := filepath.Join(dir, "missing.xls")
	bad := malformed()
	for i, s := range bad {
		write(src, s)
		if _, e := Convert(src, missing, false, nil); e == nil {
			t.Fatalf("accepted #%d without an existing target", i)
		}
		if _, e := os.Stat(missing); !errors.Is(e, os.ErrNotExist) {
			t.Fatalf("unexpected output for #%d: %v", i, e)
		}
		if _, e := Convert(src, dst, true, nil); e == nil {
			t.Fatalf("accepted #%d", i)
		}
		b, e := os.ReadFile(dst)
		if e != nil || string(b) != "OLD" {
			t.Fatal("old output lost")
		}
	}
	t.Logf("%d malformed inputs rejected twice, no new file, existing target intact", len(bad))
	write(src, tableOf("OK"))
	if _, e := Convert(src, dst, false, nil); e == nil {
		t.Fatal("overwrite")
	}
	if _, e := Convert(dst, dst, true, nil); e == nil {
		t.Fatal("same file")
	}
	if _, e := Convert(src, dst, true, nil); e != nil {
		t.Fatal(e)
	}
	same := filepath.Join(dir, "link.xls")
	if e := os.Link(src, same); e != nil {
		t.Fatal(e)
	}
	if _, e := Convert(src, same, true, nil); e == nil {
		t.Fatal("same inode")
	}
	dst = filepath.Join(dir, "new.xls")
	if _, e := Convert(src, dst, false, nil); e != nil {
		t.Fatal(e)
	}
	fail := errors.New("injected short write")
	if e := publish(dst, true, func(w io.WriteSeeker) error { w.Write([]byte("PARTIAL")); return fail }); !errors.Is(e, fail) {
		t.Fatal(e)
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, ".htmltoxls-*")); len(entries) != 0 {
		t.Fatal(entries)
	}
	if e := publish(dst, false, func(w io.WriteSeeker) error { return nil }); e == nil {
		t.Fatal("commit race")
	}
	b, e := os.ReadFile(dst)
	if e != nil || !bytes.HasPrefix(b, []byte{208, 207, 17, 224, 161, 177, 26, 225}) {
		t.Fatal("old output lost")
	}
}

type faultWriter struct{ remaining int }

func (w *faultWriter) Write(p []byte) (int, error) {
	n := min(w.remaining, len(p))
	w.remaining -= n
	if n < len(p) {
		return n, io.ErrShortWrite
	}
	return n, nil
}
func (w *faultWriter) Seek(n int64, _ int) (int64, error) { return n, nil }
func TestWriteFailure(t *testing.T) {
	b := parsed(t, tableOf(strings.Repeat("A", 32767)))
	for _, n := range []int{0, 500, 4096, 65536} {
		if err := b.Write(&faultWriter{n}); !errors.Is(err, io.ErrShortWrite) {
			t.Fatal(n, err)
		}
	}
}
func TestMutate(t *testing.T) {
	orig, e := os.ReadFile("../samples/synthetic.html")
	if e != nil {
		t.Fatal(e)
	}
	rng := rand.New(rand.NewSource(23))
	ok := 0
	for i := 0; i < 200; i++ {
		data := bytes.Clone(orig)
		for k := rng.Intn(6) + 1; k > 0; k-- {
			j := rng.Intn(len(data))
			switch rng.Intn(3) {
			case 0:
				data[j] = byte(rng.Intn(256))
			case 1:
				data = append(data[:j], data[j+1:]...)
			case 2:
				data[j] = '<'
			}
		}
		if b, e := Parse(string(data)); e == nil {
			if e = b.Write(&faultWriter{1 << 24}); e != nil {
				t.Fatal(e)
			}
			ok++
		}
	}
	t.Logf("200 mutations, %d converted, %d rejected", ok, 200-ok)
}
func TestStress(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	var buf strings.Builder
	for sheet := 0; sheet < 2; sheet++ {
		buf.WriteString("<table>")
		for i := 0; i < 50000; i++ {
			fmt.Fprintf(&buf, "<tr><td>FAKE-%d-%05d<td>中文😀<td>0000", sheet, i)
		}
		buf.WriteString("</table>")
	}
	b := parsed(t, buf.String())
	if b.Report.Rows != 100000 || b.Sheets[1].Rows[49999][0].Text != "FAKE-1-49999" {
		t.Fatal("row loss")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "stress.xls")
	if err := publish(dest, false, b.Write); err != nil {
		t.Fatal(err)
	}
	data, e := os.ReadFile(dest)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Contains(data, wide(nil, "FAKE-1-49999")) || le.Uint32(data[72:]) == 0 {
		t.Fatalf("expected extended FAT, size=%d", len(data))
	}
	t.Logf("100000 rows, 300000 cells, %d bytes", len(data))
}
func tagged(kind string, d []byte) string {
	return "<img alt='FAKE&#133;' src='data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(d) + "'>"
}
func chunk(kind string, b []byte) []byte {
	d := be.AppendUint32(nil, uint32(len(b)))
	d = append(d, kind...)
	d = append(d, b...)
	return be.AppendUint32(d, crc32.ChecksumIEEE(d[4:]))
}

func TestPNGExifAndSuggestedPalette(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	p := buf.Bytes()
	checkChunks := func(name string, data []byte, good bool) {
		t.Helper()
		raw := bytes.Join([][]byte{p[:33], data, p[33:]}, nil)
		b := parsed(t, tableOf("A"+tagged("png", raw)+"B"))
		cell := b.Sheets[0].Rows[0][0]
		if good {
			if b.Report != (Report{Sheets: 1, Rows: 1, Embedded: 1, Media: 1}) || cell.Text != "AB" ||
				len(cell.images) != 1 || !bytes.Equal(cell.images[0].data, raw) {
				t.Errorf("%s: expected original PNG, got %+v, %q", name, b.Report, cell.Text)
			}
		} else if b.Report != (Report{Sheets: 1, Rows: 1, Broken: 1}) || cell.Text != "A[图片: FAKE…]B" || len(cell.images) != 0 {
			t.Errorf("%s: expected placeholder, got %+v, %q", name, b.Report, cell.Text)
		}
	}
	check := func(name, kind string, data []byte, good bool) {
		t.Helper()
		checkChunks(name, chunk(kind, data), good)
	}
	for _, order := range []binary.ByteOrder{le, be} {
		// One TIFF directory entry. Up to four bytes live in the entry itself.
		entry := func(tag, typ uint16, count uint32, value []byte, offset int) []byte {
			d := make([]byte, 26)
			copy(d, "II")
			if order == be {
				copy(d, "MM")
			}
			order.PutUint16(d[2:], 42)
			order.PutUint32(d[4:], 8)
			order.PutUint16(d[8:], 1)
			order.PutUint16(d[10:], tag)
			order.PutUint16(d[12:], typ)
			order.PutUint32(d[14:], count)
			if offset == 0 {
				copy(d[18:22], value)
				return d
			}
			order.PutUint32(d[18:], uint32(offset))
			return append(append(d, make([]byte, offset-len(d))...), value...)
		}
		for _, v := range []uint16{0, 1, 8, 9} {
			val := make([]byte, 2)
			order.PutUint16(val, v)
			check("orientation", "eXIf", entry(0x112, 3, 1, val, 0), v == 1 || v == 8)
		}
		pair := make([]byte, 4)
		order.PutUint16(pair, 1)
		order.PutUint16(pair[2:], 8)
		orientation := entry(0x112, 3, 1, pair, 0)
		desc := entry(0x10e, 2, 2, []byte("A\x00"), 0)
		two := func(a, b []byte) []byte {
			d := bytes.Join([][]byte{a[:22], b[10:]}, nil)
			order.PutUint16(d[8:], 2)
			return d
		}
		check("sorted", "eXIf", two(desc, orientation), true)
		check("unsorted", "eXIf", two(orientation, desc), false)
		check("conflict", "eXIf", two(orientation, entry(0x112, 3, 1, pair[2:], 0)), false)
		check("duplicate", "eXIf", two(orientation, orientation), false)
		inside := entry(0x10e, 2, 6, nil, 0)
		order.PutUint32(inside[18:], 14)
		check("inside IFD", "eXIf", inside, false)
		for _, tag := range []uint16{0x132, 0x9003, 0x9004} {
			date := []byte("2024:05:06 07:08:09\x00")
			check("date", "eXIf", entry(tag, 2, 20, date, 26), true)
			check("unknown date", "eXIf", entry(tag, 2, 20, []byte("    :  :     :  :  \x00"), 26), true)
			check("impossible date", "eXIf", entry(tag, 2, 20, []byte("2024:02:30 07:08:09\x00"), 26), false)
			check("short date", "eXIf", entry(tag, 2, 2, []byte("A\x00"), 0), false)
			check("date type", "eXIf", entry(tag, 7, 20, date, 26), false)
			date[4] = '-'
			check("date syntax", "eXIf", entry(tag, 2, 20, date, 26), false)
		}
		child := func(fields []byte) []byte {
			return entry(0x8769, 4, 1, fields[8:], 26)
		}
		check("version", "eXIf", child(entry(0x9000, 7, 4, []byte("0232"), 0)), true)
		check("short version", "eXIf", child(entry(0x9000, 7, 1, []byte("0"), 0)), false)
		check("version type", "eXIf", child(entry(0x9000, 1, 4, []byte("0232"), 0)), false)
		check("version digits", "eXIf", child(entry(0x9000, 7, 4, []byte("FAKE"), 0)), false)
		check("nested duplicate", "eXIf", child(two(desc, desc)), false)
		for _, count := range []uint32{0, 2, 0xffffffff} {
			check("orientation count", "eXIf", entry(0x112, 3, count, pair, 0), false)
		}
		check("orientation type", "eXIf", entry(0x112, 4, 1, pair, 0), false)
		check("zero count", "eXIf", entry(0x10e, 2, 0, nil, 0), false)
		check("odd offset", "eXIf", entry(0x10e, 2, 6, []byte("FAKE!\x00"), 27), false)
		for _, v := range []string{"A\x00", "AB", "FAKE!\x00", "FAKE!!"} {
			offset := 0
			if len(v) > 4 {
				offset = 26
			}
			check("ASCII terminator", "eXIf", entry(0x10e, 2, uint32(len(v)), []byte(v), offset), v[len(v)-1] == 0)
		}
	}
	for _, depth := range []byte{8, 16} {
		palette := append([]byte("FAKE\x00"), depth)
		check("empty palette", "sPLT", palette, false)
		record := make([]byte, 4*int(depth)/8+2)
		record[0] = 255
		record[len(record)-1] = 1
		palette = append(palette, record...)
		check("short palette", "sPLT", palette[:len(palette)-1], false)
		check("zero channels", "sPLT", palette, true)
		check("zero frequency", "sPLT", append(palette, make([]byte, len(record))...), true)
		first := chunk("sPLT", palette)
		second := bytes.Clone(palette)
		second[len(second)-1] = 0
		checkChunks("duplicate name", append(first, chunk("sPLT", second)...), false)
		second[0] = 'f'
		checkChunks("distinct names", append(first, chunk("sPLT", second)...), true)
	}
	checkChunks("duplicate across depths", append(chunk("sPLT", append([]byte("A\x00\x08"), make([]byte, 6)...)),
		chunk("sPLT", append([]byte("A\x00\x10"), make([]byte, 10)...))...), false)
	check("text NUL", "tEXt", []byte("FAKE\x00A\x00B"), false)
}

func TestImages(t *testing.T) {
	var buf bytes.Buffer
	im := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White, color.Black})
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	p := bytes.Clone(buf.Bytes())
	buf.Reset()
	im.SetColorIndex(0, 0, 1)
	if err := gif.Encode(&buf, im, nil); err != nil {
		t.Fatal(err)
	}
	g := buf.Bytes()
	add := func(b []byte, i int, new []byte) []byte { return bytes.Join([][]byte{b[:i], new, b[i:]}, nil) }
	plain := []byte{0x21, 1, 12, 0, 0, 0, 0, 2, 0, 2, 0, 1, 1, 0, 1, 0}
	app := []byte{0x21, 255, 11, 'F', 'A', 'K', 'E', '0', '0', '0', '0', '0', '0', '0', 0}
	gce := []byte{0x21, 0xf9, 4, 1, 0, 0, 1, 0}
	for _, x := range [][]byte{plain, app, gce, append(bytes.Clone(gce), plain...)} {
		if _, status := checkGIF(add(g, 19, x), &imageBudget{}); status != gifSingle {
			t.Fatal("valid GIF rejected")
		}
	}
	plain[13] = 2
	app[2] = 10
	app = append(app[:13], 0)
	gce[6] = 2
	bad := []string{}
	for _, x := range [][]byte{plain, app, gce, append(bytes.Clone(gce), gce...)} {
		bad = append(bad, tagged("gif", add(g, 19, x)))
	}
	for _, x := range [][]byte{
		chunk("eXIf", []byte("notExif")), chunk("zTXt", []byte("key\x00\x00\x78\x9c\x03")),
		chunk("iTXt", []byte("a\x00\x01\x00\x00\x00\x78\x9c")),
		chunk("iCCP", []byte("a\x00\x00\x78\x9c")), chunk("sRGB", []byte{4}),
		chunk("pHYs", []byte{1}), chunk("tIME", make([]byte, 7)), chunk("sBIT", []byte{1, 0, 1}),
		chunk("gAMA", make([]byte, 4)), chunk("p1Xs", nil), chunk("tRNS", nil),
	} {
		bad = append(bad, tagged("png", add(p, 33, x)))
	}
	for i, tag := range bad {
		b := parsed(t, tableOf("A"+tag+"B"))
		if b.Report.Broken != 1 || b.Report.Media != 0 || b.Sheets[0].Rows[0][0].Text != "A[图片: FAKE…]B" {
			t.Fatal(i, b.Report)
		}
	}
	imageTag := tagged("png", p)
	b := parsed(t, tableOf(strings.Repeat(imageTag, 9))+tableOf(imageTag+tagged("gif", g)+"<img><img src=FAKE><img src=data:image/svg+xml,FAKE>"))
	if b.Report != (Report{Sheets: 2, Rows: 2, Embedded: 10, Media: 2, Limit: 1, Missing: 1, External: 1, Unsupported: 1}) {
		t.Fatal(b.Report)
	}
}

func TestLimitsAndMalformedMedia(t *testing.T) {
	var buf bytes.Buffer
	pm := image.NewPaletted(image.Rect(0, 0, 8, 7), color.Palette{color.White, color.Black})
	if e := png.Encode(&buf, pm); e != nil {
		t.Fatal(e)
	}
	item := tagged("png", buf.Bytes())
	group := "<table>" + strings.Repeat("<tr><td>"+item, 501) + "</table>"
	b := parsed(t, group+group+tableOf(item))
	if b.Report.Embedded != 1000 || b.Report.Media != 1 || b.Report.Limit != 3 {
		t.Fatal(b.Report)
	}
	buf.Reset()
	if e := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{pm, pm}, Delay: []int{0, 0}}); e != nil {
		t.Fatal(e)
	}
	b = parsed(t, tableOf(tagged("gif", buf.Bytes())))
	if b.Report.Unsupported != 1 || b.Report.Media != 0 {
		t.Fatal(b.Report)
	}
	var img bytes.Buffer
	if e := png.Encode(&img, image.NewGray(image.Rect(0, 0, 2001, 2000))); e != nil {
		t.Fatal(e)
	}
	b = parsed(t, tableOf(tagged("png", img.Bytes())+tagged("gif", make([]byte, perFile+1))))
	if b.Report.Limit != 2 {
		t.Fatal(b.Report)
	}
}

func TestJPEGSegments(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 15, 11)), nil); err != nil {
		t.Fatal(err)
	}
	good := buf.Bytes()
	insert := func(seg ...byte) []byte { return bytes.Join([][]byte{good[:2], seg, good[2:]}, nil) }
	for _, v := range [][]byte{good, insert(255, 204, 0, 4, 0, 0x10), insert(255, 254, 0, 3, 1)} {
		if b := parsed(t, tableOf(tagged("jpeg", v))); b.Report.Embedded != 1 {
			t.Fatal(b.Report)
		}
	}
	malformed := [][]byte{insert(255, 204, 0, 4, 0, 0x01), insert(255, 204, 0, 4, 0x10, 64), insert(255, 219, 0, 2), insert(255, 200, 0, 2),
		good[:len(good)-1], append(bytes.Clone(good[:len(good)-2]), 0, 255, 217)}
	for _, mark := range []byte{0xc0, 0xda, 0xdb, 0xc4} {
		pos := bytes.Index(good, []byte{255, mark})
		if pos < 0 {
			t.Fatal(mark)
		}
		bad := bytes.Clone(good)
		switch mark {
		case 0xc0:
			bad[pos+11] = 0
		case 0xda:
			bad[pos+6] = 0x33
		case 0xdb:
			bad[pos+5] = 0
		case 0xc4:
			bad[pos+21] = 12
		}
		malformed = append(malformed, bad)
	}
	for i, d := range malformed {
		b := parsed(t, tableOf(tagged("jpeg", d)))
		if b.Report.Broken != 1 || b.Report.Media != 0 {
			t.Fatal(i, b.Report)
		}
	}
}
func TestLayoutAndNames(t *testing.T) {
	b := parsed(t, "<title> :? </title><h1> 'FAKE:😀' </h1><table><tr><td>A<td><td>B<tr><td colspan=2 rowspan=0><td>C</table>")
	if e := b.Write(&faultWriter{1 << 20}); e != nil {
		t.Fatal(e)
	}
	s := b.Sheets[0]
	if s.Name != "FAKE😀" || s.widths[1] != 4 || s.widths[0] < 8 || s.widths[2] < 8 {
		t.Fatal(s.Name, s.widths[:3])
	}
	if _, e := Parse("<table><tr>FAKE</table>"); e == nil {
		t.Fatal("stray text")
	}
}
