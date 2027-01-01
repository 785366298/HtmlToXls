package core

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func completeStripExif(order binary.ByteOrder, width, height, rows uint32, lengths []uint32) []byte {
	const ifd0, ifd1 = 8, 26
	const fields = 9
	d := make([]byte, ifd1+2+fields*12+4)
	if order == le {
		copy(d, "II")
	} else {
		copy(d, "MM")
	}
	order.PutUint16(d[2:], 42)
	order.PutUint32(d[4:], ifd0)
	order.PutUint16(d[ifd0:], 1)
	order.PutUint16(d[ifd0+2:], 0x112)
	order.PutUint16(d[ifd0+4:], 3)
	order.PutUint32(d[ifd0+6:], 1)
	order.PutUint16(d[ifd0+10:], 1)
	order.PutUint32(d[ifd0+14:], ifd1)
	order.PutUint16(d[ifd1:], fields)
	// LONG arrays follow the directory, then precisely the declared bytes.
	offsetArray := len(d)
	lengthArray := offsetArray + 4*len(lengths)
	if len(lengths) > 1 {
		d = append(d, make([]byte, 8*len(lengths))...)
	}
	payloadAt := len(d)
	for i, n := range lengths {
		if len(lengths) > 1 {
			order.PutUint32(d[offsetArray+4*i:], uint32(len(d)))
			order.PutUint32(d[lengthArray+4*i:], n)
		}
		d = append(d, make([]byte, n)...)
	}
	entry := func(i int, tag, typ uint16, count, value uint32) {
		p := ifd1 + 2 + i*12
		order.PutUint16(d[p:], tag)
		order.PutUint16(d[p+2:], typ)
		order.PutUint32(d[p+4:], count)
		if typ == 3 {
			order.PutUint16(d[p+8:], uint16(value))
		} else {
			order.PutUint32(d[p+8:], value)
		}
	}
	entry(0, 0x100, 4, 1, width)
	entry(1, 0x101, 4, 1, height)
	entry(2, 0x102, 3, 1, 8)
	entry(3, 0x103, 3, 1, 1)
	entry(4, 0x106, 3, 1, 1)
	if len(lengths) == 1 {
		entry(5, 0x111, 4, 1, uint32(payloadAt))
	} else {
		entry(5, 0x111, 4, uint32(len(lengths)), uint32(offsetArray))
	}
	entry(6, 0x115, 3, 1, 1)
	entry(7, 0x116, 4, 1, rows)
	if len(lengths) == 1 {
		entry(8, 0x117, 4, 1, lengths[0])
	} else {
		entry(8, 0x117, 4, uint32(len(lengths)), uint32(lengthArray))
	}
	return d
}

func TestMalformedPNGDoesNotConsumePixelBudget(t *testing.T) {
	badHeader := be.AppendUint32(nil, 2000)
	badHeader = be.AppendUint32(badHeader, 2000)
	badHeader = append(badHeader, 8, 0, 0, 0, 0)
	header := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", badHeader)...)
	good := singlePixelPNG(t, 0)
	for _, idat := range [][]byte{nil, chunk("IDAT", pngCompressed(t, []byte{0, 1}))} {
		// Both a missing IDAT and a truncated raster with valid CRCs.
		bad := bytes.Join([][]byte{header, idat, chunk("IEND", nil)}, nil)
		five := strings.Repeat(tagged("png", bad), 5)
		b := parsed(t, tableOf(five+"<td>"+five+"<td>"+tagged("png", good)+"<td>NEXT"))
		if b.Report != (Report{Sheets: 1, Rows: 1, Embedded: 1, Media: 1, Broken: 10}) ||
			b.images != (imageBudget{input: len(good), stored: len(good), pixels: 1}) {
			t.Fatalf("PNG budget leak: %+v, %+v", b.Report, b.images)
		}
		row := b.Sheets[0].Rows[0]
		if row[0].Text != strings.Repeat("[图片: FAKE…]", 5) || row[1].Text != row[0].Text ||
			len(row[2].images) != 1 || !bytes.Equal(row[2].images[0].data, good) || row[3].Text != "NEXT" {
			t.Fatal("wrong placeholder positions or original image")
		}
	}
}

