package core

import (
	"math"
	"strings"
	"testing"
)

func TestWideGlyphs(t *testing.T) {
	for _, r := range "‱Ⅷ⇔⟺⑳Æ※↔↦↹⇌№☑☐☏▣☂℃℉✓✔✖✿℅™←→" {
		text := "FAKE-" + strings.Repeat(string(r), 30) + "-END"
		b := parsed(t, tableOf(text+"<td>NEXT"))
		if err := b.Write(&faultWriter{1 << 20}); err != nil {
			t.Fatal(err)
		}
		s := b.Sheets[0]
		c := &s.Rows[0][0]
		if c.Text != text || s.widths[0] < 72 || s.widths[0] > 80 ||
			(strings.ContainsRune("‱Ⅷ⟺", r) && (!c.wrap || s.heights[0] <= 24)) {
			t.Errorf("%c: width %d, height %d, cell %+v", r, s.widths[0], s.heights[0], c)
		}
	}
}

func TestMergedImageHeights(t *testing.T) {
	cell := func(col, down, h int) Cell {
		return Cell{Col: col, Across: 1, Down: down, images: []picture{{media: &media{w: 8, h: h}}}}
	}
	// The first height is the merged picture, then one per adjacent row.
	// Zero denotes an empty row. In the 532 case only the middle row
	// can grow, both outer rows already need all 511 px.
	for _, group := range [][]int{
		{805, 441, 437}, {751, 441, 437}, {831, 440, 438},
		{831, 440, 434}, {501, 440, 438}, {683, 440, 439},
		{532, 503, 0, 503}, {805, 441, 437, 0, 0}, {1250, 441, 437, 439},
	} {
		s := Sheet{Columns: 2, count: 1, Rows: make([][]Cell, len(group)-1)}
		s.Rows[0] = []Cell{cell(0, len(s.Rows), group[0])}
		source := []int{0}
		for r, h := range group[1:] {
			if h != 0 {
				s.Rows[r] = append(s.Rows[r], cell(1, 1, h))
				source = append(source, r)
				s.count++
			}
		}
		s.layout()
		if len(s.pictures) != s.count {
			t.Fatal(group, s.heights, len(s.pictures))
		}
		base := make([]int, len(s.Rows)+1)
		for i, h := range s.heights {
			if h < group[i+1]+8 || h > 511 {
				t.Fatal(group, s.heights)
			}
			base[i+1] = base[i] + h
		}
		for i, p := range s.pictures {
			a := p.anchor
			origin := base[source[i]]
			for _, calc := range []bool{false, true} {
				coord := func(row, tick int) float64 {
					y := base[row]*256 + s.heights[row]*tick
					if calc {
						rounded := func(v int) int { return (v*635 + 12*256) / (24 * 256) }
						return float64(rounded(y)-rounded(origin*256)) * 24 / 635
					}
					return float64(y)/256 - float64(origin)
				}
				top, bottom := coord(a[2], a[3]), coord(a[6], a[7])
				h := float64(p.h)
				if math.Abs(top-4) > 1 || math.Abs(bottom-4-h) > 1 || math.Abs(bottom-top-h) > 1 {
					t.Errorf("%v image %d Calc=%t rows %v: %.6f..%.6f", group, i, calc, s.heights, top, bottom)
				}
			}
		}
	}
}

func TestEightImageWidths(t *testing.T) {
	for _, widths := range [][]int{
		{4000, 1, 1, 1, 1, 1, 1, 1}, {1, 1, 1, 4000, 1, 1, 1, 1}, {1, 1, 1, 1, 1, 1, 1, 4000},
		{6500, 2, 2, 2, 2, 2, 2, 2}, {100, 100, 100, 100, 100, 100, 100, 100},
	} {
		c := Cell{Across: 1, Down: 1}
		for _, w := range widths {
			c.images = append(c.images, picture{media: &media{w: w, h: 10}})
		}
		s := Sheet{Rows: [][]Cell{{c}}, Columns: 1, count: len(widths)}
		s.layout()
		if len(s.pictures) != 8 {
			t.Fatal(len(s.pictures))
		}
		px := float64(colTwips(s.widths[0])) / 15
		right := 0.0
		for i, p := range s.pictures {
			a := p.anchor
			x1, x2 := float64(a[1])*px/1024, float64(a[5])*px/1024
			if a[0] != 0 || a[4] != 0 || x2 <= x1 || x1-right < 3 || x2 > px-3 {
				t.Fatalf("widths %v, picture %d, anchor %v, previous right %.3f", widths, i, a, right)
			}
			right = x2
		}
	}
}

