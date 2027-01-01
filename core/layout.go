package core

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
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
		n += glyphPixels(r)
	}
	return n
}

// The fallback fonts have large differences even between adjacent
// syllabics. Keep column padding out of the per-word advances.
func fallbackWidths(r rune) (int, int) {
	var m struct{ regular, bold uint16 }
	switch {
	case r >= 0x10a0 && r < 0x10a0+rune(len(asomtavruli)):
		m = asomtavruli[r-0x10a0]
	case r >= 0x13a0 && r < 0x13a0+rune(len(cherokee)):
		m = cherokee[r-0x13a0]
	case r >= 0x1400 && r < 0x1400+rune(len(syllabics)):
		m = syllabics[r-0x1400]
	case r >= 0x18b0 && r < 0x18b0+rune(len(syllabicsExtended)):
		m = syllabicsExtended[r-0x18b0]
	case r >= 0x1c90 && r < 0x1c90+rune(len(mtavruli)):
		m = mtavruli[r-0x1c90]
	case r >= 0x2c00 && r < 0x2c00+rune(len(glagolitic)):
		m = glagolitic[r-0x2c00]
	case r >= 0x2c80 && r < 0x2c80+rune(len(coptic)):
		m = coptic[r-0x2c80]
	case r >= 0x2d00 && r < 0x2d00+rune(len(nuskhuri)):
		m = nuskhuri[r-0x2d00]
	case r >= 0x2d30 && r < 0x2d30+rune(len(tifinagh)):
		m = tifinagh[r-0x2d30]
	}
	return int(m.regular), int(m.bold)
}

func glyphPixels(r rune) int {
	if regular, bold := fallbackWidths(r); regular > 0 {
		return max(10, (max(regular, bold)+lineScale-1)/lineScale+1)
	}
	switch {
	case unicode.Is(unicode.Mn, r) || r == 0x200d:
		return 0
	case r >= 'Ǆ' && r <= 'ǌ' || r >= 'Ǳ' && r <= 'ǳ' || strings.ContainsRune("₨⋘⋙⨌℻", r):
		// Digraphs and compound symbols may span considerably more than one em.
		return 21
	case r >= 0x20a0 && r <= 0x20cf || r >= 'Ẁ' && r <= 'ẉ' ||
		strings.ContainsRune("ŴŵǢǣǼǽǶƜƢɯɰɱʣʤʥ⁓⁗⁘⁙", r) ||
		(unicode.IsUpper(r) || unicode.IsTitle(r)) && (unicode.Is(unicode.Greek, r) || unicode.Is(unicode.Coptic, r)):
		return 16
	case r == '\u2e3a': // two-em dash
		return 30
	case r == '\u2e3b': // three-em dash
		return 45
	case r >= 0x2e0e && r <= 0x2e11 || strings.ContainsRune("⸦⸧⸪⸬⸭⹃Ⓜ", r):
		// Wide editorial marks and circled M in the fallback font.
		return 18
	case r >= 'Ḿ' && r <= 'ṃ' || r >= 'Ớ' && r <= 'ự' && unicode.IsUpper(r) ||
		strings.ContainsRune("֍֎ԹԽԾՊՓՠախպտփֆևდთლრფჶᴂᴔᵫᵯᵺⱮⱲⱳ", r):
		// Wide Armenian, Georgian and Latin forms.
		return 16
	case r == '‱' || r == '⁂' || r >= 0x2047 && r <= 0x2049 ||
		r >= 0x2150 && r <= 0x218f || r >= 0x27f5 && r <= 0x27ff ||
		r >= 0x0460 && unicode.Is(unicode.Cyrillic, r) && unicode.IsUpper(r):
		// Multiple punctuation, number forms and long arrows may exceed one em.
		return 21
	case r >= 0x1f300 && r <= 0x1faff: // pictographs and emoji
		return 18
	case r >= '¼' && r <= '¾':
		return 16
	case r >= 0x2100 && r <= 0x214f || r >= 0x2190 && r <= 0x21ff ||
		r >= 0x2300 && r <= 0x23ff || r >= 0x25a0 && r <= 0x27bf ||
		r >= 0x2900 && r <= 0x297f || r >= 0x2b00 && r <= 0x2bff:
		// Include technical symbols and supplemental arrows. Calc may
		// render these with the same wide fallback as dingbats.
		return 16
	case r >= 0x2e80 || r >= 0x1100 && r <= 0x11ff || r >= 0x2460 && r <= 0x24ff ||
		r >= 0x2200 && r <= 0x22ff || r >= 0x27c0 && r <= 0x27ef || r >= 0x2980 && r <= 0x2aff ||
		unicode.IsUpper(r) && unicode.Is(unicode.Cyrillic, r) || strings.ContainsRune("…—―‰※ÆŒæœ", r):
		return 15
	case strings.ContainsRune("W@%", r):
		return 14
	case unicode.Is(unicode.Cyrillic, r):
		return 12
	case strings.ContainsRune("Mwm&", r):
		return 11
	case strings.ContainsRune(" ilI.,:;!'|", r):
		return 4
	case strings.ContainsRune("frt-/()[]", r):
		return 6
	// Some fallback faces exceed one em even in regular weight.
	case unicode.Is(unicode.Tibetan, r) || unicode.Is(unicode.Ogham, r):
		return 22
	case unicode.Is(unicode.Ethiopic, r) || unicode.Is(unicode.Lao, r) ||
		unicode.Is(unicode.Thai, r) || strings.ContainsRune("ƕƯȸȹϣ", r):
		return 16
	case r > 127 || unicode.IsUpper(r):
		return 10
	default:
		return 8
	}
}