func TestUncompressedThumbnailPayloadLengths(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, order := range []binary.ByteOrder{le, be} {
		check := func(name string, data []byte, good bool) {
			t.Helper()
			checkPNGChunks(t, fmt.Sprintf("%v %s", order, name), p, chunk("eXIf", data), good)
		}
		for _, tc := range []struct {
			name         string
			height, rows uint32
			lengths      []uint32
			good         bool
		}{
			{"exact", 1, 1, []uint32{4}, true},
			{"short", 1, 1, []uint32{3}, false},
			{"zero rows", 1, 0, []uint32{4}, false},
			{"missing strip", 2, 1, []uint32{4}, false},
			{"short first strip", 2, 1, []uint32{3, 4}, false},
			{"short last strip", 2, 1, []uint32{4, 2}, false},
			{"partial last strip", 3, 2, []uint32{8, 4}, true},
			{"long strip", 2, 0xffffffff, []uint32{8}, true},
		} {
			check(tc.name, completeStripExif(order, 4, tc.height, tc.rows, tc.lengths), tc.good)
		}
		// 0x0117 is the last field. A missing or shorter length array
		// must be caught before consulting its second entry.
		for _, n := range []uint32{0, 1} {
			d := completeStripExif(order, 4, 2, 1, []uint32{4, 4})
			if n == 0 {
				order.PutUint16(d[28+8*12:], 0x0118)
			} else {
				order.PutUint32(d[28+8*12+4:], n)
				order.PutUint32(d[28+8*12+8:], 4)
			}
			check("incomplete length array", d, false)
		}
		// Omit RowsPerStrip and Compression while keeping the directory
		// sorted. The sole uncompressed strip must cover both rows.
		for _, n := range []uint32{7, 8} {
			d := completeStripExif(order, 4, 2, 1, []uint32{n})
			order.PutUint16(d[28+3*12:], 0x0104)
			// Move the strip count entry forward and put a private tag last.
			copy(d[28+7*12:], d[28+8*12:28+9*12])
			order.PutUint16(d[28+8*12:], 0xc001)
			check("default rows", d, n == 8)
		}
	}
}

func TestPackedThumbnailPlanes(t *testing.T) {
	numbers := func(values ...uint16) exifNumbers {
		var data []byte
		for _, v := range values {
			data = be.AppendUint16(data, v)
		}
		return exifNumbers{data, len(values), 2}
	}
	// Three pixels per row, two samples at 1 and 8 bits, two rows
	// per strip. In planar order the second plane starts at strip 3.
	s := stripLayout{width: 3, height: 3, rows: 2, bits: numbers(1, 8), planar: true}
	if !s.complete(numbers(2, 1, 6, 3), 2, be) || s.complete(numbers(2, 1, 6, 2), 2, be) ||
		s.complete(numbers(8, 4), 2, be) {
		t.Fatal("incorrect per-plane lengths")
	}
	s.planar = false
	if !s.complete(numbers(8, 4), 2, be) || s.complete(numbers(7, 4), 2, be) {
		t.Fatal("incorrect packed row padding")
	}
	// With default 2x2 YCbCr subsampling a 3x3 image uses four groups
	// of six bytes. The last row and column are padded.
	s.bits, s.ycbcr = numbers(8, 8, 8), true
	if !s.complete(numbers(12, 12), 3, be) || s.complete(numbers(12, 11), 3, be) {
		t.Fatal("incorrect YCbCr grouping")
	}
	s.subX, s.subY = 2, 1
	if !s.complete(numbers(16, 8), 3, be) || s.complete(numbers(16, 7), 3, be) {
		t.Fatal("incorrect horizontal subsampling")
	}
	s.bits = exifNumbers{}
	s.width, s.height, s.rows = 0xffffffff, 0xffffffff, 0xffffffff
	if s.complete(numbers(1), 1, be) {
		t.Fatal("oversized dimensions accepted")
	}
}

