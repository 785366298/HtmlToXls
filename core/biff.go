package core

import (
	"fmt"
	"unicode/utf16"
)

const recordSize = 8224

func (o *output) record(id int, b []byte) {
	for {
		size := min(len(b), recordSize)
		o.put(words(id, size))
		o.put(b[:size])
		b = b[size:]
		if len(b) == 0 {
			return
		}
		id = 0x3c
	}
}
func (o *output) rec(id int, v ...int) { o.record(id, words(v...)) }
func (o *output) bof(kind int)         { o.rec(0x809, 0x600, kind, 0xdbb, 0x7cc, 0x41, 0, 6, 0) }
func (o *output) styles() {
	for i := 0; i < 2; i++ {
		weight, color, flags := 400, 0x7fff, 0
		if i == 1 {
			weight, color, flags = 700, 9, 1
		}
		font := words(200, flags, color, weight, 0)
		font = append(font, 0, 2, 0, 0, 5, 0)
		font = append(font, "Arial"...)
		o.record(0x31, font)
	}
	// XF 0..15 are style XFs. XF 16 is the Normal cell default with no border.
	for i := 0; i <= 24; i++ {
		font, flags, align, used := 0, 0, 0x10, 0xfc
		border, fill, colors := 0, 0, 0x20c0
		if i < 16 {
			flags = 0xfff5
			used = 0xf4
		}
		if i >= 17 {
			style := i - 17
			border = 0x1111 | 22<<16 | 22<<23
			fill = 22 | 22<<7
			align = 0x11
			if style&1 != 0 {
				font = 1
				align = 0x12
				fill |= 1 << 26
				colors = 18 | 65<<7
			}
			if style&2 != 0 {
				align |= 8
			}
			if style&4 != 0 {
				align &= 15
			}
		}
		xf := words(font, 0, flags, align, used<<8)
		xf = word(dword(dword(xf, border), fill), colors)
		o.record(0xe0, xf)
	}
	o.rec(0x293, 0x8000, 0xff00)
}
func (o *output) titles(sheets []*Sheet) {
	// Internal SupBook, one XTI per sheet, local built-in Print_Titles.
	o.rec(0x1ae, len(sheets), 0x401)
	for start := 0; start < len(sheets); {
		n := min((recordSize-2)/6, len(sheets)-start)
		x := words(n)
		for j := start; j < start+n; j++ {
			x = append(x, words(0, j, j)...)
		}
		o.record(0x17, x)
		start += n
	}
	for i, s := range sheets {
		if !s.Header {
			continue
		}
		b := words(0x20, 0x0100, 11, 0, i+1, 0, 0)
		b = append(b, 0, 7, 0x3b)
		b = append(b, words(i, 0, 0, 0, 255)...)
		o.record(0x18, b)
	}
}
func (o *output) sst(ss []string, total int) {
	id := 0xfc
	buf := make([]byte, 0, recordSize)
	buf = dword(dword(buf, total), len(ss))
	flush := func() { o.record(id, buf); id = 0x3c; buf = buf[:0] }
	for _, s := range ss {
		if len(buf)+7 > recordSize {
			flush()
		}
		buf = append(word(buf, units(s)), 1)
		for _, r := range s {
			n := 2
			if r > 65535 {
				n = 4
			}
			if len(buf)+n > recordSize {
				flush()
				buf = append(buf, 1)
			}
			if n == 4 {
				h, l := utf16.EncodeRune(r)
				buf = word(buf, int(h))
				r = l
			}
			buf = word(buf, int(r))
		}
	}
	flush()
}
func (b *Book) writeBIFF(o *output) error {
	ids := map[string]int{}
	var unique []string
	var widths []int
	total := 0
	for _, s := range b.Sheets {
		for r, row := range s.Rows {
			for k := range row {
				c := &row[k]
				if c.Text == "" {
					continue
				}
				id, ok := ids[c.Text]
				if !ok {
					id = len(unique)
					ids[c.Text] = id
					unique = append(unique, c.Text)
					widths = append(widths, textPixels(c.Text))
				}
				c.sid = id
				c.pixels = widths[id]
				if r == 0 && s.Header {
					c.pixels = (c.pixels*11 + 9) / 10
				}
				total++
			}
		}
		s.layout()
	}
	o.bof(5)
	o.rec(0x42, 1200)
	o.rec(0x3d, 0, 0, 0x3fcf, 0x2a4e, 0x38, 0, 0, 1, 600)
	o.rec(0x22, 0)
	o.styles()
	var offsets []int
	for _, s := range b.Sheets {
		offsets = append(offsets, o.offset+4)
		data := append(words(0, 0, 0), byte(units(s.Name)), 1)
		o.record(0x85, wide(data, s.Name))
	}
	o.titles(b.Sheets)
	if len(b.media) > 0 {
		o.record(0xeb, b.drawingGroup())
	}
	o.sst(unique, total)
	o.rec(0x0a)
	dg := 0
	for i, s := range b.Sheets {
		pos := o.offset
		o.seek(offsets[i])
		o.put(dword(nil, pos-512))
		o.seek(pos)
		if len(s.pictures) > 0 {
			dg++
		}
		s.writeSheet(o, i, dg)
		if o.err != nil {
			return o.err
		}
		if o.offset > 0x7fffffff {
			return fmt.Errorf("超过工作簿容量")
		}
	}
	return nil
}
func (s *Sheet) writeSheet(o *output, index, dg int) {
	o.bof(0x10)
	o.rec(0x81, 0x05c1)
	wide := 0
	for i, w := range s.widths[:s.Columns] {
		o.rec(0x7d, i, i, 256*w, 16, 2, 0)
		wide += w
	}
	orient := 2
	if wide > 95 {
		orient = 0
	}
	setup := words(9, 100, 1, 1, 0, orient, 300, 300)
	// Header/footer margins of 0.5 inches.
	setup = append(setup, words(0, 0, 0, 0x3fe0, 0, 0, 0, 0x3fe0, 1)...)
	o.record(0xa1, setup)
	o.record(0x200, append(dword(dword(nil, 0), len(s.Rows)), words(0, s.Columns, 0)...))
	merges := words(0)
	flush := func() {
		if len(merges) > 2 {
			le.PutUint16(merges, uint16((len(merges)-2)/8))
			o.record(0xe5, merges)
			merges = words(0)
		}
	}
	// Emit a ROW block followed by its cell records. Include the covered BLANKs
	// to carry borders around the perimeter of a merged range.
	var active [maxColumns]struct{ end, xf int }
	for base := 0; base < len(s.Rows); base += 32 {
		end := min(len(s.Rows), base+32)
		for i := base; i < end; i++ {
			o.rec(0x208, i, 0, s.Columns, 15*s.heights[i], 0, 0, 0x140, 0)
		}
		for i := base; i < end; i++ {
			row := s.Rows[i]
			head := i == 0 && s.Header
			for k, col := 0, 0; col < s.Columns; col++ {
				xf := 17
				if head {
					xf++
				}
				if active[col].end > i {
					xf = active[col].xf
				} else if k < len(row) && row[k].Col == col {
					c := &row[k]
					k++
					if c.wrap {
						xf += 2
					}
					if len(c.images) > 0 && c.Text != "" {
						xf += 4
					}
					if c.Down > 1 || c.Across > 1 {
						merges = append(merges, words(i, i+c.Down-1, col, col+c.Across-1)...)
						for j := col; j < col+c.Across; j++ {
							active[j].end = i + c.Down
							active[j].xf = xf
						}
					}
					if c.Text != "" {
						o.record(0xfd, dword(words(i, col, xf), c.sid))
						continue
					}
				}
				o.rec(0x201, i, col, xf)
			}
		}
	}
	for len(merges) > 2+8*1027 {
		o.record(0xe5, append(words(1027), merges[2:2+8*1027]...))
		merges = merges[8*1027:]
	}
	flush()
	if len(s.pictures) > 0 {
		s.draw(o, dg)
	}
	flags := 0xbe
	if index == 0 {
		flags |= 0x600
	}
	o.rec(0x23e, flags, 0, 0, 0x40, 0, 0, 0, 0, 0)
	o.rec(0x41, 0, 1, 1, 0, 2)
	o.record(0x1d, []byte{2, 1, 0, 0, 0, 0, 0, 1, 0, 1, 0, 1, 0, 0, 0})
	o.rec(10)
}
