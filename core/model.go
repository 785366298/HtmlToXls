// Package core converts a UTF-8 HTML document into a BIFF8 workbook.
package core

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	maxRows    = 65536
	maxColumns = 256
	maxText    = 32767
)

type Report struct {
	Sheets, Rows, Embedded, Media                 int
	Broken, External, Missing, Unsupported, Limit int
}

func (r Report) Skipped() int { return r.Broken + r.External + r.Missing + r.Unsupported + r.Limit }
func (r Report) Summary() string {
	return fmt.Sprintf("%d 张表 · %d 行 · 嵌入 %d 张 · 媒体 %d 个 · 未嵌入 %d 张", r.Sheets, r.Rows, r.Embedded, r.Media, r.Skipped())
}
func (r Report) Reasons() string {
	return fmt.Sprintf("损坏 %d　外链 %d　缺失 %d　不支持 %d　超限 %d", r.Broken, r.External, r.Missing, r.Unsupported, r.Limit)
}

type Book struct {
	Sheets         []*Sheet
	Report         Report
	media          []*media
	images         imageBudget
	title, heading string
}
type Sheet struct {
	Name     string
	Rows     [][]Cell
	Columns  int
	Header   bool
	widths   [maxColumns]int
	heights  []int
	pictures []shape
	count    int
}
type Cell struct {
	Col, Across, Down int
	Text              string
	images            []picture
	wrap              bool
	sid, pixels       int
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 65535 {
			n++
		}
	}
	return n
}
func shorten(s string, n int) string {
	for i, r := range s {
		n--
		if r > 65535 {
			n--
		}
		if n < 0 {
			return s[:i]
		}
	}
	return s
}
func cleanName(s string) string {
	return strings.TrimFunc(strings.Map(func(r rune) rune {
		// These five C1 codes survive HTML's Windows-1252 mapping unchanged.
		if strings.ContainsRune("[]:*?/\\", r) || unicode.IsControl(r) && !strings.ContainsRune("\u0081\u008d\u008f\u0090\u009d", r) {
			return -1
		}
		return r
	}, s), func(r rune) bool { return unicode.IsSpace(r) || r == '\'' })
}

// Pick the lowest code point in each SimpleFold cycle for a stable map key.
func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		for q := unicode.SimpleFold(r); q != r; q = unicode.SimpleFold(q) {
			if q < r {
				r = q
			}
		}
		return r
	}, s)
}
func (b *Book) names() {
	used := map[string]bool{}
	next := map[string]int{}
	for i, s := range b.Sheets {
		base := cleanName(s.Name)
		if len(b.Sheets) == 1 && base == "" {
			base = cleanName(b.title)
			if base == "" {
				base = cleanName(b.heading)
			}
		}
		if base == "" {
			base = fmt.Sprintf("Table%d", i+1)
		}
		base = cleanName(shorten(base, 31))
		k := nameKey(base)
		name := base
		n := next[k]
		if n < 2 {
			n = 2
		}
		for used[nameKey(name)] {
			suffix := fmt.Sprintf(" (%d)", n)
			n++
			name = shorten(base, 31-len(suffix)) + suffix
		}
		next[k] = n
		used[nameKey(name)] = true
		s.Name = name
		b.Report.Rows += len(s.Rows)
	}
	b.Report.Sheets = len(b.Sheets)
	b.Report.Media = len(b.media)
}

type ref struct{ row, cell int }
type table struct {
	*Sheet
	occupied      [maxColumns]int // exclusive row bound, maxRows+1 for rowspan=0
	row, col, end int
	zeros         []ref
	group         string
	caption       bool
}

func (t *table) startRow() error {
	if len(t.Rows) >= maxRows {
		return fmt.Errorf("每表最多 %d 行", maxRows)
	}
	t.row = len(t.Rows)
	t.Rows = append(t.Rows, nil)
	t.col = 0
	return nil
}
func (t *table) add(c Cell, head bool) error {
	for t.col < maxColumns && t.occupied[t.col] > t.row {
		t.col++
	}
	c.Col = t.col
	end := t.row + c.Down
	if t.col+c.Across > maxColumns || end > maxRows {
		return fmt.Errorf("单元格跨度超出 65536 行或 256 列")
	}
	if c.Down == 0 {
		end = maxRows + 1
		t.zeros = append(t.zeros, ref{t.row, len(t.Rows[t.row])})
	} else {
		t.end = max(t.end, end)
	}
	for j := t.col; j < t.col+c.Across; j++ {
		if t.occupied[j] > t.row {
			return fmt.Errorf("合并区域重叠")
		}
		t.occupied[j] = end
	}
	t.col += c.Across
	t.Columns = max(t.Columns, t.col)
	t.Rows[t.row] = append(t.Rows[t.row], c)
	if head && t.row == 0 {
		t.Header = true
	}
	return nil
}
func (t *table) finishGroup(tail bool) error {
	if t.end > len(t.Rows) {
		if !tail || t.group != "" {
			return fmt.Errorf("rowspan 不能跨越行组")
		}
		for t.end > len(t.Rows) {
			t.Rows = append(t.Rows, nil)
		}
	}
	for _, z := range t.zeros {
		t.Rows[z.row][z.cell].Down = len(t.Rows) - z.row
	}
	clear(t.occupied[:])
	t.zeros = nil
	t.group = ""
	return nil
}