// A real JPEG starts immediately after IFD1 and ends exactly at the
// chunk boundary. Every mutation gets its own complete PNG and CRC.
func TestExifThumbnailRange(t *testing.T) {
	p := singlePixelPNG(t, 2)
	var thumb bytes.Buffer
	requireOK(t, jpeg.Encode(&thumb, image.NewGray(image.Rect(0, 0, 4, 3)), nil))
	for _, order := range []binary.ByteOrder{le, be} {
		d := make([]byte, 56)
		if order == le {
			copy(d, "II")
		} else {
			copy(d, "MM")
		}
		order.PutUint16(d[2:], 42)
		order.PutUint32(d[4:], 8)
		order.PutUint16(d[8:], 1)
		order.PutUint16(d[10:], 0x112)
		order.PutUint16(d[12:], 3)
		order.PutUint32(d[14:], 1)
		order.PutUint16(d[18:], 1)
		order.PutUint32(d[22:], 26)
		order.PutUint16(d[26:], 2)
		for i, value := range []int{len(d), thumb.Len()} {
			entry := d[28+i*12:]
			order.PutUint16(entry, uint16(0x201+i))
			order.PutUint16(entry[2:], 4)
			order.PutUint32(entry[4:], 1)
			order.PutUint32(entry[8:], uint32(value))
		}
		d = append(d, thumb.Bytes()...)
		check := func(name string, data []byte, good bool) {
			t.Helper()
			checkPNGChunks(t, fmt.Sprintf("%v thumbnail %s", order, name), p, chunk("eXIf", data), good)
		}
		check("exact fit", d, true)
		// A complete JPEG reference remains sufficient with dimensions
		// even if the optional Compression tag was omitted.
		sized := completeStripExif(order, 4, 3, 2, []uint32{8, 4})
		sized = append(sized[:28+2*12], d[28:]...)
		order.PutUint16(sized[26:], 4)
		order.PutUint32(sized[36+2*12:], 56+2*12)
		check("JPEG dimensions without compression", sized, true)
		check("truncated", d[:len(d)-1], false)
		// Keep the reference in bounds even when the stream itself is bad.
		jpg := thumb.Bytes()
		for _, tc := range []struct {
			name    string
			payload []byte
		}{
			{"one byte", jpg[:1]}, {"missing EOI", jpg[:len(jpg)-2]},
			{"junk", bytes.Repeat([]byte("FAKE"), 8)}, {"missing SOI", jpg[2:]},
			{"trailing bytes", append(bytes.Clone(jpg), 0)},
			{"short scan", append(bytes.Clone(jpg[:len(jpg)-4]), 0xff, 0xd9)},
		} {
			bad := append(bytes.Clone(d[:56]), tc.payload...)
			order.PutUint32(bad[48:], uint32(len(tc.payload)))
			check(tc.name, bad, false)
			raw := bytes.Join([][]byte{p[:33], chunk("eXIf", bad), p[33:]}, nil)
			book := Book{}
			book.image(&Sheet{}, &Cell{}, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(raw), "FAKE")
			if book.images != (imageBudget{}) || book.Report.Broken != 1 {
				t.Errorf("%s thumbnail leaked budget: %+v", tc.name, book.images)
			}
		}
		// The 1x1 PNG also costs one pixel. Stop before decoding a
		// thumbnail that would exceed the cumulative pixel limit.
		raw := bytes.Join([][]byte{p[:33], chunk("eXIf", d), p[33:]}, nil)
		for _, left := range []int{12, 13} {
			book := Book{images: imageBudget{pixels: bookPixels - left}}
			cell := Cell{}
			src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
			text := book.image(&Sheet{}, &cell, src, "FAKE")
			if left == 12 && (book.Report != (Report{Limit: 1}) || book.images != (imageBudget{pixels: bookPixels - left}) || text != "[图片: FAKE]" || len(book.media) != 0) ||
				left == 13 && (book.Report.Embedded != 1 || book.images.pixels != bookPixels || text != "") {
				t.Errorf("remaining pixels %d: %+v, used %d, %q", left, book.Report, book.images.pixels, text)
			}
		}
		for _, tc := range []struct {
			name  string
			pos   int
			value uint32
		}{
			{"start outside", 36, uint32(len(d) + 32)}, {"length outside", 48, uint32(thumb.Len() + 64)},
			{"overflow", 36, 0xfffffff0}, {"large length", 48, 0xffffffff},
			{"zero start", 36, 0}, {"zero length", 48, 0}, {"overlap IFD", 36, 26},
			{"wrong offset count", 32, 2}, {"wrong length count", 44, 2},
		} {
			bad := bytes.Clone(d)
			order.PutUint32(bad[tc.pos:], tc.value)
			check(tc.name, bad, false)
		}
		for pos, val := range map[int]uint16{28: 0x200, 40: 0x203, 30: 3, 42: 3} {
			bad := bytes.Clone(d)
			order.PutUint16(bad[pos:], val)
			check(fmt.Sprintf("type or missing pair at %d", pos), bad, false)
		}
	}
}