func TestTallRowAnchors(t *testing.T) {
	for _, same := range []bool{false, true} {
		small := picture{media: &media{w: 8, h: 1}}
		tall := picture{media: &media{w: 8, h: 390}}
		row := []Cell{{Across: 1, Down: 1, images: []picture{small}}}
		if same {
			row[0].images = append(row[0].images, tall)
		} else {
			row = append(row, Cell{Col: 1, Across: 1, Down: 1, images: []picture{tall}})
		}
		s := Sheet{Rows: [][]Cell{row}, Columns: len(row), count: 2}
		s.layout()
		if len(s.pictures) != 2 {
			t.Fatal(len(s.pictures))
		}
		for i, p := range s.pictures {
			a := p.anchor
			y1, y2 := float64(a[3]*s.heights[0])/256, float64(a[7]*s.heights[0])/256
			h := float64(p.h)
			if y2 <= y1 || math.Abs(y1-4) > 1 || math.Abs(y2-4-h) > 1 || math.Abs(y2-y1-h) > 1 {
				t.Errorf("same cell %t, picture %d, row %d, y %.4f..%.4f, height %.4f", same, i, s.heights[0], y1, y2, y2-y1)
			}
		}
	}
}

func TestOnePixelVerticalSpans(t *testing.T) {
	// Cover every one-pixel placement with normal margins and the boundary
	// between two rows of a merge. Reconstruct actual positions from ticks.
	for h := 24; h <= 511; h++ {
		for _, heights := range [][]int{{h}, {h, 511}} {
			first, last := 4, h-5
			if len(heights) == 2 {
				first, last = h-4, h+4
			}
			pixels := func(o ordinate) float64 {
				if o.row >= len(heights) || o.tick < 0 || o.tick > 255 {
					t.Fatalf("invalid ordinate %+v in %v", o, heights)
				}
				y := float64(heights[o.row]*o.tick) / 256
				if o.row == 1 {
					y += float64(h)
				}
				return y
			}
			for y := first; y <= last; y++ {
				start, end, _ := verticalSpan(heights, 0, y, y+1)
				if pixels(end) <= pixels(start) || math.Abs(pixels(end)-float64(y+1)) > 1 {
					t.Fatalf("rows %v, target %d..%d, got %+v..%+v", heights, y, y+1, start, end)
				}
			}
		}
	}
}

func TestCalcTallRowRounding(t *testing.T) {
	// Exercise both the first row and fractional 0.01 mm origins after
	// previous rows. Include rows where a one-pixel picture follows text.
	for _, top := range []int{4, 24} {
		s := Sheet{Columns: 2}
		for h := 280; h <= 503; h++ {
			c := Cell{Across: 1, Down: 1, images: []picture{{media: &media{w: 8, h: 1}}}}
			if top == 24 {
				c.Text, c.pixels = "FAKE", textPixels("FAKE")
			}
			s.Rows = append(s.Rows, []Cell{c, {
				Col: 1, Across: 1, Down: 1, images: []picture{{media: &media{w: 8, h: h}}},
			}})
			s.count += 2
		}
		s.layout()
		if len(s.pictures) != s.count {
			t.Fatal("missing pictures")
		}
		origin := 0
		for i, h := range s.heights {
			if h < i+288 || h > 511 {
				t.Fatalf("row %d: height %d", i, h)
			}
			// Integer 1/256 px -> rounded hundredths of a millimeter.
			rounded := func(ticks int) int {
				return ((origin*256+h*ticks)*2540 + 96*128) / (96 * 256)
			}
			for j, y := range []int{top, 4} {
				p := s.pictures[i*2+j]
				a := p.anchor
				for _, coords := range [][2]float64{
					{float64(a[3]*h) / 256, float64(a[7]*h) / 256},
					{float64(rounded(a[3])-rounded(0)) * 96 / 2540, float64(rounded(a[7])-rounded(0)) * 96 / 2540},
				} {
					start, end := coords[0], coords[1]
					if end <= start || math.Abs(start-float64(y)) > 1 || math.Abs(end-float64(y+p.h)) > 1 || math.Abs(end-start-float64(p.h)) > 1 {
						t.Fatalf("row %d, image %d, origin %d, height %d, got %v", i, j, origin, h, coords)
					}
				}
			}
			origin += h
		}
	}
}
