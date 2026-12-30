package core

import (
	"bufio"
	"fmt"
	"io"
	"unicode/utf16"
)

type output struct {
	stream io.WriteSeeker
	buf    *bufio.Writer
	offset int
	err    error
}

func (o *output) put(b []byte) {
	if o.err != nil {
		return
	}
	var n int
	n, o.err = o.buf.Write(b)
	o.offset += n
}
func (o *output) seek(pos int) {
	if o.err == nil {
		o.err = o.buf.Flush()
	}
	if o.err == nil {
		_, o.err = o.stream.Seek(int64(pos), io.SeekStart)
	}
	o.offset = pos
}
func word(b []byte, n int) []byte  { return le.AppendUint16(b, uint16(n)) }
func dword(b []byte, n int) []byte { return le.AppendUint32(b, uint32(n)) }
func words(v ...int) []byte {
	b := make([]byte, 0, len(v)*2)
	for _, x := range v {
		b = word(b, x)
	}
	return b
}
func wide(b []byte, s string) []byte {
	for _, r := range s {
		if r > 65535 {
			h, l := utf16.EncodeRune(r)
			b = word(b, int(h))
			r = l
		}
		b = word(b, int(r))
	}
	return b
}
func directory(name string, kind byte, child, start, size int) []byte {
	d := make([]byte, 128)
	copy(d, wide(nil, name))
	le.PutUint16(d[64:], uint16(len(name)*2+2))
	d[66] = kind
	d[67] = 1
	copy(d[68:], dword(dword(dword(nil, -1), -1), child))
	copy(d[116:], dword(dword(nil, start), size))
	return d
}

// CFB v3: contiguous Workbook, one directory sector, FAT and extended DIFAT.
// The Workbook is padded past the mini-stream cutoff even for tiny documents.
func (o *output) finishCFB() error {
	size := max(4096, o.offset-512)
	if size > 0x7fffffff {
		return fmt.Errorf("工作簿超出 OLE2 大小限制")
	}
	blocks := (size + 511) / 512
	fat, difat := 0, 0
	for {
		n := (blocks + 1 + fat + difat + 127) / 128
		if n == fat {
			break
		}
		fat = n
		difat = max(0, (fat-109+126)/127)
	}
	first := blocks + 1
	ext := first + fat
	o.put(make([]byte, (blocks+1)*512-o.offset))
	o.put(directory("Root Entry", 5, 1, -2, 0))
	o.put(directory("Workbook", 2, -1, 0, size))
	o.put(make([]byte, 256))
	sector := make([]byte, 512)
	for a := 0; a < fat; a++ {
		for j := 0; j < 128; j++ {
			k := a*128 + j
			v := -1
			switch {
			case k < blocks-1:
				v = k + 1
			case k <= blocks:
				v = -2
			case k < ext:
				v = -3
			case k < ext+difat:
				v = -4
			}
			le.PutUint32(sector[j*4:], uint32(v))
		}
		o.put(sector)
	}
	for a := 0; a < difat; a++ {
		for j := 0; j < 127; j++ {
			k := 109 + a*127 + j
			v := -1
			if k < fat {
				v = first + k
			}
			le.PutUint32(sector[j*4:], uint32(v))
		}
		next := ext + a + 1
		if a == difat-1 {
			next = -2
		}
		le.PutUint32(sector[508:], uint32(next))
		o.put(sector)
	}
	header := make([]byte, 512)
	copy(header, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	copy(header[24:], words(0x3e, 3, 0xfffe, 9, 6))
	if difat == 0 {
		ext = -2
	}
	for j, v := range []int{fat, blocks, 0, 4096, -2, 0, ext, difat} {
		le.PutUint32(header[44+j*4:], uint32(v))
	}
	for j := 0; j < 109; j++ {
		v := -1
		if j < fat {
			v = first + j
		}
		le.PutUint32(header[76+j*4:], uint32(v))
	}
	o.seek(0)
	o.put(header)
	o.seek((1 + extSectorCount(blocks, fat, difat)) * 512)
	return o.err
}
func extSectorCount(blocks, fat, difat int) int { return blocks + 1 + fat + difat }

func (b *Book) Write(dst io.WriteSeeker) error {
	if len(b.Sheets) > 65535 {
		return fmt.Errorf("工作表过多")
	}
	o := &output{stream: dst, buf: bufio.NewWriterSize(dst, 64*1024)}
	o.put(make([]byte, 512))
	if err := b.writeBIFF(o); err != nil {
		return err
	}
	return o.finishCFB()
}