func TestPNGInternationalText(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, zipped := range []byte{0, 1} {
		text := []byte("合成文字")
		if zipped == 1 {
			text = pngCompressed(t, text)
		}
		for _, tc := range []struct {
			language string
			good     bool
		}{
			{"", true}, {"zh-Hans", true}, {"en-US", true}, {"es-419", true},
			{"\xff", false}, {"en\xff", false}, {"\x80\x81", false}, {"中文", false},
			{"en--US", false}, {"-zh", false}, {"en-", false}, {"en_US", false},
		} {
			d := append([]byte("FAKE\x00"), zipped, 0)
			d = append(d, tc.language+"\x00合成标题\x00"...)
			d = append(d, text...)
			checkPNGChunks(t, fmt.Sprintf("language=%q compressed=%d", tc.language, zipped), p, chunk("iTXt", d), tc.good)
		}
	}
}

// Make a TIFF with an orientation-only IFD0 followed by IFD1. SHORT pairs
// live in the entry itself. LONG pairs follow the directory.
func TestExifThumbnailStrips(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, order := range []binary.ByteOrder{le, be} {
		makeIFD := func(offsets, lengths []uint32, offsetType, lengthType uint16) []byte {
			d := make([]byte, 68)
			copy(d, "II")
			if order == be {
				copy(d, "MM")
			}
			order.PutUint16(d[2:], 42)
			order.PutUint32(d[4:], 8)
			order.PutUint16(d[8:], 1)
			order.PutUint32(d[22:], 26)
			order.PutUint16(d[26:], 3)
			entry := func(pos int, tag, typ uint16, nums []uint32) {
				order.PutUint16(d[pos:], tag)
				order.PutUint16(d[pos+2:], typ)
				order.PutUint32(d[pos+4:], uint32(len(nums)))
				write := order.(binary.AppendByteOrder)
				var data []byte
				for _, n := range nums {
					if typ == 3 {
						data = write.AppendUint16(data, uint16(n))
					} else {
						data = write.AppendUint32(data, n)
					}
				}
				if len(data) <= 4 {
					copy(d[pos+8:], data)
				} else {
					order.PutUint32(d[pos+8:], uint32(len(d)))
					d = append(d, data...)
				}
			}
			entry(10, 0x112, 3, []uint32{1})
			entry(28, 0x103, 3, []uint32{1})
			entry(40, 0x111, offsetType, offsets)
			entry(52, 0x117, lengthType, lengths)
			return append(d, 0, 1, 2, 3)
		}
		check := func(name string, data []byte, good bool) {
			t.Helper()
			checkPNGChunks(t, fmt.Sprintf("%v strip %s", order, name), p, chunk("eXIf", data), good)
		}
		for _, v := range [][2]uint32{{68, 4}, {70, 4}, {108, 4}, {68, 9}, {68, 0}, {67, 1}, {8, 4}, {0xfffffff0, 64}, {68, 0xffffffff}} {
			check(fmt.Sprint(v), makeIFD([]uint32{v[0]}, []uint32{v[1]}, 4, 4), v == [2]uint32{68, 4})
		}
		for _, offType := range []uint16{3, 4} {
			for _, lenType := range []uint16{3, 4} {
				start := uint32(68 + 8*(offType-3) + 8*(lenType-3))
				two := func(last, length uint32) []byte {
					return makeIFD([]uint32{start, last}, []uint32{2, length}, offType, lenType)
				}
				check("two strips", two(start+2, 2), true)
				check("second outside", two(start+3, 2), false)
				check("second empty", two(start+2, 0), false)
				check("second covers directory", two(66, 2), false)
			}
		}
		check("count mismatch", makeIFD([]uint32{68, 70}, []uint32{2}, 3, 4), false)
		check("reverse mismatch", makeIFD([]uint32{68}, []uint32{2, 2}, 4, 3), false)
		// Even a strip ending inside a later IFD must be rejected.
		later := makeIFD([]uint32{68}, []uint32{4}, 4, 4)
		order.PutUint32(later[64:], 70)
		later = append(later[:70], later[8:22]...)
		later = append(later, 0, 0, 0, 0)
		check("overlap next IFD", later, false)
		order.PutUint32(later[60:], 2)
		check("ends before next IFD", later, true)
		for _, pos := range []int{40, 52, 42, 54} {
			d := makeIFD([]uint32{68}, []uint32{4}, 4, 4)
			if pos == 40 || pos == 52 {
				order.PutUint16(d[pos:], order.Uint16(d[pos:])+1)
			} else {
				order.PutUint16(d[pos:], 9)
			}
			check(fmt.Sprintf("missing field or wrong type at %d", pos), d, false)
		}
	}
}

