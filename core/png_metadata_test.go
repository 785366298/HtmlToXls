package core

import (
	"bytes"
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
