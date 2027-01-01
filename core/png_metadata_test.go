package core

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"testing"
)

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
		}
		// The 1x1 PNG also costs one pixel. Stop before decoding a
		// thumbnail that would exceed the cumulative pixel limit.
		raw := bytes.Join([][]byte{p[:33], chunk("eXIf", d), p[33:]}, nil)
		for _, left := range []int{12, 13} {
			book := Book{images: imageBudget{pixels: bookPixels - left}}
			cell := Cell{}
			src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
			text := book.image(&Sheet{}, &cell, src, "FAKE")
			if left == 12 && (book.Report != (Report{Limit: 1}) || text != "[图片: FAKE]" || len(book.media) != 0) ||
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