// Keep hundredths of a pixel until the line is packed. These advances are
// based on Arial 10 and Calc PDF word bounds at 96 dpi. Column margins
// (glyphPixels) must not accumulate across all the words in a line.
const lineScale = 100

// A bold stem does not add the same percentage to each glyph. In
// particular two words of narrow letters can fit side by side only in
// regular weight. Use separate advances for the measured faces.
func segmentAdvance(r rune, head bool, end byte) (advance, flowAdjustment int) {
	weight := func(regular, bold int) int {
		if head {
			return bold
		}
		return regular
	}
	if regular, bold := fallbackWidths(r); regular > 0 {
		// At slash boundaries the 1% discount in the regular fallback
		// table can hide a whole line. Use the measured Tifinagh advance.
		if unicode.Is(unicode.Tifinagh, r) {
			regular = (regular*100 + 49) / 99
		}
		return weight(regular, bold), 0
	}
	switch r {
	case '«', '»', '‒', 'ё', 'a', 'e', '_', '#', '$', 'ą', 'а', 'е', '–', '§', 'à', 'á', 'â', 'ã', 'ä', 'å', 'è', 'é', 'ê', 'ë':
		return weight(738, 742), 0
	case '£', '¥', '€':
		// Repeated currency symbols fit slightly more tightly in Calc.
		return weight(722, 742), 0
	case 'η', 'р', 'b', 'd', 'g', 'h', 'n', 'o', 'p', 'q', 'u', 'L', 'Ł', '?', 'о', 'ñ', 'ò', 'ó', 'ô', 'õ', 'ö', 'ù', 'ú', 'û', 'ü':
		return weight(738, 815), 0
	case 'у', 'c', 'J', 'k', 's', 'v', 'x', 'y', 'š', 'ć', 'λ', 'γ', 'κ', 'ν', 'с', 'ç', 'ý', 'ÿ':
		return weight(665, 742), 0
	case 'z':
		return 665, 0
	// Calc's break point depends on whether the separator is kept.
	// Over a pair of long, narrow runs even 0.01 px per letter matters.
	// Regular i/j/l fit 196 per pair with a space, 195 with hyphens,
	// and 194 with slashes in the default 582 px text area.
	case 'i', 'j', 'l':
		if !head {
			if end == '-' || end == '/' {
				return 293, 0
			}
			return 294, 0
		}
		fallthrough
	case 'I', 'f', 't':
		if head && (r == 'f' || r == 't') {
			return 440, 0
		}
		switch end {
		case '-':
			return 369, 0
		case '/':
			return weight(367, 366), 0
		}
		return 367, 0
	case 'ŧ', '[', ']', '!', ':', ';':
		return weight(370, 445), 0
	case '.', ',', 'î', 'í', 'ì', 'ï':
		return 370, 0
	case 'r':
		return weight(440, 515), 0
	case '(', ')', '-':
		// A retained hyphen takes 4.44 px. A slash also needs room
		// for the following glyph, accounted for in wrappedLines.
		return 444, 0
	case '*':
		return 520, 0
	case '+', '=', '~', '<', '>', '×':
		return 778, 0
	case '≠', '±', '÷', '≤', '≥', '√', '≈':
		return 732, 0
	case '∂':
		return 655, 0
	case '∃':
		return weight(837, 901), 0
	case '∇':
		return weight(889, 930), 0
	// Calibrated at the wrap boundaries of consecutive symbol runs
	// in Calc. Some neighboring signs use different fallback faces.
	case '∼', '∽', '∗':
		return 1119, 0
	case '≅', '∓':
		return 1109, 0
	case '∣':
		return 663, 0
	case '≢':
		return 1332, 0
	case '≔':
		return weight(1332, 1404), 0
	case '∝':
		return 938, 0
	case '≡':
		return 771, 0
	case '∴', '∵':
		return weight(849, 926), 0
	case '∊':
		return weight(950, 993), 0
	case '∋':
		return weight(1155, 1187), 0
	case '∠':
		return 1187, 0
	case '∥':
		return 663, 0
	case '⊂', '⊃', '⊆', '⊇':
		return 1109, 0
	case '≪', '≫':
		return 1386, 0
	case '∅':
		return weight(1155, 1135), 0
	case '№':
		return weight(1430, 1486), 0
	// Accented capitals use the advances of their base letters.
	// At 582 px, 60 D's and two hyphens fit, but two slashes don't.
	case 'A', 'K', 'Á', 'Å', 'À', 'Â', 'Ã', 'Ä':
		return weight(885, 955), 0
	case 'X', 'E', 'É', 'È', 'Ê', 'Ë', 'P', 'S', 'V', 'Y':
		return 885, 0
	case 'D', 'H', 'N', 'R', 'U', 'Ü', 'Ù':
		return 955, 0
	// Mixed bold runs (B with i, C with E) resolve a finer boundary
	// than consecutive capitals alone.
	case 'B':
		return weight(885, 953), 0
	case 'C', 'Ç':
		return weight(955, 953), 0
	case 'W':
		// In regular text, 120 f or I, a space and 11 W exceed
		// 582 px. Retained punctuation and bold text use the
		// tighter advance (45 bold W still fit across two slashes).
		if !head && end != '/' && end != '-' {
			return 1252, 0
		}
		return 1250, 0
	case 'Δ', 'В':
		return weight(900, 963), 0
	case 'Ε':
		return 900, 0
	case 'Π', 'Я', 'Ñ':
		return 960, 0
	case 'w':
		return weight(960, 1040), 0
	case 'Ő', 'G', 'O', 'Q', 'Ø', 'Ο', 'Ö', 'О':
		return 1030, 0
	case 'F', 'T', 'Z', 'ß', 'Ż', 'ø', 'Т', '¿', '∆':
		return 815, 0
	case 'M', 'М', '¼':
		return 1100, 0
	case 'm', 'ḿ', 'ṁ', 'ṃ', 'ᵯ':
		return weight(1100, 1190), 0
	case 'æ', 'ǽ', '%':
		return 1186, 0
	case 'ȸ', 'ȹ':
		// At 582 px a 24+25 pair fits in regular with a space,
		// but not with the two retained hyphens or slashes.
		return weight(1179, 1271), 0
	case '@':
		return weight(1354, 1301), 0
	case '|':
		return weight(346, 372), 0
	case '{', '}':
		return weight(444, 519), 0
	case '¡':
		return 444, 0
	case '°':
		return 532, 0
	case '¶':
		return weight(716, 742), 0
	case '•':
		return 467, 0
	case '^':
		return weight(626, 778), 0
	case '©', '®':
		return 982, 0
	case '∞':
		return 950, 0
	case '♠':
		return 708, 0
	case '★', '☆', '♡':
		return 1199, 0
	case '♥':
		return 791, 0
	case 'и', 'й':
		return weight(744, 819), 0
	case 'в':
		return weight(708, 819), 0
	case 'т':
		return weight(611, 652), 0
	case 'я':
		return weight(722, 778), 0
	case 'Д':
		return weight(900, 950), 0
	case 'Б':
		return weight(875, 960), 0
	case 'З':
		return weight(806, 836), 0
	case 'α':
		return weight(768, 812), 0
	case 'β':
		return weight(760, 815), 0
	case 'µ': // Micro sign (U+00B5) has its own bold face.
		return 762, 0
	case 'μ':
		return weight(762, 809), 0
	case 'ω':
		return weight(1041, 1123), 0
	case 'π':
		return weight(919, 1021), 0
	case 'δ':
		return weight(742, 808), 0
	case 'φ':
		return weight(865, 954), 0
	case 'χ':
		return weight(699, 767), 0
	case 'ε':
		return weight(594, 632), 0
	case 'θ':
		return weight(738, 716), 0
	case 'σ':
		return weight(825, 913), 0
	case '∑':
		return 950, 0
	case '∫':
		return 364, 0
	case '◆':
		return 1026, 0
	case '“', '”':
		return weight(444, 667), 0
	case '‘', '’':
		return weight(296, 370), 0
	case '²', '³':
		return 444, 0
	case 'ℓ':
		return weight(431, 651), 0
	case 'τ':
		return weight(527, 595), 0
	case 'ζ':
		return weight(587, 614), 0
	case 'ρ':
		return weight(758, 824), 0
	case 'ψ':
		return weight(950, 1005), 0
	case 'ξ':
		return weight(596, 594), 0
	case 'Γ':
		return weight(734, 802), 0
	case 'Σ':
		return weight(824, 800), 0
	case 'д', 'л':
		return weight(778, 847), 0
	case 'з':
		return weight(611, 663), 0
	case 'б':
		return weight(760, 823), 0
	case 'к':
		return weight(583, 667), 0
	case 'п':
		return weight(722, 806), 0
	case 'н':
		return weight(736, 806), 0
	case 'ч':
		return weight(694, 774), 0
	case 'ж':
		return weight(891, 945), 0
	case 'г':
		return weight(486, 555), 0
	case 'Ɱ':
		return weight(1200, 1260), 0
	case 'Խ':
		return weight(1215, 1268), 0
	case '⸎':
		return weight(1375, 1390), 0
	}
	switch {
	case r >= '0' && r <= '9':
		return weight(738, 742), 0
	case r == 'Ŵ' || r == 'œ' || r >= 'Ẁ' && r <= 'Ẉ' && unicode.IsUpper(r):
		advance = 1250
	case strings.ContainsRune("ɯɰɱ", r):
		advance = 1100
	case r == 'Æ' || r == 'Œ' || r == '…' || r == '—':
		advance = 1325
	case r == 'Ψ':
		advance = 1110
	case r == 'Ω':
		advance = 995
	case r == 'Ж':
		advance = 1250
	case r == 'Ш':
		advance, flowAdjustment = 1220, 80
	case r == 'Ю':
		advance = 1340
	case r >= '①' && r <= '⑩':
		return weight(1199, 1132), 0
	case r >= '⑪' && r <= '⑳':
		// These use a full-em fallback in both weights.
		return 1334, 0
	case r == '∈' || r == '∉' || r == '∌' || r == '∍':
		advance, flowAdjustment = 1155, 45
	case r >= 0x2295 && r <= 0x229f || strings.ContainsRune("↤↦⇄⇆⇌", r):
		advance, flowAdjustment = 1110, 90
	case r == '↑' || r == '↓':
		return 663, weight(187, 272)
	case r == '✓':
		advance, flowAdjustment = 1110, 40
	case r == '←' || r == '→':
		advance, flowAdjustment = 1325, -25
	case r >= 'А' && r <= 'Я':
		advance = 1300
	case unicode.Is(unicode.Han, r) || r == '‐':
		// U+2010 can occupy a full ideograph in a CJK run.
		advance = 1330
	default:
		advance = glyphPixels(r) * lineScale
	}
	if head {
		advance, flowAdjustment = (advance*11+9)/10, flowAdjustment*11/10
	}
	return advance, flowAdjustment
}

