package core

import (
	"math"
	"testing"
)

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
				start, end, _ := verticalSpan(heights, y, y+1)
				if pixels(end) <= pixels(start) || math.Abs(pixels(end)-float64(y+1)) > 1 {
					t.Fatalf("rows %v, target %d..%d, got %+v..%+v", heights, y, y+1, start, end)
				}
			}
		}
	}
}
