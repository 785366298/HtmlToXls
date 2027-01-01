package core

import (
	"math"
	"strings"
	"testing"
)

func TestWideGlyphs(t *testing.T) {
	for _, r := range "‱Ⅷ⇔⟺⑳Æ※↔↦↹⇌№☑☐☏▣☂℃℉✓✔✖✿℅™←→⤔⏩⬅⬆⬇⭤⬜⬛⊕∈⊆⊗≔⌘∏∠≪≫ЖШЩЮЫМæœ⁂⁉⅒ↈↀↂ₩😀" {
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

func TestPrintTailWidths(t *testing.T) {
	for _, r := range "ŴǄǇǊǱǢǼʤǶΜΨϢ⁘⁙⁓₪₨₼⋘⋙⨌ƜƢɯɰɱʣʥẀẂẄẆẈ℻⁗ԽախպლᐌᐒᐓᴂᴔⱮⱲⱳ⸎⸏ⓂᐫᐮᑃᓊᓜᓨᔞᔡᘵᘻᙜᲓȸ" {
		for _, n := range []int{30, 41, 42, 45} {
			for _, role := range []string{"td", "th"} {
				label := "FAKE-" + strings.Repeat(string(r), n) + "-END"
				b := parsed(t, "<table><tr><"+role+">"+label+"<td>NEXT</table>")
				if err := b.Write(&faultWriter{1 << 20}); err != nil {
					t.Fatal(err)
				}
				s := b.Sheets[0]
				c := s.Rows[0][0]
				if c.Text != label || s.Rows[0][1].Text != "NEXT" || s.widths[0] < 70 ||
					(n >= 41 || strings.ContainsRune("⋘⋙⨌℻⸎⸏Ⓜ", r)) && (!c.wrap || s.heights[0] < 40) {
					t.Errorf("%s %c × %d: width %d height %d wrap %t", role, r, n, s.widths[0], s.heights[0], c.wrap)
				}
			}
		}
	}
}

func TestHanLineBreaks(t *testing.T) {
	for _, tc := range []struct {
		n, count int
		sep      string
		lines    int
	}{
		{21, 8, "‐", 5}, {21, 14, "‐", 8}, {21, 16, "‐", 9}, {21, 18, "‐", 10},
		{21, 20, "‐", 11}, {21, 22, "‐", 12}, {43, 10, "‐", 11},
		{21, 16, " ", 8}, {21, 16, "-", 8}, {21, 16, "/", 8}, {21, 16, "–", 8},
	} {
		text := strings.Repeat(strings.Repeat("中", tc.n)+tc.sep, tc.count-1) + "N" + strings.Repeat("中", tc.n-5) + "-END"
		c := Cell{Text: text, pixels: textPixels(text), Across: 1, Down: 1}
		for _, mixed := range []bool{false, true} {
			if mixed {
				c.images = []picture{{media: &media{w: 96, h: 96}}}
			}
			if got := wrappedLines(&c, 582, false); got != tc.lines {
				t.Errorf("%+v mixed=%t: got %d lines", tc, mixed, got)
			}
		}
	}
}

func TestLastSegment(t *testing.T) {
	for _, tc := range []struct {
		glyph, sep     string
		n, runs, lines int
	}{
		{"O", "-", 28, 18, 18}, {"G", "-", 28, 18, 18}, {"Q", "/", 28, 18, 18}, {"G", "/", 28, 18, 18},
		{"Ю", " ", 22, 18, 18}, {"Ẅ", " ", 28, 18, 18}, {"0", "-", 79, 10, 20}, {"A", "/", 67, 10, 20},
		{"G", "/", 28, 40, 40},
		{"Ɱ", " ", 28, 18, 18}, {"ᴂ", "-", 28, 18, 18}, {"Ⱳ", "/", 28, 18, 18},
		{"Խ", "-", 28, 18, 18}, {"ლ", "/", 28, 18, 18}, {"ᐒ", " ", 28, 18, 18},
		{"Ɱ", " ", 28, 40, 40}, {"Ⱳ", "/", 28, 40, 40},
	} {
		text := strings.Repeat(strings.Repeat(tc.glyph, tc.n)+tc.sep, tc.runs-1) + "N" + strings.Repeat(tc.glyph, tc.n-1) + "-END"
		c := Cell{Text: text, pixels: textPixels(text)}
		for _, mix := range []bool{false, true} {
			if mix {
				c.images = []picture{{media: &media{w: 96, h: 96}}}
			}
			if got := wrappedLines(&c, 582, false); got != tc.lines {
				t.Errorf("%+v mix=%t: got %d lines", tc, mix, got)
			}
		}
	}
}

func TestSegmentLayout(t *testing.T) {
	for _, tc := range []struct {
		glyph, sep          string
		length, words, down int
	}{
		{"æ", "/", 24, 18, 1}, {"æ", "/", 24, 40, 2},
		{"μ", " ", 38, 18, 1}, {"μ", " ", 38, 40, 2},
		{"ⵋ", " ", 27, 18, 1}, {"ⵋ", " ", 27, 40, 2},
		{"0", "-", 42, 18, 1}, {"A", "/", 34, 18, 1}, {"Ŵ", " ", 26, 18, 1},
		{"→", " ", 22, 7, 1}, {"→", " ", 22, 10, 1}, {"→", " ", 22, 18, 1},
		{"0", " ", 42, 40, 2}, {"0", " ", 42, 64, 3},
	} {
		word := strings.Repeat(tc.glyph, tc.length)
		txt := strings.Repeat(word+tc.sep, tc.words-1) + "N" + word + "-END"
		for _, mix := range []bool{false, true} {
			c := Cell{Across: 1, Down: tc.down, Text: txt, pixels: textPixels(txt)}
			s := Sheet{Columns: 1, Rows: make([][]Cell, tc.down)}
			limit := 544
			if mix {
				c.images = []picture{{media: &media{w: 96, h: 96}}}
				s.count, limit = 1, 511
			}
			s.Rows[0] = []Cell{c}
			s.layout()
			base := make([]int, tc.down+1)
			for i, h := range s.heights {
				if h > limit {
					t.Fatalf("%+v: row exceeds cap %v", tc, s.heights)
				}
				base[i+1] = base[i] + h
			}
			if base[tc.down] < tc.words*16 || s.Rows[0][0].Text != txt {
				t.Errorf("%+v: insufficient space or changed text, rows %v", tc, s.heights)
			}
			if mix {
				a := s.pictures[0].anchor
				y := func(i int) float64 { return float64(base[a[i]]) + float64(a[i+1]*s.heights[a[i]])/256 }
				if y(2) < float64(tc.words*16+3) || math.Abs(y(6)-y(2)-96) > 1 || y(6) > float64(base[tc.down]-3) {
					t.Errorf("%+v: rows %v image y %.2f..%.2f", tc, s.heights, y(2), y(6))
				}
			}
		}
	}
}

func TestBoldSegmentHeight(t *testing.T) {
	for _, tc := range []struct {
		g   string
		n   int
		sep string
	}{
		{"r", 58, " "}, {"i", 87, "-"}, {"f", 69, "/"}, {"l", 87, " "}, {"fill", 19, " "},
	} {
		word := strings.Repeat(tc.g, tc.n)
		// A pair fits one regular line. Each bold word needs its own line.
		for _, runs := range []int{18, 40} {
			down := 1
			if runs == 40 {
				down = 2
			}
			prefix := strings.Repeat(word+tc.sep, runs-1)
			for _, mixed := range []bool{false, true} {
				last := word[:len(word)-5]
				if mixed {
					last = (word + word)[:len(word)*145/100]
				}
				text := prefix + "N" + last + "-END"
				c := Cell{Across: 1, Down: down, Text: text, pixels: textPixels(text)}
				s := Sheet{Columns: 1, Header: true, Rows: make([][]Cell, down)}
				if mixed {
					c.images = []picture{{media: &media{w: 96, h: 96}}}
					s.count = 1
				}
				if n := wrappedLines(&c, 582, false); n > runs/2+1 {
					t.Errorf("regular %+v: %d lines for %d words", tc, n, runs)
				}
				s.Rows[0] = []Cell{c}
				s.layout()
				total := 0
				for _, h := range s.heights {
					total += h
				}
				if total < runs*20+6 || s.Rows[0][0].Text != text {
					t.Errorf("bold %+v: %d words, heights %v", tc, runs, s.heights)
				}
				if mixed {
					a := s.pictures[0].anchor
					y := func(j int) float64 {
						px := float64(s.heights[a[j]]*a[j+1]) / 256
						for _, h := range s.heights[:a[j]] {
							px += float64(h)
						}
						return px
					}
					if y(2) < float64(runs*20+9) || math.Abs(y(6)-y(2)-96) > 1 {
						t.Errorf("%+v: %d words, image y %.2f..%.2f", tc, runs, y(2), y(6))
					}
				}
			}
		}
	}
}

func TestSpacedImageSize(t *testing.T) {
	for _, tc := range []struct {
		g string
		n int
	}{
		{"0", 37}, {"0", 38}, {"A", 30}, {"A", 31}, {"B", 30}, {"1", 38}, {"W", 21}, {"X", 29},
		{"中", 20}, {"∈", 23}, {"⊗", 23}, {"Ж", 23}, {"↑", 33}, {"✓", 25},
		{"C", 29}, {"D", 29}, {"M", 26}, {"m", 26}, {"a", 37}, {"a", 38},
		{"F", 29}, {"F", 30}, {"F", 31}, {"T", 30}, {"T", 31}, {"T", 32},
		{"中", 21}, {"x", 37}, {"x", 39}, {"W", 23}, {"↑", 35}, {"✓", 26}, {"∈", 25}, {"⊗", 25},
		{"b", 37}, {"b", 38}, {"e", 37}, {"e", 38}, {"s", 41}, {"s", 42}, {"s", 43},
		{"J", 35}, {"J", 36}, {"J", 37}, {"L", 35}, {"L", 36}, {"L", 37}, {"I", 73},
		{"Ш", 23}, {"⊗", 26}, {"↦", 26}, {"⇄", 26}, {"↤", 26}, {"Æ", 20}, {"Æ", 21},
		{"œ", 20}, {"œ", 21}, {"œ", 22}, {"l", 74}, {"r", 60}, {"f", 56}, {"q", 37},
		{"v", 41}, {"z", 41}, {"i", 85}, {"Œ", 21}, {"Ψ", 24}, {"Ω", 24}, {"Ł", 31},
		{"t", 66}, {"y", 41}, {"Z", 31}, {"R", 30}, {"w", 30}, {"é", 38}, {"á", 38}, {"ü", 38}, {"ñ", 38},
		{"ö", 38}, {"ç", 43}, {"ß", 34}, {"Д", 29}, {"Ε", 32}, {"α", 31}, {"β", 35}, {"θ", 37}, {"σ", 35},
		{"Ɱ", 24}, {"Խ", 23}, {"ᐒ", 22}, {"⸎", 18}, {"⸎", 19}, {"⸎", 20}, {"!", 77}, {".", 76},
		{"_", 38}, {":", 76}, {";", 76},
		// Wider columns for fallback fonts must not force a shorter image.
		{"ᐫ", 20}, {"ᐮ", 19}, {"ᑃ", 21}, {"ᓊ", 21}, {"ᓜ", 20}, {"ᓨ", 20}, {"ᔞ", 19}, {"ᔡ", 19},
		{"ᘵ", 21}, {"ᘻ", 19}, {"ᙜ", 23}, {"Დ", 23}, {"ᐌ", 26}, {"ᐁ", 32}, {"ᐓ", 21}, {"ᗼ", 22},
		{"ᐼ", 26}, {"ᑘ", 24}, {"ᙧ", 23}, {"ᙢ", 23}, {"ᓍ", 20}, {"ᕾ", 20}, {"ᘈ", 24}, {"ᔹ", 26}, {"Თ", 22}, {"Ლ", 19},
	} {
		txt := strings.Repeat(strings.Repeat(tc.g, tc.n)+" ", 23) + "N" + strings.Repeat(tc.g, tc.n-5) + "-END"
		c := Cell{Across: 1, Down: 1, Text: txt, pixels: textPixels(txt),
			images: []picture{{media: &media{w: 96, h: 232}}}}
		s := Sheet{Columns: 1, Rows: [][]Cell{{c}}, count: 1}
		s.layout()
		a := s.pictures[0].anchor
		w := float64((a[5]-a[1])*colTwips(s.widths[0])) / (15 * 1024)
		top, h := float64(a[3]*s.heights[0])/256, float64((a[7]-a[3])*s.heights[0])/256
		if top < 12*16+3 || math.Abs(w-96) > 1 || math.Abs(h-232) > 1 || s.heights[0] > 511 {
			t.Errorf("%+v: y %.2f size %.2f × %.2f", tc, top, w, h)
		}
	}
}

func TestWordWrapHeight(t *testing.T) {
	for _, word := range []string{strings.Repeat("0", 42), strings.Repeat("A", 34), strings.Repeat("Ж", 27)} {
		for _, words := range []int{6, 12, 15, 18} {
			txt := strings.Repeat(word+" ", words-1) + "N" + string([]rune(word)[5:]) + "-END"
			for _, mix := range []bool{false, true} {
				c := Cell{Across: 1, Down: 1, Text: txt, pixels: textPixels(txt)}
				s := Sheet{Columns: 1}
				if mix {
					c.images = []picture{{media: &media{w: 96, h: 96}}}
					s.count = 1
				}
				s.Rows = [][]Cell{{c}}
				s.layout()
				h := s.heights[0]
				if !s.Rows[0][0].wrap || s.Rows[0][0].Text != txt || h < words*16 || h > 511 {
					t.Errorf("%d words, mix=%t, row height %d", words, mix, h)
				}
				if mix {
					a := s.pictures[0].anchor
					top, bottom := float64(a[3]*h)/256, float64(a[7]*h)/256
					if top < float64(words*16+3) || math.Abs(bottom-top-96) > 1 || bottom > float64(h-3) {
						t.Errorf("%d words, row %d, y %.2f..%.2f", words, h, top, bottom)
					}
				}
			}
		}
	}
}

func TestTallMixedImages(t *testing.T) {
	for _, glyph := range []string{"∈", "Ж", "⊗", "∈Ж⊗"} {
		txt := "FAKE-" + strings.Repeat(glyph, 700/len([]rune(glyph))) + "-END"
		c := Cell{Text: txt, pixels: textPixels(txt), Across: 1, Down: 1,
			images: []picture{{media: &media{w: 96, h: 232}}}}
		s := Sheet{Columns: 1, count: 1, Rows: [][]Cell{{c}}}
		s.layout()
		a := s.pictures[0].anchor
		h := s.heights[0]
		w := float64((a[5]-a[1])*colTwips(s.widths[0])) / (15 * 1024)
		top, bottom := float64(a[3]*h)/256, float64(a[7]*h)/256
		if h > 511 || top < 16*15 || bottom > float64(h-3) || math.Abs(w-96) > 1 || math.Abs(bottom-top-232) > 1 {
			t.Errorf("%s: row %d, width %.2f, y %.2f..%.2f", glyph, h, w, top, bottom)
		}
	}
}

func TestMixedSymbolImages(t *testing.T) {
	for _, glyph := range []string{"↑", "✓", "→", "ℹ", "☆", "⬅", "→↑✓⬅"} {
		for _, n := range []int{60, 600, 850, 880, 900} {
			txt := "FAKE-" + strings.Repeat(glyph, n/len([]rune(glyph))) + "-END"
			c := Cell{Text: txt, pixels: textPixels(txt), Across: 1, Down: 1,
				images: []picture{{media: &media{w: 96, h: 96}}}}
			s := Sheet{Columns: 1, count: 1, Rows: [][]Cell{{c}}}
			s.layout()
			a := s.pictures[0].anchor
			h := float64(s.heights[0])
			top, bottom := float64(a[3])*h/256, float64(a[7])*h/256
			w := float64((a[5]-a[1])*colTwips(s.widths[0])) / (15 * 1024)
			if !s.Rows[0][0].wrap || h > 511 || top < 40 || bottom > h-3 ||
				math.Abs(w-96) > 1 || math.Abs(bottom-top-96) > 1 {
				t.Errorf("%s x %d: row %.0f, image width %.2f, y %.2f..%.2f", glyph, n, h, w, top, bottom)
			}
		}
	}
}

func TestMergedImageHeights(t *testing.T) {
	cell := func(col, down, h int) Cell {
		return Cell{Col: col, Across: 1, Down: down, images: []picture{{media: &media{w: 8, h: h}}}}
	}
	check := func(prefix string, lead, merged int, neighbors ...int) {
		t.Helper()
		var s Sheet
		s.Columns = 2
		var source []int
		if prefix == "covered" || prefix == "wrapped" {
			if lead != 0 {
				for range 2 {
					source = append(source, len(s.Rows))
					s.Rows = append(s.Rows, []Cell{cell(0, 1, lead)})
				}
				lead = 0
			}
			source = append(source, len(s.Rows), len(s.Rows))
			txt := "A"
			if prefix == "wrapped" {
				txt = strings.Repeat(txt, 200)
			}
			s.Rows = append(s.Rows, []Cell{cell(0, 2, 100), cell(1, 1, 503)}, []Cell{{Col: 1, Across: 1, Down: 1, Text: txt, pixels: textPixels(txt)}})
		} else if prefix != "" {
			s.Header = prefix == "th"
			s.Rows = append(s.Rows, []Cell{{Across: 1, Down: 1, Text: "FAKE", pixels: textPixels("FAKE")}})
		}
		if lead > 0 {
			source = append(source, len(s.Rows))
			s.Rows = append(s.Rows, []Cell{cell(0, 1, lead)})
		}
		mergeIndex := len(source)
		source = append(source, len(s.Rows))
		for i, h := range neighbors {
			var row []Cell
			if i == 0 {
				row = append(row, cell(0, len(neighbors), merged))
			}
			if h > 0 {
				row = append(row, cell(1, 1, h))
				source = append(source, len(s.Rows))
			}
			s.Rows = append(s.Rows, row)
		}
		s.count = len(source)
		s.layout()
		if len(s.pictures) != s.count {
			t.Fatal(merged, s.heights, len(s.pictures))
		}
		base := make([]int, len(s.Rows)+1)
		for i, h := range s.heights {
			if h < 24 || h > 511 {
				t.Fatal(merged, s.heights)
			}
			base[i+1] = base[i] + h
		}
		for i, p := range s.pictures {
			a := p.anchor
			origin := base[source[i]]
			if i != mergeIndex && s.heights[source[i]] < p.h+8 {
				t.Fatal("image exceeds row", p.h, s.heights)
			}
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
					t.Errorf("%v image %d Calc=%t rows %v: %.6f..%.6f", merged, i, calc, s.heights, top, bottom)
				}
			}
		}
	}
	// Zero denotes an empty neighbor. In the 532 case only the middle
	// row can grow, both outer rows already need all 511 px.
	for _, group := range [][]int{
		{805, 441, 437}, {751, 441, 437}, {831, 440, 438},
		{831, 440, 434}, {501, 440, 438}, {683, 440, 439},
		{532, 503, 0, 503}, {805, 441, 437, 0, 0}, {1250, 441, 437, 439},
	} {
		check("", 0, group[0], group[1:]...)
	}
	// Leading padding can change the merge origin even when the
	// third row's absolute position remains the same.
	for _, lead := range []int{0, 16} {
		for _, h := range []int{1020, 1022, 1024} {
			check("", lead, h, 502, 503, 503)
		}
	}
	// All image rows are full. Only the text row can move the grid.
	check("td", 0, 1019, 503, 503, 503)
	check("th", 503, 1019, 503, 503, 503)
	// Only a row below the preceding merged picture has spare height.
	check("wrapped", 0, 1019, 503, 503, 503)
	check("covered", 503, 1019, 503, 503, 503)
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

// The last run may share a line with its predecessor. Slashes and
// hyphens have different break boundaries in the same fallback font.
func TestFallbackBreaks(t *testing.T) {
	for _, tc := range []struct {
		glyph, sep string
		n          int
		head       bool
		lines      int
	}{
		{"æ", "/", 23, false, 10},
		{"⑩", " ", 24, false, 10}, {"⑩", " ", 25, true, 10},
		{"⑪", " ", 24, false, 18}, {"⑪", " ", 25, true, 18},
		{"⑲", " ", 24, false, 18}, {"⑳", " ", 25, true, 18},
		{"æ", "-", 24, false, 10}, {"æ", " ", 24, false, 10},
		{"μ", " ", 38, false, 18}, {"μ", " ", 37, false, 10},
		{"ⵋ", " ", 27, false, 18}, {"ⵋ", " ", 25, true, 18},
		{"ᐮ", "/", 19, false, 17}, {"ᐮ", "/", 18, false, 9},
		{"ᐮ", "-", 19, false, 10}, {"ᐮ", " ", 19, false, 10},
		{"ᐮ", "/", 16, true, 10}, {"ᣀ", "-", 22, true, 18},
		{"ᣆ", " ", 21, false, 18}, {"ᣆ", " ", 21, true, 18},
		{"Ꮊ", " ", 24, false, 18}, {"Ꮊ", " ", 24, true, 18},
	} {
		word := strings.Repeat(tc.glyph, tc.n)
		text := strings.Repeat(word+tc.sep, 17) + "N" + word + "-END"
		c := Cell{Text: text, pixels: textPixels(text)}
		if got := wrappedLines(&c, 582, tc.head); got != tc.lines {
			t.Errorf("%+v: got %d lines", tc, got)
		}
	}
}

func TestDigraphBreaks(t *testing.T) {
	for _, head := range []bool{false, true} {
		for _, n := range []int{24, 26} {
			for _, sep := range []string{" ", "/", "-"} {
				for _, runs := range []int{18, 40} {
					a, b := strings.Repeat("ȸ", n), strings.Repeat("ȸ", n+1)
					c := Cell{Text: strings.Repeat(a+sep+b+sep, runs/2-1) + a + sep + "N" + b + "-END"}
					want := runs
					if !head && n == 24 && sep == " " {
						want = runs/2 + 1
					}
					if got := wrappedLines(&c, 582, head); got != want {
						t.Errorf("bold=%t length=%d sep=%q runs=%d: %d lines, want %d", head, n, sep, runs, got, want)
					}
				}
			}
		}
	}
}

// A slash can leave space for another segment on the same line. Check
// both sides of the measured break, including a shortened final word.
func TestSlashPanelBoundaries(t *testing.T) {
	for _, tc := range []struct {
		glyph string
		n     int
		head  bool
	}{
		{"æ", 23, false}, {"æ", 23, true}, {"μ", 37, false},
		{"Խ", 23, false}, {"Խ", 22, true}, {"σ", 31, true}, {"ᐮ", 18, false},
	} {
		for _, n := range []int{tc.n, tc.n + 1} {
			word := strings.Repeat(tc.glyph, n)
			c := Cell{Text: strings.Repeat(word+"/", 23) + "N" + strings.Repeat(tc.glyph, n-5) + "-END"}
			lines := wrappedLines(&c, 582, tc.head)
			if n == tc.n && (lines < 12 || lines > 13) || n > tc.n && lines < 23 {
				t.Errorf("%+v length %d: got %d lines", tc, n, lines)
			}
		}
	}
}

// Exercise both sides of the space-separated word boundary. Long rows
// must reserve text space even when the full image no longer fits.
func TestPanelWrapBoundaries(t *testing.T) {
	check := func(glyph string, n int, head, full bool) {
		t.Helper()
		txt := strings.Repeat(strings.Repeat(glyph, n)+" ", 23) + "N" + strings.Repeat(glyph, n-5) + "-END"
		c := Cell{Across: 1, Down: 1, Text: txt, pixels: textPixels(txt),
			images: []picture{{media: &media{w: 96, h: 232}}}}
		s := Sheet{Header: head, Columns: 1, Rows: [][]Cell{{c}}, count: 1}
		s.layout()
		a := s.pictures[0].anchor
		top := float64(a[3]*s.heights[0]) / 256
		h := float64((a[7]-a[3])*s.heights[0]) / 256
		if (math.Abs(h-232) <= 1) != full || !full && top < 23*16 {
			t.Errorf("%s × %d, header=%t: top %.2f, height %.2f", glyph, n, head, top, h)
		}
	}
	// Calc fits space-separated pairs up to the indicated run length
	// in a 582 px text area. Check both sides in both font weights.
	for _, tc := range []struct {
		glyph         string
		regular, bold int
	}{
		{"∝", 30, 30}, {"≡", 37, 37}, {"∴", 34, 31}, {"µ", 37, 37},
	} {
		check(tc.glyph, tc.regular, false, true)
		check(tc.glyph, tc.regular+1, false, false)
		check(tc.glyph, tc.bold, true, true)
		check(tc.glyph, tc.bold+1, true, false)
	}
	for _, tc := range []struct {
		glyph string
		n     int
		full  bool
	}{
		{"–", 39, true}, {"–", 40, false}, {"–", 41, false},
		{"∂", 31, true}, {"∂", 33, true}, {"≈", 30, true}, {"≈", 32, true},
		{"∃", 31, true}, {"∃", 33, true}, {"№", 19, true}, {"№", 21, true},
		{"ǽ", 23, true}, {"ǽ", 25, false}, {"∇", 30, true}, {"∇", 32, true},
		{"ȸ", 24, true}, {"ȸ", 25, false}, {"①", 24, true}, {"⑪", 24, false},
		{"ω", 27, true}, {"ω", 28, false}, {"μ", 37, true}, {"μ", 38, false},
		{"%", 25, true}, {"!", 79, true}, {"|", 81, true}, {"[", 63, true},
		{"@", 21, true}, {"@", 22, false}, {"®", 29, true}, {"®", 30, false},
		{"φ", 33, true}, {"φ", 34, false}, {"★", 24, true}, {"★", 25, false},
		{"#", 38, true}, {"#", 39, true}, {"#", 40, false},
		{"Å", 32, true}, {"Å", 33, false}, {"æ", 24, true}, {"æ", 25, false},
		{"Я", 30, true}, {"Я", 31, false}, {"—", 22, true}, {"…", 22, false},
		{"r", 65, true}, {"i", 98, true}, {"β", 38, true}, {"θ", 39, true},
		{"ᐮ", 19, true}, {"ᐮ", 20, false}, {"ᣆ", 20, true}, {"ᣆ", 21, false},
		{"ḿ", 27, false}, {"ᵯ", 27, false}, {"ᐫ", 21, false}, {"Დ", 24, false},
		{"ᔞ", 20, false}, {"ᙱ", 14, false}, {"Ლ", 20, false},
	} {
		check(tc.glyph, tc.n, false, tc.full)
	}
}

func TestFullwidthColumnWidths(t *testing.T) {
	for i, g := range []rune("ＭＷW@%M") {
		label := strings.Repeat(string(g), 20)
		b := parsed(t, tableOf(label+"<td>NEXT"))
		if err := b.Write(&faultWriter{1 << 20}); err != nil {
			t.Fatal(err)
		}
		s := b.Sheets[0]
		if got, want := s.widths[0], []int{44, 44, 41, 41, 41, 33}[i]; got != want {
			t.Errorf("%c: column width %d, want %d", g, got, want)
		}
		if s.Rows[0][0].Text != label || s.Rows[0][1].Text != "NEXT" {
			t.Errorf("%c: text changed", g)
		}
	}
}

// Maximum combined length of two successive runs at 582 px, measured
// in Calc with a space, hyphen and slash respectively. One more symbol
// makes each run need its own line, even with a shortened final segment.
func TestSymbolPairBoundaries(t *testing.T) {
	for _, tc := range []struct {
		glyphs        string
		regular, bold [3]int
	}{
		{"∝", [3]int{61, 61, 60}, [3]int{61, 61, 60}},
		{"≡", [3]int{74, 74, 73}, [3]int{74, 74, 73}},
		{"∴∵", [3]int{68, 67, 66}, [3]int{62, 61, 61}},
		{"µ", [3]int{75, 75, 74}, [3]int{75, 75, 74}},
		{"μ", [3]int{75, 75, 74}, [3]int{71, 70, 70}},
		{"∊", [3]int{60, 60, 59}, [3]int{58, 57, 56}},
		{"∋", [3]int{50, 49, 48}, [3]int{48, 48, 47}},
		{"∠", [3]int{48, 48, 47}, [3]int{48, 48, 47}},
		{"∥", [3]int{87, 86, 85}, [3]int{87, 86, 85}},
		{"⊂⊃⊆⊇", [3]int{52, 51, 50}, [3]int{52, 51, 50}},
		{"≪≫", [3]int{41, 41, 40}, [3]int{41, 41, 40}},
		{"∅", [3]int{50, 49, 48}, [3]int{50, 50, 49}},
	} {
		checkPairBoundaries(t, tc.glyphs, tc.regular, tc.bold, 0)
	}
}

// Vary the number of segments and final word as well as the weight. A
// near-boundary pair must fit without disabling wrapping for later pairs.
func TestMixedWrapThresholds(t *testing.T) {
	for _, tc := range []struct {
		glyph         string
		regular, bold int
	}{
		{"A", 64, 60}, {"X", 64, 64}, {"C", 60, 60}, {"I", 155, 155},
		{"t", 155, 130}, {"f", 155, 130}, {"r", 130, 111}, {"i", 195, 155},
		{"W", 45, 45}, {"α", 74, 70}, {"ω", 55, 51}, {"θ", 77, 80},
		{"↑", 86, 86}, {"≢", 43, 43}, {"≔", 43, 40},
	} {
		for weight, limit := range []int{tc.regular, tc.bold} {
			for _, n := range []int{limit, limit + 1} {
				a, b := strings.Repeat(tc.glyph, n/2), strings.Repeat(tc.glyph, n-n/2)
				txt := strings.Repeat(a+"-"+b+"-", 10) + "Z"
				c := Cell{Across: 1, Down: 1, Text: txt, pixels: textPixels(txt),
					images: []picture{{media: &media{w: 96, h: 232}}}}
				s := Sheet{Columns: 1, Header: weight == 1, Rows: [][]Cell{{c}}, count: 1}
				s.layout()
				anchor := s.pictures[0].anchor
				w := float64((anchor[5]-anchor[1])*colTwips(s.widths[0])) / (15 * 1024)
				h := float64((anchor[7]-anchor[3])*s.heights[0]) / 256
				full := math.Abs(w-96) <= 1 && math.Abs(h-232) <= 1
				if full != (n == limit) {
					t.Errorf("glyph %s, total %d, bold %t: %.2f × %.2f", tc.glyph, n, s.Header, w, h)
				}
			}
		}
	}
	// A short opening pair does not determine how the rest of the cell fits.
	c := Cell{Across: 1, Down: 1, Text: "A-A-" + strings.Repeat(strings.Repeat("A", 40)+"-", 21) + "END",
		images: []picture{{media: &media{w: 96, h: 232}}}}
	c.pixels = textPixels(c.Text)
	s := Sheet{Columns: 1, Rows: [][]Cell{{c}}, count: 1}
	s.layout()
	if top := float64(s.pictures[0].anchor[3]*s.heights[0]) / 256; top < 21*16 {
		t.Fatalf("long suffix only received %.2f px", top)
	}
}

// In Calc these unequal pairs fit up to different totals for a space, a
// retained hyphen and a slash. Test one more letter too: overpacking can
// hide an entire line even though the shared string is still complete.
func TestUnequalWrapBoundaries(t *testing.T) {
	for _, tc := range []struct {
		glyphs        string
		regular, bold [3]int
	}{
		{"ijl", [3]int{196, 195, 194}, [3]int{157, 155, 155}},
		{"I", [3]int{157, 155, 155}, [3]int{157, 155, 155}},
		{"ft", [3]int{157, 155, 155}, [3]int{131, 130, 129}},
		{"r", [3]int{131, 130, 129}, [3]int{112, 111, 110}},
		{"ABKÁ", [3]int{65, 64, 64}, [3]int{60, 60, 59}},
		{"XEPSVY", [3]int{65, 64, 64}, [3]int{65, 64, 64}},
		{"CHNÇ", [3]int{60, 60, 59}, [3]int{60, 60, 59}},
		{"W", [3]int{46, 45, 45}, [3]int{46, 45, 45}},
		{"α", [3]int{75, 74, 74}, [3]int{71, 70, 69}},
		{"↑∣", [3]int{87, 86, 85}, [3]int{87, 86, 85}},
		{"≅", [3]int{52, 51, 50}, [3]int{52, 51, 50}},
		{"≢", [3]int{43, 43, 42}, [3]int{43, 43, 42}},
		{"≔", [3]int{43, 43, 42}, [3]int{41, 40, 39}},
	} {
		checkPairBoundaries(t, tc.glyphs, tc.regular, tc.bold, 1)
	}
}

func checkPairBoundaries(t *testing.T, glyphs string, regular, bold [3]int, skew int) {
	t.Helper()
	for _, g := range glyphs {
		for weight, limits := range [][3]int{regular, bold} {
			for i, sep := range []string{" ", "-", "/"} {
				for _, total := range []int{limits[i], limits[i] + 1} {
					n := total/2 - skew
					a, b := strings.Repeat(string(g), n), strings.Repeat(string(g), total-n)
					c := Cell{Text: strings.Repeat(a+sep+b+sep, 11) + a + sep + "N" + strings.Repeat(string(g), total-n-5) + "-END"}
					got := wrappedLines(&c, 582, weight == 1)
					if total == limits[i] && (got < 12 || got > 13) || total > limits[i] && (got < 23 || got > 24) {
						t.Errorf("%c total=%d sep=%q bold=%t: got %d lines", g, total, sep, weight == 1, got)
					}
				}
			}
		}
	}
}

func TestNarrowSpaceTextAndPicture(t *testing.T) {
	a, b := strings.Repeat("i", 97), strings.Repeat("i", 100)
	for _, runs := range []int{18, 24} {
		for _, ph := range []int{0, 96, 232} {
			text := strings.Repeat(a+" "+b+" ", runs/2-1) + a + " N" + b[5:] + "-END"
			c := Cell{Across: 1, Down: 1, Text: text, pixels: textPixels(text)}
			if ph > 0 {
				c.images = []picture{{media: &media{w: 96, h: ph}}}
			}
			s := Sheet{Columns: 1, Rows: [][]Cell{{c}}, count: len(c.images)}
			s.layout()
			if got := wrappedLines(&c, 582, false); got != runs {
				t.Errorf("%d segments, image height %d: %d lines", runs, ph, got)
			}
			height := s.heights[0]
			if ph == 0 {
				if height < runs*20 {
					t.Errorf("%d segments: row only %d px", runs, height)
				}
				continue
			}
			anchor := s.pictures[0].anchor
			top := float64(anchor[3]*height) / 256
			h := float64((anchor[7]-anchor[3])*height) / 256
			if top < float64(runs*15) || ph == 96 && math.Abs(h-96) > 1 || ph == 232 && h >= 231 {
				t.Errorf("%d segments, image height %d: top %.2f height %.2f", runs, ph, top, h)
			}
		}
	}
}

// Exercise mixed runs on either side of the same 582 px boundary that
// drives both row height and the picture's top edge.
func TestMixedLatinWrap(t *testing.T) {
	for _, tc := range []struct {
		a, b, sep string
		n, m      int
		bold      bool
	}{
		{"f", "W", " ", 120, 10, false},
		{"I", "W", " ", 120, 10, false},
		{"D", "D", "-", 28, 32, false},
		{"Å", "Å", " ", 30, 35, false},
		{"É", "É", "/", 30, 34, false},
		{"Ü", "Ü", "/", 28, 31, true},
		{"C", "E", " ", 28, 35, true},
		{"B", "i", "-", 28, 83, true},
	} {
		for _, m := range []int{tc.m, tc.m + 1} {
			a, b := strings.Repeat(tc.a, tc.n), strings.Repeat(tc.b, m)
			c := Cell{Text: strings.Repeat(a+tc.sep+b+tc.sep, 11) + a + tc.sep + "N" + strings.Repeat(tc.b, m-5) + "-END"}
			lines := wrappedLines(&c, 582, tc.bold)
			if m == tc.m && (lines < 12 || lines > 13) || m > tc.m && lines < 23 {
				t.Errorf("%+v second run %d: %d lines", tc, m, lines)
			}
		}
	}
}

// Calc prints these mixtures in 12–14 or 23–24 lines. For a slash,
// reversing the order can change which pair fits after the first break.
func TestMixedLatinLineCounts(t *testing.T) {
	for _, tc := range []struct {
		a, sep, b   string
		n, m, lines int
		head        bool
	}{
		{"D", "/", "B", 38, 23, 23, false}, {"D", "/", "W", 20, 30, 23, false},
		{"D", "-", "i", 37, 75, 24, false}, {"D", " ", "I", 39, 56, 24, false},
		{"D", "-", "M", 22, 33, 23, false}, {"D", "-", "r", 19, 89, 24, false},
		{"D", "/", "W", 37, 17, 23, true}, {"D", "-", "M", 22, 33, 23, true},
		{"D", "-", "t", 19, 89, 24, true}, {"D", "/", "i", 32, 89, 14, false},
		{"C", " ", "W", 33, 21, 12, false}, {"W", " ", "C", 21, 33, 12, false},
		{"W", " ", "I", 28, 62, 13, false}, {"W", " ", "M", 33, 15, 12, false},
		{"W", " ", "a", 22, 41, 13, false}, {"W", " ", "t", 28, 62, 13, false},
		{"B", "/", "W", 33, 22, 12, false}, {"W", "/", "D", 13, 42, 13, false},
		{"B", "-", "O", 45, 14, 23, true}, {"W", "-", "X", 14, 45, 12, true},
	} {
		a := strings.Repeat(tc.a, tc.n) + tc.sep
		b := strings.Repeat(tc.b, tc.m) + tc.sep
		c := Cell{Text: strings.Repeat(a+b, 11) + a + "N" + strings.Repeat(tc.b, tc.m-5) + "-END"}
		if got := wrappedLines(&c, 582, tc.head); got != tc.lines {
			t.Errorf("%+v: got %d lines", tc, got)
		}
	}
}

// For each separator, the first two runs plus their break allowance
// use 90111, 90112 and 90113 font units respectively in Calc.
func TestLatinBreakPrecision(t *testing.T) {
	for _, tc := range []struct {
		a, sep, b   string
		n, m, lines int
	}{
		{"i", " ", "I", 93, 83, 4}, {"D", " ", "I", 44, 43, 6}, {"D", " ", "O", 25, 33, 6},
		{"B", "-", "i", 22, 129, 4}, {"D", "-", "I", 40, 52, 6}, {"D", "-", "O", 18, 39, 6},
		{"O", "/", "i", 40, 52, 3}, {"D", "/", "O", 29, 28, 5}, {"a", "/", "i", 14, 158, 4},
	} {
		pair := strings.Repeat(tc.a, tc.n) + tc.sep + strings.Repeat(tc.b, tc.m) + tc.sep
		c := Cell{Text: strings.Repeat(pair, 3) + "Z"}
		if got := wrappedLines(&c, 582, false); got != tc.lines {
			t.Errorf("%+v: got %d lines", tc, got)
		}
	}
}

// The same glyph counts straddle Calc's line limit when the letter,
// separator, or weight changes. A lost break repeats on every line.
func TestMixedSymbolBreaks(t *testing.T) {
	for _, tc := range []struct {
		a, sep, b   string
		n, m, lines int
		bold        bool
	}{
		{"W", "-", "∠", 24, 23, 23, false},
		{"l", " ", "∠", 116, 20, 23, false},
		{"l", "-", "β", 120, 29, 23, false},
		{"T", " ", "β", 33, 41, 24, false},
		{"W", " ", "∋", 26, 22, 12, false},
		{"l", "-", "∈", 89, 27, 12, false},
		{"T", "/", "∆", 46, 24, 12, false},
		{"r", " ", "π", 75, 27, 12, false},
		{"W", "/", "∋", 26, 20, 13, true},
		{"W", "/", "∋", 27, 19, 23, true},
		{"l", "/", "∠", 52, 32, 23, true},
		{"r", "-", "β", 56, 35, 12, true},
		{"T", " ", "ω", 41, 22, 12, true},
		{"l", " ", "φ", 38, 46, 12, true},
		{"l", "/", "Œ", 84, 18, 12, true},
		{"D", " ", "∝", 35, 26, 23, false},
		{"i", "/", "μ", 96, 38, 23, false},
		{"A", " ", "∝", 23, 40, 23, false},
		{"0", " ", "μ", 32, 45, 24, false},
		{"D", "/", "%", 17, 34, 12, false},
		{"i", "-", "!", 117, 62, 13, false},
		{"i", "-", "Æ", 123, 16, 12, false},
		{"i", "-", "∅", 85, 28, 12, false},
		{"D", "-", "ø", 31, 34, 12, false},
		{"D", "-", "&", 37, 20, 12, false},
		{"D", " ", "∴", 14, 48, 12, true},
		{"D", " ", "∴", 15, 47, 23, true},
		{"W", "-", "∝", 12, 45, 12, true},
		{"W", "-", "∅", 25, 23, 23, true},
		{"D", "/", "∅", 14, 38, 23, true},
		{"i", " ", "∝", 91, 26, 23, true},
		{"0", "-", "$", 49, 29, 13, true},
		{"D", " ", "€", 22, 51, 13, false},
	} {
		a, b := strings.Repeat(tc.a, tc.n), strings.Repeat(tc.b, tc.m)
		text := strings.Repeat(a+tc.sep+b+tc.sep, 11) + a + tc.sep + "N" + strings.Repeat(tc.b, tc.m-5) + "-END"
		if got := wrappedLines(&Cell{Text: text}, 582, tc.bold); got != tc.lines {
			t.Errorf("%+v: got %d lines", tc, got)
		}
	}
}

// Report whole font units for the character metrics probes. Production
// line fitting keeps the fractional part for symbols in mixed runs.
func segmentWidth(s string, width int, head bool) int {
	return segmentTicks(s, width*ticksPerUnit, head) / ticksPerUnit
}

func TestNarrowLetterAdvances(t *testing.T) {
	for bold, width := range []int{455, 569} {
		for _, g := range []string{"i", "j", "l"} {
			for _, sep := range []string{" ", "-", "/"} {
				s := strings.Repeat(g, 100) + sep
				got := segmentWidth(s, 90111, bold == 1) - segmentWidth(sep, 90111, bold == 1)
				if got != 100*width {
					t.Errorf("%s before %q bold=%d: net advance %d", g, sep, bold, got)
				}
			}
		}
	}
}

// At 582 px the pairs use 90111.96 and 90112.04 units. Converting
// either symbol run to whole units would make both pairs wrap.
func TestFractionalSymbolBreaks(t *testing.T) {
	for _, tc := range []struct {
		prefix         string
		symbols, lines int
	}{
		{strings.Repeat("W", 20) + strings.Repeat("r", 33) + strings.Repeat("E", 8), 12, 4},
		{strings.Repeat("W", 21) + strings.Repeat("i", 15) + strings.Repeat("E", 17), 13, 6},
	} {
		pair := tc.prefix + " " + strings.Repeat("∝", tc.symbols) + " "
		c := &Cell{Text: strings.Repeat(pair, 3) + "END"}
		if got := wrappedLines(c, 582, false); got != tc.lines {
			t.Errorf("%d symbols: got %d lines, want %d", tc.symbols, got, tc.lines)
		}
	}
}