func segmentWidth(s string, width int, head bool) int {
	advance, flowAdjustment := 0, 0
	for _, r := range s {
		a, adjustment := segmentAdvance(r, head, s[len(s)-1])
		advance += a
		flowAdjustment += adjustment
	}
	// Long unbroken symbol runs use separate estimates for fallback
	// fonts and the space lost at a character break on each line.
	if advance > width {
		advance += flowAdjustment
	}
	return advance
}

// A space disappears at a line break. A hyphen or slash stays on the
// preceding line. Pack whole segments, splitting only overlong runs.
func wrappedLines(c *Cell, width int, head bool) int {
	if len(c.images) == 0 && !strings.ContainsAny(c.Text, " -/‐–—") {
		return (c.pixels + width - 1) / width
	}
	width *= lineScale
	lines, used := 1, 0
	space := 4 * lineScale
	if head {
		space = 5 * lineScale
	}
	place := func(segment string, gap, reserve int) {
		w := segmentWidth(segment, width, head)
		// A long continuous run may share its first line with a prefix
		// ending in punctuation. Once a line has wrapped, keep the last
		// fragment of each run instead of streaming the next one into it.
		prefix := lines == 1 && gap == 0 && w > width
		if used > 0 && used+gap+w+reserve > width && !prefix {
			lines++
			used = 0
		}
		if used > 0 {
			used += gap
		}
		used += w
		if used > width {
			full := (used - 1) / width
			lines += full
			used -= full * width
		}
	}
	for word := range strings.SplitSeq(c.Text, " ") {
		start, gap := 0, space
		// Calc can split runs of these punctuation marks inside a word.
		// Keep a single mark attached to ordinary text.
		if len(word) > 1 && strings.Trim(word, "%![]{}") == "" {
			for i := range word {
				place(word[i:i+1], gap, 0)
				gap = 0
			}
			continue
		}
		for i, r := range word {
			// Han text can break between ideographs. Fit whole glyphs,
			// without carrying a fraction of one onto the next line.
			han := unicode.Is(unicode.Han, r)
			if han && start < i {
				place(word[start:i], gap, 0)
				start, gap = i, 0
			}
			// Calc can wrap within runs of № and ∓, even when
			// the next whole run would not fit in the remaining space.
			repeatBreak := (r == '№' || r == '∓') && strings.HasPrefix(word[i+utf8.RuneLen(r):], string(r))
			if han || repeatBreak || r == '-' || r == '/' || r == '‐' || r == '–' || r == '—' {
				end := i + utf8.RuneLen(r)
				// A run of en dashes stays together at a space boundary.
				if r == '–' && strings.HasPrefix(word[end:], "–") {
					continue
				}
				// Calc can break earlier at a slash before a wide
				// glyph. Test the remaining room using one glyph in
				// place of the slash, without charging this margin
				// repeatedly to the width already used.
				reserve := 0
				if r == '/' && end < len(word) {
					next, _ := utf8.DecodeRuneInString(word[end:])
					advance, _ := segmentAdvance(next, head, 0)
					slash, _ := segmentAdvance(r, head, 0)
					reserve = max(0, advance-slash)
				}
				place(word[start:end], gap, reserve)
				start, gap = end, 0
			}
		}
		if start < len(word) {
			place(word[start:], gap, 0)
		}
	}
	return max(2, lines)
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

// imageFit returns the common scale and the height of the tallest image.
func imageFit(c *Cell, width, available int) (float64, int) {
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
	scale := min(1.0, float64(budget)/float64(w), float64(max(1, available))/float64(h))
	return scale, max(1, int(math.Round(scale*float64(h))))
}
func (s *Sheet) textHeight(c *Cell, head bool) int {
	if c.Text == "" {
		return 0
	}
	pixels := c.pixels
	area := s.areaWidth(c)
	width := max(1, area-10)
	c.wrap = pixels > width
	if !c.wrap {
		if head {
			return 24
		}
		return 20
	}
	lines := wrappedLines(c, width, head)
	// grow applies the cap to each physical row. The text itself may
	// need the combined capacity of every row in a vertical merge.
	height := lines*20 + 6
	if len(c.images) > 0 {
		// Allow 16 px per line (10 pt at 96 dpi plus leading) before
		// shrinking a width-fitted picture.
		space := 511*c.Down - 8
		_, ph := imageFit(c, area, space)
		// Even when the full text cannot fit, leave up to a quarter of
		// the available height for the images. The SST stays complete.
		compact := min(lines*16+6, space*3/4)
		height = min(height, max(space-ph, compact))
	}
	return height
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
					_, ph := imageFit(c, s.areaWidth(c), 511*c.Down-h-8)
					h += ph + 8
				}
				grow(s.heights[i:i+c.Down], h, func(j int) int { return limits[i+j] })
			}
		}
	}
	if s.count == 0 {
		return
	}
	s.placeImages(limits)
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

