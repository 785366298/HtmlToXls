package core

import (
	"fmt"
	"strconv"
	"strings"
)

func span(a map[string]string, k string, maxValue int) (int, error) {
	raw, ok := a[k]
	if !ok {
		return 1, nil
	}
	s := strings.Trim(raw, spaces)
	valid := s != ""
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			valid = false
			break
		}
	}
	n, e := strconv.Atoi(s)
	if !valid || e != nil || n > maxValue || n == 0 && k == "colspan" {
		return 0, fmt.Errorf("%s 必须是有效范围内的十进制数字", k)
	}
	return n, nil
}

type content struct {
	buf   strings.Builder
	cell  *Cell
	marks []*customMark
}

// A non-ASCII initial letter can follow a literal less-than sign. Keep the
// opening text until a real closing token pairs with it in the same frame.
type customMark struct {
	name, raw string
	at        int
	prev      *customMark
}

func (c *content) text() string {
	body := c.buf.String()
	var out strings.Builder
	start := 0
	for _, m := range c.marks {
		if m.raw != "" {
			out.WriteString(body[start:m.at])
			out.WriteString(decode(m.raw))
			start = m.at
		}
	}
	if out.Len() == 0 {
		return normalize(body)
	}
	out.WriteString(body[start:])
	return normalize(out.String())
}

type frame struct {
	name    string
	svg     bool
	out     *content
	table   *table
	pending *customMark
}

func (f *frame) custom(a tag, raw string) error {
	if !a.end {
		m := &customMark{name: a.name, raw: raw, prev: f.pending}
		f.pending = m
		if c := f.out; c != nil {
			m.at = c.buf.Len()
			c.marks = append(c.marks, m)
		}
		return nil
	}
	for f.pending != nil {
		m := f.pending
		f.pending = m.prev
		if m.name == a.name {
			m.raw = ""
			return nil
		}
	}
	return fmt.Errorf("孤立或错配的结束标签 </%s>", a.name)
}

type parser struct {
	book  *Book
	stack []frame
	doc   bool
}