func TestMissingThumbnailData(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, order := range []binary.ByteOrder{le, be} {
		check := func(name string, d []byte, good bool) {
			t.Helper()
			checkPNGChunks(t, fmt.Sprintf("%v %s", order, name), p, chunk("eXIf", d), good)
		}
		// Remove both strip fields and their storage. End the TIFF at
		// the next-directory pointer so neither reference can be inferred.
		d := completeStripExif(order, 4, 3, 2, []uint32{8, 4})
		copy(d[28+5*12:], d[28+6*12:28+8*12])
		d = d[:28+7*12+4]
		order.PutUint16(d[26:], 7)
		order.PutUint32(d[len(d)-4:], 0)
		check("uncompressed without strips", d, false)
		order.PutUint16(d[28+3*12+8:], 6)
		check("JPEG without offset and length", d, false)
		// Remove Compression as well, retaining dimensions and RowsPerStrip.
		copy(d[28+3*12:], d[28+4*12:])
		d = d[:len(d)-12]
		order.PutUint16(d[26:], 6)
		check("default compression without strips", d, false)
		// The same fields in the main directory describe the PNG itself.
		order.PutUint32(d[4:], 26)
		check("main image metadata", d, true)
	}
}

// TIFF entries for thumbnail directories sharing one payload.
type thumbnailField struct {
	tag, typ uint16
	value    uint32
}

func thumbnailExif(order binary.ByteOrder, dirs [][]thumbnailField, payload []byte) []byte {
	// Reuse the orientation-only IFD0. The referenced data follows the
	// last directory, and the next-directory pointers form a chain.
	d := completeStripExif(order, 1, 1, 1, []uint32{1})[:26]
	dataPos := len(d)
	for _, fields := range dirs {
		dataPos += 6 + len(fields)*12
	}
	for i, fields := range dirs {
		start := len(d)
		d = append(d, make([]byte, 6+12*len(fields))...)
		order.PutUint16(d[start:], uint16(len(fields)))
		for j, field := range fields {
			entry := d[start+2+j*12:]
			order.PutUint16(entry, field.tag)
			order.PutUint16(entry[2:], field.typ)
			order.PutUint32(entry[4:], 1)
			switch field.tag {
			case 0x212: // Inline pair of equal horizontal and vertical factors.
				order.PutUint32(entry[4:], 2)
				order.PutUint16(entry[10:], uint16(field.value))
			case 0x111, 0x201:
				field.value = uint32(dataPos)
			case 0x117, 0x202:
				field.value = uint32(len(payload))
			}
			if field.typ == 3 {
				order.PutUint16(entry[8:], uint16(field.value))
			} else {
				order.PutUint32(entry[8:], field.value)
			}
		}
		if i+1 < len(dirs) {
			order.PutUint32(d[len(d)-4:], uint32(len(d)))
		}
	}
	return append(d, payload...)
}