// Padding for tick rounding must not change the scale or the intended
// height of a picture. Save its targets before choosing the final grid.
type verticalTarget struct {
	row, top, bottom int
}

func (s *Sheet) imageTargets(i int, c *Cell, h int, targets []verticalTarget) []verticalTarget {
	y := min(s.textHeight(c, i == 0 && s.Header)+4, h-5)
	scale, _ := imageFit(c, s.areaWidth(c), h-y-4)
	x := 4.0
	for _, p := range c.images {
		ph := max(1, int(math.Round(scale*float64(p.h))))
		targets = append(targets, verticalTarget{i, y, y + ph})
		// Round cumulative edges so individual rounding errors cannot add up.
		right := x + max(1.0, scale*float64(p.w))
		col, dx := s.horizontal(c.Col, c.Across, int(math.Round(x)), false)
		col2, dx2 := s.horizontal(c.Col, c.Across, int(math.Round(right)), true)
		s.pictures = append(s.pictures, shape{p, [8]int{col, dx, 0, 0, col2, dx2, 0, 0}})
		x = right + 4
	}
	return targets
}

// After 24 pixels the fractional part of the Calc origin repeats.
const originPeriod = 24

// Keep the least padding for each possible offset, preferring plans
// within one pixel. An earlier row can absorb errors at the 511 px cap.
type heightPlan struct {
	prev                 *heightPlan
	row, height, padding int
	excess               float64
}