func (p *parser) top() frame { return p.stack[len(p.stack)-1] }
func (p *parser) emit(s string, literal bool) error {
	out := p.top().out
	if out != nil {
		if !literal {
			s = decode(s)
		}
		out.buf.WriteString(s)
	} else if p.top().table != nil {
		if !literal {
			s = decode(s)
		}
		if strings.TrimSpace(s) != "" {
			return fmt.Errorf("表内有未归入单元格的正文")
		}
	}
	return nil
}
func isGroup(n string) bool { return n == "thead" || n == "tbody" || n == "tfoot" }
func isCell(n string) bool  { return n == "td" || n == "th" }
func isVoid(n string) bool {
	switch n {
	case "base", "meta", "link", "img", "input", "hr", "area", "br", "col", "embed", "param", "source", "track", "wbr":
		return true
	}
	return false
}
func normalize(s string) string { return strings.Join(strings.Fields(s), " ") }
func (p *parser) pop() error {
	f := p.top()
	t := f.table
	switch f.name {
	case "td", "th":
		c := f.out.cell
		c.Text = f.out.text()
		if units(c.Text) > maxText {
			return fmt.Errorf("单元格超过 32767 个 UTF-16 单元")
		}
		if e := t.add(*c, f.name == "th"); e != nil {
			return e
		}
	case "caption":
		t.Name = f.out.text()
	case "h1":
		if t == nil && p.book.heading == "" {
			p.book.heading = f.out.text()
		}
	case "thead", "tbody", "tfoot":
		if e := t.finishGroup(false); e != nil {
			return e
		}
	case "table":
		if e := t.finishGroup(true); e != nil {
			return e
		}
	}
	p.stack = p.stack[:len(p.stack)-1]
	return nil
}
func (p *parser) handle(a tag, s string) (int, error) {
	n := a.name
	for {
		top := p.top().name
		if a.end && top == n {
			break
		}
		rowBoundary := n == "tr" || isGroup(n) || n == "table" && a.end
		if isCell(top) && (rowBoundary || isCell(n) && !a.end) || top == "tr" && (rowBoundary && !a.end || a.end && (n == "table" || isGroup(n))) || isGroup(top) && (isGroup(n) && !a.end || n == "table" && a.end) {
			if err := p.pop(); err != nil {
				return 0, err
			}
			continue
		}
		break
	}
	f := p.top()
	parent := f.name
	if a.end {
		if parent != n {
			return 0, fmt.Errorf("孤立或错配的结束标签 </%s>", n)
		}
		return 0, p.pop()
	}
	t := f.table
	f.name = n
	f.pending = nil
	switch n {
	case "svg":
		f.svg = true
	case "foreignobject":
		f.svg = false
	case "script", "style", "textarea", "title":
		if n == "title" && t != nil && (f.out == nil || f.out.cell == nil) {
			return 0, fmt.Errorf("表内的 title 必须位于单元格中")
		}
		if n == "title" && (f.svg || f.out != nil) {
			break
		}
		special := f.svg && (n == "script" || n == "style")
		if special && a.self {
			return 0, nil
		}
		if a.self {
			return 0, fmt.Errorf("<%s> 需要结束标签", n)
		}
		end, consumed, err := scanRaw(s, n, special)
		if err != nil {
			return 0, err
		}
		if n == "textarea" {
			text := decode(s[:end])
			if f.out == nil || f.out.cell == nil {
				if strings.TrimSpace(text) != "" {
					return 0, fmt.Errorf("单元格外的 textarea 含正文，无法安全转换")
				}
			} else {
				p.emit(text, true)
			}
		} else if n == "title" && p.book.title == "" {
			p.book.title = normalize(decode(s[:end]))
		}
		return consumed, nil
	case "h1":
		if t == nil {
			f.out = &content{}
		}
	case "table":
		sheet := &Sheet{}
		p.book.Sheets = append(p.book.Sheets, sheet)
		f.table = &table{Sheet: sheet}
		f.out = nil
	case "caption":
		if parent != "table" || t.caption {
			return 0, fmt.Errorf("重复或错位的 caption")
		}
		t.caption = true
		f.out = &content{}
	case "thead", "tbody", "tfoot":
		if parent != "table" {
			return 0, fmt.Errorf("行组必须位于表内")
		}
		if err := t.finishGroup(false); err != nil {
			return 0, err
		}
		t.group = n
	case "tr":
		if parent != "table" && !isGroup(parent) {
			return 0, fmt.Errorf("行必须位于表或行组内")
		}
		if err := t.startRow(); err != nil {
			return 0, err
		}
	case "td", "th":
		if parent != "tr" {
			return 0, fmt.Errorf("单元格必须位于行内")
		}
		across, e := span(a.attrs, "colspan", maxColumns)
		if e != nil {
			return 0, e
		}
		down, e := span(a.attrs, "rowspan", maxRows)
		if e != nil {
			return 0, e
		}
		f.out = &content{cell: &Cell{Across: across, Down: down}}
	case "br":
		p.emit(" ", true)
	case "img":
		if t != nil {
			if f.out == nil || f.out.cell == nil {
				return 0, fmt.Errorf("表内的 img 必须位于单元格中")
			}
			fallback := p.book.image(t.Sheet, f.out.cell, a.attrs["src"], normalize(a.attrs["alt"]))
			p.emit(fallback, true)
		}
	}
	if isVoid(n) {
		return 0, nil
	}
	p.stack = append(p.stack, f)
	if a.self {
		if n == "table" || n == "tr" || isCell(n) || isGroup(n) || n == "caption" {
			return 0, fmt.Errorf("表格结构不能自闭合")
		}
		return 0, p.pop()
	}
	return 0, nil
}
func (p *parser) consume(s string) (int, error) {
	if s[0] != '<' {
		n := strings.IndexByte(s, '<')
		if n < 0 {
			n = len(s)
		}
		return n, p.emit(s[:n], false)
	}
	switch {
	case strings.HasPrefix(s, "<!--"):
		return comment(s)
	case strings.HasPrefix(s, "<![CDATA["):
		n, e := cdata(s)
		if e != nil {
			return 0, e
		}
		return n, p.emit(s[9:n-3], true)
	case prefix(s, "<!doctype") && !p.doc && len(p.stack) == 1 && len(p.book.Sheets) == 0:
		p.doc = true
		return doctype(s)
	case strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?"):
		return 0, fmt.Errorf("不支持的 HTML 声明")
	case len(s) > 1 && s[1] != '/' && !nameStart(s[1:]):
		return 1, p.emit("<", true)
	}
	a, n, e := readTag(s)
	if e != nil {
		if len(s) > 1 && s[1] >= 128 {
			return 1, p.emit("<", true)
		}
		return 0, e
	}
	if a.name[0] >= 128 {
		if a.self {
			return n, p.emit(s[:n], false)
		}
		f := &p.stack[len(p.stack)-1]
		if f.out != nil || f.table == nil {
			return n, f.custom(a, s[:n])
		}
	}
	k, e := p.handle(a, s[n:])
	return n + k, e
}
func Parse(input string) (*Book, error) {
	if err := checkInput(input); err != nil {
		return nil, err
	}
	p := parser{book: &Book{}, stack: []frame{{}}}
	for s := strings.TrimPrefix(input, "\ufeff"); len(s) > 0; {
		n, e := p.consume(s)
		if e != nil {
			return nil, fmt.Errorf("字节 %d 附近：%w", len(input)-len(s)+1, e)
		}
		s = s[n:]
	}
	if len(p.stack) != 1 {
		return nil, fmt.Errorf("<%s> 未闭合", p.top().name)
	}
	if len(p.book.Sheets) == 0 {
		return nil, fmt.Errorf("未找到 table 表格")
	}
	p.book.names()
	return p.book, nil
}
