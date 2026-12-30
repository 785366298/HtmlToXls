package core

import (
	"math"
	"strings"
	"unicode"
)

type shape struct {
	picture
	anchor [8]int
}

// Pixel estimates for Arial 10 at 96 dpi. Wide punctuation needs more
// space than Latin letters even when its Unicode block is not East Asian.
func textPixels(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r) || r == 0x200d:
		case r >= 0x2e80 || r >= 0x1100 && r <= 0x11ff || strings.ContainsRune("…—―⋯‰", r):
			n += 15
		case strings.ContainsRune("W@%Ｍ", r):
			n += 14
		case strings.ContainsRune("Mwm&≪≫", r):
			n += 11
		case strings.ContainsRune(" ilI.,:;!'|", r):
			n += 4
		case strings.ContainsRune("frt-/()[]", r):
			n += 6
		case r > 127 || unicode.IsUpper(r):
			n += 10
		default:
			n += 8
		}
	}

	return n
}
func colTwips(w int) int { return w*111 - 1 }
func (s *Sheet) areaWidth(c *Cell) int {
	twips := 0
	for _, w := range s.widths[c.Col : c.Col+c.Across] {
		twips += colTwips(w)
	}
	return (twips + 7) / 15
}
func widthWanted(c *Cell) int {
	n := 0
	if c.Text != "" {
		n = c.pixels + 19
	}
	if len(c.images) != 0 {
		w := 4
		for _, p := range c.images {
			w += p.w + 4
		}
		n = max(n, w)
	}
	return n
}

// Distribute a deficit over the span without exceeding an individual limit.
func grow(values []int, want int, limit func(int) int) {
	for _, n := range values {
		want -= n
	}
	for want > 0 {
		delta := (want + len(values) - 1) / len(values)
		before := want
		for i, n := range values {
			add := min(want, delta, limit(i)-n)
			values[i] += add
			want -= add
		}
		if want == before {
			break
		}
	}
}
func imageScale(c *Cell, width int, available int) float64 {
	w, h := 0, 0
	for _, p := range c.images {
		w += p.w
		h = max(h, p.h)
	}
	return min(1.0, float64(width-4*(len(c.images)+1))/float64(w), float64(max(1, available))/float64(h))
}
func (s *Sheet) textHeight(c *Cell, head bool) int {
	if c.Text == "" {
		return 0
	}
	pixels := c.pixels
	width := max(1, s.areaWidth(c)-10)
	c.wrap = pixels > width
	if !c.wrap {
		if head {
			return 24
		}
		return 20
	}
	lines := (pixels + width - 1) / width
	return min(544, lines*20+6)
}
func (s *Sheet) layout() {
	s.pictures = nil
	for i := range s.widths {
		s.widths[i] = 4
	}
	s.heights = make([]int, len(s.Rows))
	limits := make([]int, len(s.Rows))
	for i, row := range s.Rows {
		s.heights[i] = 24
		if i == 0 && s.Header {
			s.heights[i] = 32
		}
		for k := range row {
			c := &row[k]
			if len(c.images) != 0 {
				for j := i; j < i+c.Down; j++ {
					limits[j] = 511
				}
			}
			if c.Across == 1 && widthWanted(c) > 0 {
				s.widths[c.Col] = max(s.widths[c.Col], min(80, max(8, (widthWanted(c)*15+111)/111)))
			}
		}
	}
	for i, row := range s.Rows {
		if limits[i] == 0 {
			limits[i] = 544
		}
		for k := range row {
			c := &row[k]
			if c.Across == 1 {
				continue
			}
			w := widthWanted(c)
			if w > 0 {
				cols := s.widths[c.Col : c.Col+c.Across]
				grow(cols, (15*w+c.Across+110)/111, func(int) int { return 80 })
			}
		}
	}
	for _, merged := range []bool{false, true} {
		for i, row := range s.Rows {
			for k := range row {
				c := &row[k]
				if (c.Down > 1) != merged {
					continue
				}
				h := s.textHeight(c, i == 0 && s.Header)
				if len(c.images) > 0 {
					scale := imageScale(c, s.areaWidth(c), 511*c.Down-h-8)
					ph := 1
					for _, p := range c.images {
						ph = max(ph, int(math.Round(scale*float64(p.h))))
					}
					h += ph + 8
				}
				grow(s.heights[i:i+c.Down], h, func(j int) int { return limits[i+j] })
			}
		}
	}
	if s.count == 0 {
		return
	}
	s.placeImages()
}
func (s *Sheet) horizontal(col, span, px int, right bool) (int, int) {
	x := px * 15
	for colEnd := col + span - 1; col < colEnd && x >= colTwips(s.widths[col]); col++ {
		x -= colTwips(s.widths[col])
	}
	w := colTwips(s.widths[col])
	bias := w / 2
	if right {
		bias = 0
	}
	return col, min(1023, (x*1024+bias)/w)
}