func (p *heightPlan) better(q *heightPlan) bool {
	return q == nil || p.excess < q.excess || p.excess == q.excess && p.padding < q.padding
}

// Score each target when all heights through its bottom are known. Replay
// the same candidate's earlier heights and absolute origins for every merge.
func (s *Sheet) planHeights(ending [][]verticalTarget, ceilings, base []int, window int) *heightPlan {
	origins := make([]int, len(s.heights))
	const period = originPeriod
	// Earliest origin that can still affect a score after processing row i.
	// Targets are appended in sheet order. A row at the height cap still
	// has to carry the preceding choices through to the bottom endpoint.
	pending := make([]int, len(ending))
	firstOpen := len(ending)
	for i := len(ending) - 1; i >= 0; i-- {
		pending[i] = firstOpen
		if len(ending[i]) > 0 {
			firstOpen = min(firstOpen, ending[i][0].row)
		}
	}
	plans := []*heightPlan{{}}
	for i, targets := range ending {
		if ceilings[i] == 0 {
			continue
		}
		first := i
		if len(targets) != 0 {
			first = targets[0].row // appended in sheet order
		}
		original := s.heights[i]
		limit := min(window, ceilings[i]-original)
		// Encode the individual increments as mixed-radix digits, newest
		// last. Together with the final phase they recover the origin and
		// heights of the pending span. Bound the history for long chains,
		// retaining at least two adjustable rows even at the widest search.
		const maxHistories = 25 * 25
		histories := 1
		for j := i; j >= pending[i]; j-- {
			if ceilings[j] == 0 {
				continue
			}
			choices := 1 + min(window, ceilings[j]-s.heights[j])
			if histories*choices > maxHistories {
				break
			}
			histories *= choices
		}
		next := make([]*heightPlan, period*histories)
		for index, prev := range plans {
			if prev == nil {
				continue
			}
			for p := prev; p.prev != nil && p.row >= first; p = p.prev {
				s.heights[p.row] = p.height
				origins[p.row] = base[p.row] + p.prev.padding
			}
			origins[i] = base[i] + prev.padding
			for extra := 0; extra <= limit; extra++ {
				s.heights[i] = original + extra
				worst := 0.0
				for _, t := range targets {
					_, _, err := verticalSpan(s.heights[t.row:i+1], origins[t.row], t.top, t.bottom)
					worst = max(worst, err)
				}
				plan := heightPlan{prev, i, original + extra, prev.padding + extra, prev.excess + max(0, worst-1)}
				history := (index/period*(limit+1) + extra) % histories
				k := history*period + plan.padding%period
				if plan.better(next[k]) {
					next[k] = &plan
				}
			}
			for p := prev; p.prev != nil && p.row >= first; p = p.prev {
				s.heights[p.row] = base[p.row+1] - base[p.row]
			}
		}
		plans = next
		s.heights[i] = original
	}
	var best *heightPlan
	for _, plan := range plans {
		if plan != nil && plan.better(best) {
			best = plan
		}
	}
	return best
}

