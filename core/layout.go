package core

import (
	"math"
	"slices"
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
		case r == '\u2e3a': // two-em dash
			n += 30
		case r == '\u2e3b': // three-em dash
			n += 45
		case r == '‱' || r >= 0x2160 && r <= 0x217f || r >= 0x27f5 && r <= 0x27ff:
			// Per ten thousand, Roman numerals and long arrows may exceed one em.
			n += 21
		case r >= 0x2e80 || r >= 0x1100 && r <= 0x11ff || r >= 0x2460 && r <= 0x24ff ||
			r >= 0x21d0 && r <= 0x21ff || strings.ContainsRune("…—―⋯‰※ÆŒ", r):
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
	budget := width - 4*(len(c.images)+1)
	widths := make([]int, len(c.images))
	w, h := 0, 0
	for i, p := range c.images {
		widths[i] = p.w
		w += p.w
		h = max(h, p.h)
	}
	// Reserve one pixel for each image that would otherwise shrink below
	// that minimum, then fit the others proportionally in the remaining space.
	slices.Sort(widths)
	for _, v := range widths {
		if v*budget >= w {
			break
		}
		budget--
		w -= v
	}
	return min(1.0, float64(budget)/float64(w), float64(max(1, available))/float64(h))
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

func verticalBounds(heights []int, px int) [2]ordinate {
	row := 0
	for row < len(heights)-1 && px >= heights[row] {
		px -= heights[row]
		row++
	}
	h := heights[row]
	lo := px * 256 / h
	hi := (px*256 + h - 1) / h
	bounds := [2]ordinate{
		{row, lo, float64(lo*h)/256 - float64(px)},
		{row, hi, float64(hi*h)/256 - float64(px)},
	}
	if hi == 256 {
		bounds[1].row++
		bounds[1].tick = 0
	}
	return bounds
}

// Compare both ends jointly. A tick is always less than two pixels on
// image rows, so the nearest bottom is within one pixel. A rounded-up
// boundary in a merged area is tick zero of the following row.
func verticalSpan(heights []int, origin, top, bottom int) (start, end ordinate, worst float64) {
	worst = math.Inf(1)
	// Calc rounds absolute coordinates to 0.01 mm, including the row
	// origin. One pixel is 635/24 such units at 96 dpi.
	base := math.Round(float64(origin) * 635 / 24)
	calcError := func(target int, err float64) float64 {
		absolute := math.Round((float64(origin+target) + err) * 635 / 24)
		return (absolute-base)*24/635 - float64(target)
	}
	ends := verticalBounds(heights, bottom)
	for _, a := range verticalBounds(heights, top) {
		ca := calcError(top, a.err)
		for _, b := range ends {
			if a.row > b.row || a.row == b.row && a.tick >= b.tick || math.Abs(b.err) > 1 {
				continue
			}
			cb := calcError(bottom, b.err)
			err := max(math.Abs(a.err), math.Abs(b.err), math.Abs(a.err-b.err),
				math.Abs(ca), math.Abs(cb), math.Abs(ca-cb))
			if err < worst {
				start, end, worst = a, b, err
			}
		}
	}
	return start, end, worst
}

func (s *Sheet) position(i, origin int, c *Cell, place bool) float64 {
	heights := s.heights[i : i+c.Down]
	h := 0
	for _, px := range heights {
		h += px
	}
	width := s.areaWidth(c)
	y := min(s.textHeight(c, i == 0 && s.Header)+4, h-5)
	scale := imageScale(c, width, h-y-4)
	worst := 0.0
	x := 4.0
	for _, p := range c.images {
		ph := max(1, int(math.Round(scale*float64(p.h))))
		start, end, err := verticalSpan(heights, origin, y, y+ph)
		worst = max(worst, err)
		if !place {
			continue
		}
		// Round cumulative edges so individual rounding errors cannot add up.
		right := x + max(1.0, scale*float64(p.w))
		col, dx := s.horizontal(c.Col, c.Across, int(math.Round(x)), false)
		col2, dx2 := s.horizontal(c.Col, c.Across, int(math.Round(right)), true)
		s.pictures = append(s.pictures, shape{p, [8]int{col, dx, i + start.row, start.tick, col2, dx2, i + end.row, end.tick}})
		x = right + 4
	}
	return worst
}

// After 24 pixels the fractional part of the Calc origin repeats. Keep
// the least padding for each possible offset, preferring plans within one
// pixel. This lets an earlier row absorb a rounding error at the 511 px cap.
type heightPlan struct {
	prev                 *heightPlan
	row, height, padding int
	excess               float64
}

func (p *heightPlan) better(q *heightPlan) bool {
	return q == nil || p.excess < q.excess || p.excess == q.excess && p.padding < q.padding
}

func (s *Sheet) placeImages() {
	const period = 24
	plans := [period]*heightPlan{{}}
	origin := 0
	for i, row := range s.Rows {
		var cells []*Cell
		for k := range row {
			if len(row[k].images) > 0 {
				cells = append(cells, &row[k])
			}
		}
		if len(cells) == 0 {
			origin += s.heights[i]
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
		var next [period]*heightPlan
		for offset, prev := range plans {
			if prev == nil {
				continue
			}
			// Try 0..8 px first. When no common solution exists in that
			// window, look for the first fit within one rounding period.
			fit := false
			for extra := 0; extra <= period && original+extra <= 511; extra++ {
				s.heights[i] = original + extra
				worst := 0.0
				for _, c := range cells {
					worst = max(worst, s.position(i, origin+offset, c, false))
				}
				fit = fit || worst <= 1
				if extra <= 8 || fit {
					k := (offset + extra) % period
					plan := heightPlan{prev, i, original + extra, prev.padding + extra, prev.excess + max(0, worst-1)}
					if plan.better(next[k]) {
						next[k] = &plan
					}
				}
				if extra >= 8 && fit {
					break
				}
			}
		}
		plans = next
		s.heights[i] = original
		origin += original
	}
	var best *heightPlan
	for _, plan := range plans {
		if plan != nil && plan.better(best) {
			best = plan
		}
	}
	for p := best; p.prev != nil; p = p.prev {
		s.heights[p.row] = p.height
	}
	origin = 0
	for i, row := range s.Rows {
		for k := range row {
			if len(row[k].images) > 0 {
				s.position(i, origin, &row[k], true)
			}
		}
		origin += s.heights[i]
	}
}