// Only one JPEG range is stored. Each referring directory can independently
// omit a dimension, or give it as a SHORT (width) or LONG (height).
func TestJPEGThumbnailDimensions(t *testing.T) {
	p := singlePixelPNG(t, 2)
	var jpg bytes.Buffer
	requireOK(t, jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 15, 10)), nil))
	for _, order := range []binary.ByteOrder{le, be} {
		for _, compression := range []bool{false, true} {
			for _, tc := range []struct {
				dirs [][2]uint32
				good bool
			}{
				{[][2]uint32{{15, 10}}, true}, {[][2]uint32{{16, 10}}, false}, {[][2]uint32{{15, 9}}, false},
				{[][2]uint32{{15, 0}, {0, 10}, {0, 0}}, true}, {[][2]uint32{{0, 10}, {16, 0}}, false},
				{[][2]uint32{{15, 10}, {0, 9}}, false}, {[][2]uint32{{15, 0}, {0, 65546}}, false},
			} {
				var dirs [][]thumbnailField
				for _, dims := range tc.dirs {
					var fields []thumbnailField
					if dims[0] != 0 {
						fields = append(fields, thumbnailField{0x100, 3, dims[0]})
					}
					if dims[1] != 0 {
						fields = append(fields, thumbnailField{0x101, 4, dims[1]})
					}
					if compression {
						fields = append(fields, thumbnailField{0x103, 3, 6})
					}
					dirs = append(dirs, append(fields, thumbnailField{0x201, 4, 0}, thumbnailField{0x202, 4, 0}))
				}
				exif := thumbnailExif(order, dirs, jpg.Bytes())
				raw := bytes.Join([][]byte{p[:33], chunk("eXIf", exif), p[33:]}, nil)
				b := parsed(t, tableOf("A"+tagged("png", raw)+"B<td>NEXT"))
				want, pixels, text := Report{Sheets: 1, Rows: 1, Broken: 1}, 0, "A[图片: FAKE…]B"
				if tc.good {
					want, pixels, text = Report{Sheets: 1, Rows: 1, Embedded: 1, Media: 1}, 151, "AB"
				}
				if b.Report != want || b.images.pixels != pixels || b.Sheets[0].Rows[0][0].Text != text || b.Sheets[0].Rows[0][1].Text != "NEXT" {
					t.Errorf("%v compression=%t %v: %+v, pixels=%d", order, compression, tc.dirs, b.Report, b.images.pixels)
				}
			}
		}
	}
}

func TestRGBThumbnailDefaultSamples(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, order := range []binary.ByteOrder{le, be} {
		for _, explicit := range []bool{false, true} {
			for _, tc := range []struct {
				width, length uint32
				good          bool
			}{
				{8, 4, false}, {8, 11, false}, {8, 12, true},
				// Nine bits per row occupy two bytes even in the final row.
				{3, 7, false}, {3, 8, true},
			} {
				fields := []thumbnailField{{0x100, 4, tc.width}, {0x101, 4, 4}}
				if explicit {
					fields = append(fields, thumbnailField{0x103, 3, 1})
				}
				fields = append(fields, thumbnailField{0x106, 3, 2}, thumbnailField{0x111, 4, 0},
					thumbnailField{0x116, 4, 4}, thumbnailField{0x117, 4, 0})
				d := thumbnailExif(order, [][]thumbnailField{fields}, make([]byte, tc.length))
				name := fmt.Sprintf("%v compression=%t width=%d length=%d", order, explicit, tc.width, tc.length)
				checkPNGChunks(t, name, p, chunk("eXIf", d), tc.good)
			}
		}
	}
}

func TestYCbCrThumbnailChannels(t *testing.T) {
	p := singlePixelPNG(t, 2)
	for _, order := range []binary.ByteOrder{le, be} {
		for _, explicit := range []bool{false, true} {
			for _, tc := range []struct {
				sub, samples, length uint32
				good                 bool
			}{
				// 8x4, one bit per component. One byte per luma row
				// alone cannot describe either of the two chroma channels.
				{1, 0, 4, false}, {1, 0, 11, false}, {1, 0, 12, true},
				{1, 1, 12, false}, {1, 2, 12, false}, {1, 3, 12, true},
				{2, 0, 5, false}, {2, 0, 6, true}, {2, 1, 6, false},
				{2, 3, 5, false}, {2, 3, 6, true},
				{0, 0, 5, false}, {0, 0, 6, true},
			} {
				fields := []thumbnailField{{0x100, 4, 8}, {0x101, 4, 4}}
				if explicit {
					fields = append(fields, thumbnailField{0x103, 3, 1})
				}
				fields = append(fields, thumbnailField{0x106, 3, 6}, thumbnailField{0x111, 4, 0})
				if tc.samples != 0 {
					fields = append(fields, thumbnailField{0x115, 3, tc.samples})
				}
				fields = append(fields, thumbnailField{0x116, 4, 4}, thumbnailField{0x117, 4, 0})
				if tc.sub != 0 {
					fields = append(fields, thumbnailField{0x212, 3, tc.sub})
				}
				d := thumbnailExif(order, [][]thumbnailField{fields}, make([]byte, tc.length))
				name := fmt.Sprintf("%v explicit=%t sub=%d samples=%d length=%d", order, explicit, tc.sub, tc.samples, tc.length)
				checkPNGChunks(t, name, p, chunk("eXIf", d), tc.good)
			}
		}
	}
}