func (s *Sheet) placeImages(limits []int) {
	base := make([]int, len(s.Rows)+1)
	coveredUntil := 0
	for i, row := range s.Rows {
		required := 0
		for k := range row {
			c := &row[k]
			if len(c.images) == 0 {
				continue
			}
			last := i + c.Down - 1
			if last > i {
				coveredUntil = max(coveredUntil, last+1)
			}
			text := s.textHeight(c, i == 0 && s.Header)
			for _, p := range c.images {
				required = max(required, p.h+8+text)
			}
		}
		// Leave room to quantize small pictures next to tall wrapped
		// text, without taking any height away from a merged picture.
		if i >= coveredUntil && s.heights[i] == 511 && required > 0 && required <= 503 {
			s.heights[i] = 503
		}
		base[i+1] = base[i] + s.heights[i]
	}
	targets := make([]verticalTarget, 0, s.count)
	for i, row := range s.Rows {
		for k := range row {
			c := &row[k]
			if len(c.images) > 0 {
				targets = s.imageTargets(i, c, base[i+c.Down]-base[i], targets)
			}
		}
	}
	// A valid unpadded grid already has the lowest possible cost. Avoid
	// exploring alternate histories, especially in long runs of pictures.
	if s.setVerticalAnchors(targets, base) {
		return
	}
	// Heights can only grow. Rows below the initial bottom cannot
	// influence either endpoint, even in a very long merged cell.
	ending := make([][]verticalTarget, len(s.Rows))
	ceilings := make([]int, len(s.Rows))
	for _, t := range targets {
		last, _ := slices.BinarySearch(base, base[t.row]+t.bottom+1)
		last--
		ending[last] = append(ending[last], t)
		ceilings[t.row], ceilings[last] = limits[t.row], limits[last]
		// Both endpoint rows may already be at the cap. Padding anywhere
		// between them shifts the bottom by the same number of pixels.
		first, _ := slices.BinarySearch(base, base[t.row]+t.top+1)
		first--
		ceilings[first] = limits[first]
		if first > t.row+1 {
			// Wrapped text can push the top into a later row. Padding
			// before that row moves both endpoints together.
			before := s.heights[t.row+1 : first]
			ceilings[t.row+1+slices.Index(before, slices.Min(before))] = 511
		}
		if last > first+1 {
			middle := s.heights[first+1 : last]
			ceilings[first+1+slices.Index(middle, slices.Min(middle))] = 511
		}
	}
	best := s.planHeights(ending, ceilings, base, 8)
	if best.excess > 0 {
		// Only rows from a picture's origin through its bottom affect
		// its local coordinates. Below that point even a row covered by
		// the merge can shift later pictures. One period of total padding
		// covers all rounding offsets between successive spans.
		room, first := 0, len(limits)
		for i := len(limits) - 1; i >= 0; i-- {
			if len(ending[i]) > 0 {
				first = min(first, ending[i][0].row)
			}
			if i >= first {
				room = originPeriod - 1
			} else if room > 0 && s.heights[i] < limits[i] {
				add := min(room, limits[i]-s.heights[i])
				ceilings[i] = s.heights[i] + add
				room -= add
			}
		}
		best = s.planHeights(ending, ceilings, base, originPeriod)
	}
	for p := best; p.prev != nil; p = p.prev {
		s.heights[p.row] = p.height
	}
	for i, h := range s.heights {
		base[i+1] = base[i] + h
	}
	s.setVerticalAnchors(targets, base)
}

func (s *Sheet) setVerticalAnchors(targets []verticalTarget, base []int) bool {
	ok := true
	for k, t := range targets {
		a, b, worst := verticalSpan(s.heights[t.row:], base[t.row], t.top, t.bottom)
		ok = ok && worst <= 1
		anchor := &s.pictures[k].anchor
		anchor[2], anchor[3] = t.row+a.row, a.tick
		anchor[6], anchor[7] = t.row+b.row, b.tick
	}
	return ok
}