type ordinate struct {
	row, tick int
	err       float64
}

func vertical(heights []int, px int) ordinate {
	row := 0
	for row < len(heights)-1 && px >= heights[row] {
		px -= heights[row]
		row++
	}
	h := heights[row]
	n := min(255, (px*256+h/2)/h)
	return ordinate{row, n, float64(n*h)/256 - float64(px)}
}
func (s *Sheet) position(i int, c *Cell, place bool) bool {
	heights := s.heights[i : i+c.Down]
	h := 0
	for _, px := range heights {
		h += px
	}
	width := s.areaWidth(c)
	y := min(s.textHeight(c, i == 0 && s.Header)+4, h-5)
	scale := imageScale(c, width, h-y-4)
	x := 4
	for _, p := range c.images {
		w := max(1, int(math.Round(scale*float64(p.w))))
		ph := max(1, int(math.Round(scale*float64(p.h))))
		start, end := vertical(heights, y), vertical(heights, y+ph)
		if !place {
			if math.Abs(start.err) > .94 || math.Abs(end.err) > .94 || math.Abs(start.err-end.err) > .94 {
				return false
			}
			continue
		}
		if start.row == end.row && start.tick == end.tick {
			if end.tick < 255 && end.err < 0 {
				end.tick++
			} else if start.tick > 0 {
				start.tick--
			} else if start.row > 0 {
				start.row--
				start.tick = 255
			} else {
				end.tick++
			}
		}
		col, dx := s.horizontal(c.Col, c.Across, x, false)
		col2, dx2 := s.horizontal(c.Col, c.Across, x+w, true)
		s.pictures = append(s.pictures, shape{p, [8]int{col, dx, i + start.row, start.tick, col2, dx2, i + end.row, end.tick}})
		x += w + 4
	}
	return true
}
func (s *Sheet) placeImages() {
	for i, row := range s.Rows {
		var cells []*Cell
		for k := range row {
			if len(row[k].images) > 0 {
				cells = append(cells, &row[k])
			}
		}
		if len(cells) == 0 {
			continue
		}
		// Leave room to quantize tiny pictures when adjacent wrapped text
		// alone would saturate the row. A 511 px row has a 1.996 px tick.
		if s.heights[i] == 511 {
			required := 0
			for _, c := range cells {
				for _, p := range c.images {
					required = max(required, p.h+8+s.textHeight(c, i == 0 && s.Header))
				}
			}
			if required <= 503 {
				s.heights[i] = 503
			}
		}
		original := s.heights[i]
		for extra := 0; extra <= 8 && original+extra <= 511; extra++ {
			s.heights[i] = original + extra
			fits := true
			for _, c := range cells {
				if !s.position(i, c, false) {
					fits = false
					break
				}
			}
			if fits {
				break
			}
			s.heights[i] = original
		}
	}
	for i, row := range s.Rows {
		for k := range row {
			if len(row[k].images) > 0 {
				s.position(i, &row[k], true)
			}
		}
	}
}
