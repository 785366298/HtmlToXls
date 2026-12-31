package core

import (
	"bytes"
	"compress/zlib"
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

func publish(path string, force bool, write func(io.WriteSeeker) error) error {
	t, err := PrepareOutput(path)
	if err != nil {
		return err
	}
	defer t.Close()
	return t.publish(force, write, nil)
}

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
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 31, 17))); err != nil {
		t.Fatal(err)
	}
	for _, img := range []string{tagged("png", pngData.Bytes()), "<img src='file:FAKE'>", "<img alt=FAKE>"} {
		bad = append(bad,
			"<table>"+img+"<tr><td>NEXT</table>",
			"<table><tbody>"+img+"<tr><td>NEXT</table>",
			"<table><tr><td>A</td>"+img+"<td>NEXT</table>",
			"<table><caption><span>"+img+"</span></caption><tr><td>NEXT</table>",
			tableOf("A<table><tr><div>"+img+"</div><td>NEXT</table>B"))
	}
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
		if b, e := os.ReadFile(src); e != nil || string(b) != s {
			t.Fatalf("input changed for #%d", i)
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

func TestImageOwnership(t *testing.T) {
	// Decorative images outside tables do not belong to a sheet. The
	// nested table owns its own image, then the outer cell resumes.
	b := parsed(t, "<img>"+tableOf("A<span><img alt=X></span>"+
		"<table><tr><th><img src='file:FAKE' alt=Y></table><img alt=Z>B<td>NEXT")+"<img>")
	if b.Report != (Report{Sheets: 2, Rows: 2, External: 1, Missing: 2}) ||
		b.Sheets[0].Rows[0][0].Text != "A[图片: X][图片: Z]B" ||
		b.Sheets[0].Rows[0][1].Text != "NEXT" || b.Sheets[1].Rows[0][0].Text != "[图片: Y]" {
		t.Fatalf("unexpected cell ownership: %+v", b.Report)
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
	if ok != 33 {
		t.Errorf("seed 23: expected 33 successful conversions, got %d", ok)
	}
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
		b := parsed(t, tableOf("A"+tagged("png", raw)+"B<td>NEXT"))
		if b.Sheets[0].Rows[0][1].Text != "NEXT" {
			t.Errorf("%s: neighboring cell changed", name)
		}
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
	// All variants have a matching profile length, a complete zlib stream
	// and a correct PNG CRC. Only the ICC tag table or its payload changes.
	profile := make([]byte, 284)
	copy(profile[36:], "acsp")
	be.PutUint32(profile[128:], 11)
	for i := 0; i < 11; i++ {
		pos := 132 + 12*i
		copy(profile[pos:], fmt.Sprintf("fi%02d", i))
		be.PutUint32(profile[pos+4:], 264)
		be.PutUint32(profile[pos+8:], 20)
	}
	copy(profile[264:], "XYZ ")
	icc := func(name string, data []byte, good bool) {
		t.Helper()
		be.PutUint32(data, uint32(len(data)))
		var compressed bytes.Buffer
		compressed.WriteString("FAKE\x00\x00")
		z := zlib.NewWriter(&compressed)
		if _, err := z.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		check(name, "iCCP", compressed.Bytes(), good)
	}
	icc("shared ICC values", profile, true)
	for i, name := range []string{"rXYZ", "gXYZ", "bXYZ"} {
		pos := 132 + i*12
		copy(profile[pos:], name)
		for _, size := range []uint32{4, 8, 12, 16, 19, 20} {
			// The complete shared payload is still there. Each label's
			// own declared size must include all three coordinates.
			be.PutUint32(profile[pos+8:], size)
			icc(fmt.Sprintf("%s size %d", name, size), profile, size == 20)
		}
	}
	copy(profile[264:], "FAKE")
	icc("wrong colorant payload type", profile, false)
	copy(profile[264:], "XYZ ")
	for _, n := range []int{128, 132, 263, 264, 283} {
		icc(fmt.Sprintf("ICC cut at %d", n), profile[:n], false)
	}
	for _, bad := range []struct {
		pos   int
		value uint32
	}{
		{128, 0}, {128, 0xffffffff}, {256, 260}, {256, 265}, {256, 0xfffffffc}, {260, 7}, {260, 0xffffffff},
	} {
		saved := be.Uint32(profile[bad.pos:])
		be.PutUint32(profile[bad.pos:], bad.value)
		icc(fmt.Sprintf("invalid ICC field at %d", bad.pos), profile, false)
		be.PutUint32(profile[bad.pos:], saved)
	}
	// Three directory entries share a complete curve. A shortened
	// declaration must not borrow bytes from the other two entries.
	curve := make([]byte, 168+40)
	copy(curve[36:], "acsp")
	be.PutUint32(curve[128:], 3)
	for i, name := range []string{"rTRC", "gTRC", "bTRC"} {
		pos := 132 + 12*i
		copy(curve[pos:], name)
		be.PutUint32(curve[pos+4:], 168)
	}
	testCurve := func(kind string, param uint32, size int) {
		copy(curve[168:], kind)
		be.PutUint32(curve[176:], param)
		for pos := 140; pos < 168; pos += 12 {
			be.PutUint32(curve[pos:], uint32(size))
		}
		for pos := 140; pos < 168; pos += 12 {
			for n := 8; n <= size; n += 2 {
				be.PutUint32(curve[pos:], uint32(n))
				icc(fmt.Sprintf("%s %s %d size %d", curve[pos-8:pos-4], kind, param, n),
					curve[:168+size], n == size)
			}
		}
	}
	for fn, size := range []int{16, 24, 28, 32, 40} {
		testCurve("para", uint32(fn)<<16, size)
	}
	for _, n := range []int{0, 1, 3, 4} {
		testCurve("curv", uint32(n), 12+2*n)
	}
	curve[175] = 1
	icc("curve reserved byte", curve[:188], false)
	curve[175] = 0
	copy(curve[132:], "kTRC")
	icc("shared gray curve", curve[:188], true)
	be.PutUint32(curve[140:], 18)
	icc("short gray curve", curve[:188], false)
	be.PutUint32(curve[140:], 20)
	copy(curve[132:], "rTRC")
	for _, bad := range []struct {
		kind  string
		param uint32
	}{{"curv", 0xffffffff}, {"para", 5 << 16}, {"para", 1}, {"FAKE", 0}} {
		copy(curve[168:], bad.kind)
		be.PutUint32(curve[176:], bad.param)
		icc(fmt.Sprintf("invalid curve %s %d", bad.kind, bad.param), curve[:188], false)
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
		gps := func(fields []byte) []byte {
			return entry(0x8825, 4, 1, fields[8:], 26)
		}
		ascii := func(tag uint16) []byte { return entry(tag, 2, 2, []byte("X\x00"), 0) }
		short := func(tag, v uint16) []byte {
			b := make([]byte, 2)
			order.PutUint16(b, v)
			return entry(tag, 3, 1, b, 0)
		}
		res := make([]byte, 8)
		order.PutUint32(res, 72)
		order.PutUint32(res[4:], 1)
		check("zero samples", "eXIf", short(0x115, 0), false)
		check("manufacturer", "eXIf", ascii(0x10f), true)
		check("manufacturer SHORT", "eXIf", short(0x10f, 2), false)
		check("zero compression", "eXIf", short(0x103, 0), false)
		check("planar ASCII", "eXIf", ascii(0x11c), false)
		for _, v := range []uint16{0, 1, 2, 3} {
			check("planar", "eXIf", short(0x11c, v), v == 1 || v == 2)
		}
		for _, tag := range []uint16{0x10e, 0x10f, 0x110, 0x131, 0x13b, 0x8298} {
			check("image ASCII", "eXIf", entry(tag, 2, 5, []byte("FAKE\x00"), 26), true)
			check("image SHORT", "eXIf", short(tag, 1), false)
			check("image high inline", "eXIf", entry(tag, 2, 2, []byte{255, 0}, 0), false)
			check("image high external", "eXIf", entry(tag, 2, 6, []byte("FAKE\xff\x00"), 26), false)
		}
		check("two copyright notices", "eXIf", entry(0x8298, 2, 8, []byte("A\x00BOTH!\x00"), 26), true)
		check("private artist tag in GPS", "eXIf", gps(short(0x13b, 1)), true)
		check("binary private", "eXIf", entry(0xc342, 7, 5, []byte("FAKE\xff"), 26), true)
		for _, samples := range []uint16{1, 2, 3, 4} {
			fields := two(short(0x103, 1), short(0x106, 2))
			fields = append(fields[:34], short(0x115, samples)[10:]...)
			order.PutUint16(fields[8:], 3)
			check("RGB sample count", "eXIf", fields, samples >= 3)
		}
		// The pointed-to rational array follows two one-entry directories.
		rational := func(tag uint16, values ...[]byte) []byte {
			d := entry(tag, 5, uint32(len(values)), nil, 0)
			order.PutUint32(d[18:], 44)
			return append(d, bytes.Join(values, nil)...)
		}
		zero := make([]byte, 8)
		// One Exif child entry, with longer values after both directories.
		field := func(tag, typ uint16, n uint32, data []byte) []byte {
			v := entry(tag, typ, n, data, 0)
			if len(data) > 4 {
				order.PutUint32(v[18:], 44)
				v = append(v, data...)
			}
			return child(v)
		}
		for tag := uint16(0x9010); tag <= 0x9012; tag++ {
			check("offset", "eXIf", field(tag, 2, 7, []byte("+01:00\x00")), true)
			check("short offset", "eXIf", field(tag, 2, 4, []byte("+01\x00")), false)
			check("offset type", "eXIf", child(short(tag, 1)), false)
			check("offset outside Exif", "eXIf", short(tag, 1), true)
			for _, value := range []string{"-03:30", "+00:00", "   :  ", "      "} {
				check("offset "+value, "eXIf", field(tag, 2, 7, []byte(value+"\x00")), true)
			}
			for _, value := range []string{"+24:78", "+24:00", "-00:60", "+AB:CD", " 01:00", "+03-30", "+0\x00:00"} {
				check("bad offset "+value, "eXIf", field(tag, 2, 7, []byte(value+"\x00")), false)
			}
		}
		for tag := uint16(0x9290); tag <= 0x9292; tag++ {
			check("subsecond", "eXIf", field(tag, 2, 4, []byte("123\x00")), true)
			check("subsecond type", "eXIf", child(short(tag, 123)), false)
			check("subsecond outside Exif", "eXIf", short(tag, 123), true)
			for _, value := range []string{"0075", "   ", "123456789", "0", "13  "} {
				check("subsecond "+value, "eXIf", field(tag, 2, uint32(len(value)+1), []byte(value+"\x00")), true)
			}
			for _, value := range []string{"", "ABC", "1234a", "1.2", "1 2", "1\x002"} {
				check("bad subsecond "+value, "eXIf", field(tag, 2, uint32(len(value)+1), []byte(value+"\x00")), false)
			}
		}
		// The two-entry child directory ends at byte 56. The shorter
		// fraction can share the suffix, but cannot cross the first NUL.
		fractions := func(data string, count uint32) []byte {
			a := entry(0x9290, 2, 7, nil, 0)
			b := entry(0x9291, 2, count, nil, 0)
			order.PutUint32(a[18:], 56)
			order.PutUint32(b[18:], 58)
			return append(child(two(a, b)), data...)
		}
		check("shared subseconds", "eXIf", fractions("012345\x00", 5), true)
		check("shared invalid subseconds", "eXIf", fractions("ab2345\x00", 5), false)
		check("overlapping subseconds", "eXIf", fractions("012345\x006\x00", 7), false)
		for _, tag := range []uint16{0x9214, 0xa214} {
			for n := uint32(1); n <= 5; n++ {
				good := n == 2 || tag == 0x9214 && (n == 3 || n == 4)
				check("subject count", "eXIf", field(tag, 3, n, bytes.Repeat(pair[:2], int(n))), good)
			}
			check("subject type", "eXIf", field(tag, 4, 2, res), false)
		}
		uid := []byte(strings.Repeat("1234", 8) + "\x00")
		check("unique ID", "eXIf", field(0xa420, 2, 33, uid), true)
		check("unique ID count", "eXIf", field(0xa420, 2, 5, uid[28:]), false)
		check("unique ID type", "eXIf", child(short(0xa420, 1)), false)
		for _, value := range []string{"af01FE90", "ZZZZZZZZ", "123G1234", "ab\x00d1234"} {
			check("hex ID "+value, "eXIf", field(0xa420, 2, 33, []byte(strings.Repeat(value, 4)+"\x00")), value == "af01FE90")
		}
		check("user comment", "eXIf", field(0x9286, 7, 12, []byte("ASCII\x00\x00\x00FAKE")), true)
		check("short comment", "eXIf", field(0x9286, 7, 7, zero[:7]), false)
		check("comment type", "eXIf", field(0x9286, 2, 9, []byte("FAKE1234\x00")), false)
		for _, code := range []string{"JIS\x00\x00\x00\x00\x00", "UNICODE\x00", string(zero)} {
			check("comment code", "eXIf", field(0x9286, 7, 12, []byte(code+"FAKE")), true)
		}
		for _, code := range []string{"????????", "ASCII123", "UNICODE!"} {
			check("bad comment code", "eXIf", field(0x9286, 7, 12, []byte(code+"FAKE")), false)
		}
		for _, tag := range []uint16{0x8828, 0x927c, 0xa20c, 0xa302, 0xa40b} {
			check("opaque data", "eXIf", field(tag, 7, 8, zero), true)
			check("opaque SHORT", "eXIf", child(short(tag, 1)), false)
			check("opaque outside Exif", "eXIf", short(tag, 1), true)
		}
		check("private SHORT", "eXIf", child(short(0xcffe, 123)), true)
		check("sensitivity", "eXIf", child(short(0x8827, 100)), true)
		check("sensitivity list", "eXIf", field(0x8827, 3, 2, pair), true)
		check("sensitivity type", "eXIf", child(ascii(0x8827)), false)
		for _, tag := range []uint16{0x9102, 0x9201, 0x9202, 0x9203, 0x9204, 0x9205, 0x9206,
			0xa20b, 0xa20e, 0xa20f, 0xa215, 0xa404, 0xa500} {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			typ, opposite := uint16(5), uint16(10)
			if tag == 0x9201 || tag == 0x9203 || tag == 0x9204 {
				typ, opposite = opposite, typ
			}
			value := func(kind uint16, den uint32, n int) []byte {
				pair := make([]byte, 8)
				order.PutUint32(pair, 0xfffffffe) // -2 for SRATIONAL
				order.PutUint32(pair[4:], den)
				field := entry(tag, kind, uint32(n), nil, 0)
				order.PutUint32(field[18:], 44)
				return child(append(field, bytes.Repeat(pair, n)...))
			}
			check(name, "eXIf", value(typ, 1, 1), true)
			check(name+" SHORT", "eXIf", child(short(tag, 2)), false)
			check(name+" wrong signedness", "eXIf", value(opposite, 1, 1), false)
			check(name+" denominator", "eXIf", value(typ, 0, 1), false)
			check(name+" count", "eXIf", value(typ, 1, 2), false)
			check(name+" outside Exif", "eXIf", ascii(tag), true)
		}
		for _, tag := range []uint16{0x8822, 0x9207, 0x9208, 0x9209, 0xa210, 0xa402, 0xa403,
			0xa405, 0xa406, 0xa408, 0xa409, 0xa40a, 0xa40c} {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			check(name, "eXIf", child(short(tag, 1)), true)
			check(name+" type", "eXIf", child(ascii(tag)), false)
			check(name+" count", "eXIf", child(entry(tag, 3, 2, pair, 0)), false)
			check(name+" outside Exif", "eXIf", ascii(tag), true)
		}
		// The 17 additional Exif IFD fields, in both byte orders.
		for _, tag := range []uint16{0x8830, 0xa217, 0xa401} {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			check(name, "eXIf", child(short(tag, 1)), true)
			check(name+" LONG", "eXIf", child(entry(tag, 4, 1, pair, 0)), false)
			check(name+" count", "eXIf", child(entry(tag, 3, 2, pair, 0)), false)
		}
		for tag := uint16(0x8831); tag <= 0x8835; tag++ {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			check(name, "eXIf", child(entry(tag, 4, 1, pair, 0)), true)
			check(name+" SHORT", "eXIf", child(short(tag, 1)), false)
			field := entry(tag, 4, 2, nil, 0)
			order.PutUint32(field[18:], 44)
			check(name+" count", "eXIf", child(append(field, res...)), false)
		}
		for _, tag := range []uint16{0x9101, 0xa300, 0xa301} {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			n := uint32(1)
			if tag == 0x9101 {
				n = 4
			}
			check(name, "eXIf", child(entry(tag, 7, n, pair, 0)), true)
			check(name+" BYTE", "eXIf", child(entry(tag, 1, n, pair, 0)), false)
			field := entry(tag, 7, 2*n, pair, 0)
			if n == 4 {
				order.PutUint32(field[18:], 44)
				field = append(field, res...)
			}
			check(name+" count", "eXIf", child(field), false)
		}
		for _, tag := range []uint16{0xa430, 0xa431, 0xa433, 0xa434, 0xa435} {
			name := fmt.Sprintf("%v Exif 0x%04x", order, tag)
			check(name, "eXIf", child(ascii(tag)), true)
			check(name+" SHORT", "eXIf", child(short(tag, 1)), false)
		}
		check("lens", "eXIf", child(rational(0xa432, res, res, res, res)), true)
		check("lens count", "eXIf", child(rational(0xa432, res)), false)
		lens := entry(0xa432, 3, 4, nil, 0)
		order.PutUint32(lens[18:], 44)
		check("lens type", "eXIf", child(append(lens, res...)), false)
		check("unknown F numbers", "eXIf", child(rational(0xa432, res, res, zero, zero)), true)
		check("invalid focal length", "eXIf", child(rational(0xa432, res, zero, res, res)), false)
		check("lens outside Exif", "eXIf", ascii(0xa432), true)
		check("flash not fired", "eXIf", child(short(0x9209, 0)), true)
		check("private Exif", "eXIf", child(ascii(0xcfee)), true)
		check("focal length", "eXIf", child(rational(0x920a, res)), true)
		check("focal length type", "eXIf", child(ascii(0x920a)), false)
		check("focal length count", "eXIf", child(rational(0x920a, res, res)), false)
		check("focal length denominator", "eXIf", child(rational(0x920a, zero)), false)
		check("tag outside Exif", "eXIf", ascii(0x920a), true)
		check("altitude reference", "eXIf", gps(entry(5, 1, 1, []byte{1}, 0)), true)
		check("altitude reference SHORT", "eXIf", gps(short(5, 1)), false)
		check("altitude reference count", "eXIf", gps(entry(5, 1, 2, []byte{0, 1}, 0)), false)
		check("altitude", "eXIf", gps(rational(6, res)), true)
		check("altitude denominator", "eXIf", gps(rational(6, zero)), false)
		check("altitude type", "eXIf", gps(short(6, 1)), false)
		check("tag outside GPS", "eXIf", short(6, 1), true)
		check("FNumber", "eXIf", child(rational(0x829d, res)), true)
		check("FNumber type", "eXIf", child(ascii(0x829d)), false)
		check("FNumber denominator", "eXIf", child(rational(0x829d, zero)), false)
		fraction := func(num, den uint32) []byte {
			v := make([]byte, 8)
			order.PutUint32(v, num)
			order.PutUint32(v[4:], den)
			return v
		}
		check("speed", "eXIf", gps(rational(13, fraction(1, 2))), true)
		check("speed denominator", "eXIf", gps(rational(13, zero)), false)
		check("speed count", "eXIf", gps(rational(13, res, res)), false)
		check("speed type", "eXIf", gps(short(13, 1)), false)
		for _, tc := range []struct {
			tag     uint16
			options string
		}{
			{9, "AV"}, {10, "23"}, {12, "KMN"}, {14, "TM"}, {16, "TM"}, {23, "TM"}, {25, "KMN"},
		} {
			for _, code := range tc.options + "X" {
				value := []byte{byte(code), 0}
				check(fmt.Sprintf("GPS reference %d/%c", tc.tag, code), "eXIf",
					gps(entry(tc.tag, 2, 2, value, 0)), code != 'X')
			}
			check("GPS reference type", "eXIf", gps(short(tc.tag, 1)), false)
			check("GPS reference count", "eXIf", gps(entry(tc.tag, 2, 3, []byte{tc.options[0], 0, 0}, 0)), false)
			check("private reference outside GPS", "eXIf", ascii(tc.tag), true)
		}
		for _, tag := range []uint16{11, 15, 17, 24, 26, 31} {
			check("GPS fractional value", "eXIf", gps(rational(tag, fraction(719, 2))), true)
			check("GPS large denominator", "eXIf", gps(rational(tag, fraction(0xffffffff, 0xffffffff))), true)
			check("GPS denominator", "eXIf", gps(rational(tag, fraction(3, 0))), false)
			check("GPS value type", "eXIf", gps(short(tag, 42)), false)
			check("GPS value count", "eXIf", gps(rational(tag, res, res)), false)
			angle := tag == 15 || tag == 17 || tag == 24
			check("GPS 360 boundary", "eXIf", gps(rational(tag, fraction(720, 2))), !angle)
		}
		// The out-of-line value starts after both one-entry directories.
		gpsValue := func(tag, typ uint16, data string) []byte {
			d := entry(tag, typ, uint32(len(data)), nil, 0)
			order.PutUint32(d[18:], 44)
			return gps(append(d, data...))
		}
		for _, date := range []string{"2024:02:29\x00", "2025:02:29\x00", "2024-02-29\x00", "2024\x00", "2024:02:29X"} {
			check("GPS date", "eXIf", gpsValue(29, 2, date), date == "2024:02:29\x00")
		}
		check("GPS date type", "eXIf", gps(short(29, 2024)), false)
		check("private date outside GPS", "eXIf", short(29, 2024), true)
		for _, tag := range []uint16{8, 18} {
			check("GPS text", "eXIf", gpsValue(tag, 2, "FAKE\x00"), true)
			check("GPS text type", "eXIf", gps(short(tag, 1)), false)
		}
		for _, tag := range []uint16{27, 28} {
			check("GPS encoded data", "eXIf", gpsValue(tag, 7, "ASCII\x00\x00\x00FAKE"), true)
			check("GPS truncated character code", "eXIf", gpsValue(tag, 7, "ASCII"), false)
		}
		for _, v := range []uint16{0, 1, 2} {
			check("GPS differential", "eXIf", gps(short(30, v)), v < 2)
		}
		hour, minute, second := fraction(23, 1), fraction(59, 1), fraction(113, 2)
		check("GPS time", "eXIf", gps(rational(7, hour, minute, second)), true)
		check("GPS leap second", "eXIf", gps(rational(7, hour, minute, fraction(60, 1))), true)
		check("GPS time type", "eXIf", gps(short(7, 12)), false)
		check("GPS time count", "eXIf", gps(rational(7, hour, minute)), false)
		for i, limit := range []uint32{24, 60, 61} {
			parts := [][]byte{hour, minute, second}
			parts[i] = fraction(2*limit, 2)
			check("GPS time range", "eXIf", gps(rational(7, parts...)), false)
			parts[i] = zero
			check("GPS time denominator", "eXIf", gps(rational(7, parts...)), false)
		}
		for _, tag := range []uint16{2, 4, 20, 22} {
			unit := fraction(0, 1)
			maxDeg := uint32(90)
			if tag == 4 || tag == 22 {
				maxDeg = 180
			}
			limit := fraction(maxDeg, 1)
			check("GPS limit", "eXIf", gps(rational(tag, limit, unit, unit)), true)
			check("GPS degrees out of range", "eXIf", gps(rational(tag, fraction(maxDeg+1, 1), unit, unit)), false)
			check("GPS minutes out of range", "eXIf", gps(rational(tag, unit, fraction(120, 2), unit)), false)
			check("GPS seconds out of range", "eXIf", gps(rational(tag, unit, unit, fraction(60, 1))), false)
			half := fraction(2*maxDeg-1, 2)
			check("GPS fractional boundary", "eXIf", gps(rational(tag, half, fraction(30, 1), unit)), true)
			check("GPS total exceeds limit", "eXIf", gps(rational(tag, half, fraction(30, 1), fraction(1, 0xffffffff))), false)
			check("GPS large denominators", "eXIf", gps(rational(tag, limit, fraction(0, 0xffffffff), unit)), true)
			check("GPS coordinate", "eXIf", gps(rational(tag, res, unit, unit)), true)
			check("GPS coordinate SHORT", "eXIf", gps(short(tag, 0)), false)
			check("GPS coordinate count", "eXIf", gps(rational(tag, unit)), false)
			check("GPS coordinate denominator", "eXIf", gps(rational(tag, unit, unit, zero)), false)
		}
		check("bits ASCII", "eXIf", ascii(0x102), false)
		check("zero bits", "eXIf", short(0x102, 0), false)
		check("grayscale", "eXIf", two(short(0x102, 8), short(0x115, 1)), true)
		check("bits disagree with samples", "eXIf", two(short(0x102, 8), short(0x115, 3)), false)
		photoRGB := short(0x106, 2)
		check("RGB one depth without sample count", "eXIf", two(short(0x102, 8), photoRGB), false)
		check("RGB two depths without sample count", "eXIf", two(entry(0x102, 3, 2, pair, 0), photoRGB), false)
		check("grayscale without sample count", "eXIf", two(short(0x102, 8), short(0x106, 1)), true)
		// An out-of-line value follows both entries and the next-IFD pointer.
		bits := entry(0x102, 3, 3, nil, 0)
		order.PutUint32(bits[18:], 38)
		rgb := two(bits, short(0x115, 3))
		for range 3 {
			rgb = append(rgb, pair[2:]...)
		}
		check("RGB bits", "eXIf", rgb, true)
		for _, count := range []uint32{3, 4} {
			order.PutUint32(bits[14:], count)
			check("RGB depths without sample count", "eXIf", append(two(bits, photoRGB), bytes.Repeat(pair[2:], int(count))...), true)
		}
		check("exposure ASCII", "eXIf", child(ascii(0x829a)), false)
		check("private exposure outside Exif", "eXIf", ascii(0x829a), true)
		exposure := entry(0x829a, 5, 1, nil, 0)
		order.PutUint32(exposure[18:], 44)
		check("exposure", "eXIf", append(child(exposure), res...), true)
		check("invalid exposure denominator", "eXIf", append(child(exposure), make([]byte, 8)...), false)
		for _, ref := range []string{"E\x00", "W\x00", "N\x00", "E", "E\x00\x00"} {
			for _, tag := range []uint16{3, 21} {
				check("longitude ref", "eXIf", gps(entry(tag, 2, uint32(len(ref)), []byte(ref), 0)), ref == "E\x00" || ref == "W\x00")
			}
		}
		check("longitude ref SHORT", "eXIf", gps(short(3, 2)), false)
		check("tag three outside GPS", "eXIf", short(3, 2), true)
		for _, field := range []struct{ tag, value uint16 }{{0x103, 1}, {0x106, 2}, {0x115, 3}} {
			check("image SHORT", "eXIf", short(field.tag, field.value), true)
			check("image ASCII", "eXIf", ascii(field.tag), false)
			check("image SHORT pair", "eXIf", entry(field.tag, 3, 2, pair, 0), false)
		}
		for _, tag := range []uint16{0xa002, 0xa003} {
			check("pixel dimension SHORT", "eXIf", child(short(tag, 2)), true)
			check("pixel dimension LONG", "eXIf", child(entry(tag, 4, 1, res[:4], 0)), true)
			check("pixel dimension ASCII", "eXIf", child(ascii(tag)), false)
			check("pixel dimension pair", "eXIf", child(entry(tag, 3, 2, pair, 0)), false)
			check("pixel dimension outside Exif", "eXIf", ascii(tag), true)
		}
		for _, ref := range []string{"N\x00", "S\x00", "E\x00", "X\x00", "N", "N\x00\x00"} {
			for _, tag := range []uint16{1, 19} {
				check("latitude ref", "eXIf", gps(entry(tag, 2, uint32(len(ref)), []byte(ref), 0)), ref == "N\x00" || ref == "S\x00")
			}
		}
		check("latitude ref SHORT", "eXIf", gps(short(1, 5)), false)
		check("tag one outside GPS", "eXIf", short(1, 5), true)
		for _, tag := range []uint16{0x100, 0x101} {
			check("dimension SHORT", "eXIf", short(tag, 2), true)
			check("dimension LONG", "eXIf", entry(tag, 4, 1, res[:4], 0), true)
			check("dimension ASCII", "eXIf", ascii(tag), false)
			check("two dimensions", "eXIf", entry(tag, 3, 2, pair, 0), false)
		}
		for _, tag := range []uint16{0x11a, 0x11b} {
			check("resolution", "eXIf", entry(tag, 5, 1, res, 26), true)
			check("resolution ASCII", "eXIf", ascii(tag), false)
			check("zero denominator", "eXIf", entry(tag, 5, 1, make([]byte, 8), 26), false)
		}
		for _, v := range []uint16{0, 1, 2, 3, 99} {
			check("resolution unit", "eXIf", short(0x128, v), v >= 1 && v <= 3)
		}
		check("color space", "eXIf", child(short(0xa001, 1)), true)
		check("uncalibrated", "eXIf", child(short(0xa001, 0xffff)), true)
		check("color space ASCII", "eXIf", child(ascii(0xa001)), false)
		check("GPS version", "eXIf", gps(entry(0, 1, 4, []byte{2, 3, 0, 0}, 0)), true)
		check("short GPS version", "eXIf", gps(entry(0, 1, 1, []byte{2}, 0)), false)
		check("GPS version type", "eXIf", gps(entry(0, 7, 4, []byte{2, 3, 0, 0}, 0)), false)
		check("unknown private tag", "eXIf", ascii(0xc001), true)
		check("tag zero outside GPS", "eXIf", ascii(0), true)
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
		frequencies := func(freq ...uint16) []byte {
			d := append([]byte("A\x00"), depth)
			for _, v := range freq {
				d = append(d, make([]byte, len(record)-2)...)
				d = be.AppendUint16(d, v)
			}
			return d
		}
		check("ascending", "sPLT", frequencies(1, 65535), false)
		check("late rise", "sPLT", frequencies(65535, 255, 256), false)
		check("non-increasing", "sPLT", frequencies(65535, 256, 256, 255, 0, 0), true)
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
	for _, tc := range []struct {
		year               uint16
		month, day, second byte
		good               bool
	}{
		{2024, 2, 28, 30, true}, {2024, 2, 29, 30, true},
		{2024, 2, 30, 30, false}, {2024, 2, 31, 30, false},
		{1900, 2, 29, 0, false}, {2000, 2, 29, 0, true},
		{2023, 4, 31, 0, false}, {2023, 4, 30, 0, true},
		{2016, 12, 31, 60, true}, {2016, 12, 31, 61, false},
	} {
		data := append(be.AppendUint16(nil, tc.year), tc.month, tc.day, 23, 59, tc.second)
		check(fmt.Sprintf("timestamp %v", data), "tIME", data, tc.good)
	}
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
func TestJPEGRestartFill(t *testing.T) {
	// A single gray MCU encodes independently after each DRI=1 reset.
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	base := buf.Bytes()
	sof := bytes.Index(base, []byte{0xff, 0xc0})
	sos := bytes.Index(base, []byte{0xff, 0xda})
	scan := sos + 2 + int(be.Uint16(base[sos+2:]))
	mcu := base[scan : len(base)-2]
	header := bytes.Clone(base[:sos])
	be.PutUint16(header[sof+7:], 80)
	header = append(header, 0xff, 0xdd, 0, 4, 0, 1)
	header = append(header, base[sos:scan]...)
	check := func(name string, raw []byte, valid bool) {
		t.Helper()
		b := parsed(t, tableOf("A"+tagged("jpeg", raw)+"B"))
		cell := b.Sheets[0].Rows[0][0]
		if valid {
			if b.Report != (Report{Sheets: 1, Rows: 1, Embedded: 1, Media: 1}) || cell.Text != "AB" ||
				len(cell.images) != 1 || !bytes.Equal(cell.images[0].data, raw) {
				t.Errorf("%s: expected original JPEG, got %+v", name, b.Report)
			}
		} else if b.Report != (Report{Sheets: 1, Rows: 1, Broken: 1}) || cell.Text != "A[图片: FAKE…]B" || len(cell.images) != 0 {
			t.Errorf("%s: expected placeholder, got %+v", name, b.Report)
		}
	}
	for _, fill := range []int{0, 1, 3} {
		raw := bytes.Clone(header)
		for i := 0; i < 10; i++ {
			raw = append(raw, mcu...)
			if i != 9 {
				raw = append(raw, bytes.Repeat([]byte{0xff}, fill+1)...)
				raw = append(raw, 0xd0+byte(i%8))
			}
		}
		raw = append(raw, 0xff, 0xff, 0xd9)
		check("restart and EOI fill", raw, true)
		first := len(header) + len(mcu)
		for _, code := range []byte{0xd1, 0, 0xd9} {
			bad := bytes.Clone(raw)
			bad[first+fill+1] = code
			check("wrong restart, stuffing or early EOI", bad, false)
		}
		bad := bytes.Clone(raw)
		bad[sos+5] = 2
		check("wrong interval", bad, false)
		bad = bytes.Clone(raw)
		bad[first-1] &^= 1
		check("bad pad bit before restart", bad, false)
		check("missing restart", bytes.Join([][]byte{raw[:first], raw[first+fill+2:]}, nil), false)
		check("truncated marker", raw[:first+fill+1], false)
		check("trailing restart", append(bytes.Clone(raw[:len(raw)-2]), 0xd1, 0xff, 0xd9), false)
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
