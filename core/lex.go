package core

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"
)

const spaces = " \t\n\r\f"

func space(b byte) bool  { return strings.IndexByte(spaces, b) >= 0 }
func letter(b byte) bool { return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' }
func nameByte(b byte) bool {
	return letter(b) || b >= '0' && b <= '9' || b >= 128 || strings.IndexByte("._:-", b) >= 0
}
func delim(b byte) bool { return space(b) || b == '/' || b == '>' }
func skip(s string, i int) int {
	for i < len(s) && space(s[i]) {
		i++
	}
	return i
}
func prefix(s, p string) bool { return len(s) >= len(p) && strings.EqualFold(s[:len(p)], p) }

type tag struct {
	name      string
	end, self bool
	attrs     map[string]string
}

func readTag(s string) (t tag, n int, err error) {
	i := 1
	if i < len(s) && s[i] == '/' {
		i++
		t.end = true
	}
	if i == len(s) || !letter(s[i]) {
		return t, 0, fmt.Errorf("缺少合法标签名")
	}
	start := i
	for i < len(s) && nameByte(s[i]) {
		i++
	}
	t.name = strings.ToLower(s[start:i])
	for i < len(s) {
		j := skip(s, i)
		if j == len(s) {
			break
		}
		if s[j] == '>' {
			return t, j + 1, nil
		}
		if t.end {
			return t, 0, fmt.Errorf("结束标签 </%s> 含多余内容", t.name)
		}
		if strings.HasPrefix(s[j:], "/>") {
			t.self = true
			return t, j + 2, nil
		}
		if i == j {
			return t, 0, fmt.Errorf("标签属性间缺少合法空白")
		}
		i = j
		for i < len(s) && nameByte(s[i]) {
			i++
		}
		if j == i {
			return t, 0, fmt.Errorf("属性名不合法")
		}
		key := strings.ToLower(s[j:i])
		v := ""
		if k := skip(s, i); k < len(s) && s[k] == '=' {
			i = skip(s, k+1)
			if i == len(s) {
				break
			}
			if q := s[i]; q == '\'' || q == '"' {
				i++
				j = i
				for i < len(s) && s[i] != q {
					if s[i] == '<' {
						return t, 0, fmt.Errorf("属性内的 < 必须转义")
					}
					i++
				}
				if i == len(s) {
					return t, 0, fmt.Errorf("属性引号未闭合")
				}
				v = s[j:i]
				i++
			} else {
				j = i
				for i < len(s) && !space(s[i]) && s[i] != '>' {
					if strings.IndexByte("<\"'\x60\v", s[i]) >= 0 {
						return t, 0, fmt.Errorf("未加引号的属性值不合法")
					}
					i++
				}
				if i == j {
					return t, 0, fmt.Errorf("缺少属性值")
				}
				v = s[j:i]
			}
		}
		if t.attrs == nil {
			t.attrs = map[string]string{}
		}
		if _, ok := t.attrs[key]; ok {
			return t, 0, fmt.Errorf("重复属性")
		}
		t.attrs[key] = decode(v)
	}
	return t, 0, fmt.Errorf("标签未闭合")
}
func comment(s string) (int, error) {
	const msg = "HTML 注释格式错误"
	if strings.HasPrefix(s[4:], ">") || strings.HasPrefix(s[4:], "->") {
		return 0, fmt.Errorf(msg)
	}
	for i := 4; i < len(s); i++ {
		if strings.HasPrefix(s[i:], "-->") {
			return i + 3, nil
		}
		if strings.HasPrefix(s[i:], "--!>") || strings.HasPrefix(s[i:], "<!--") && !strings.HasPrefix(s[i:], "<!-->") {
			return 0, fmt.Errorf(msg)
		}
	}
	return 0, fmt.Errorf("注释未闭合")
}
func cdata(s string) (int, error) {
	n := strings.Index(s[9:], "]]>")
	if n < 0 {
		return 0, fmt.Errorf("CDATA 未闭合")
	}
	return n + 12, nil
}
func doctype(s string) (int, error) {
	i := skip(s, 9)
	if i > 9 && prefix(s[i:], "html") {
		i += 4
		if k := skip(s, i); k < len(s) && s[k] == '>' {
			return k + 1, nil
		}
		// Accept quoted public and system identifiers.
		i = skip(s, i)
		public := prefix(s[i:], "public")
		if public || prefix(s[i:], "system") {
			i += 6
			for j := 0; j < 2; j++ {
				k := skip(s, i)
				if k == i || k >= len(s) || (s[k] != '"' && s[k] != '\'') {
					break
				}
				n := strings.IndexByte(s[k+1:], s[k])
				if n < 0 {
					break
				}
				i = k + 2 + n
				if k = skip(s, i); k < len(s) && s[k] == '>' {
					return k + 1, nil
				}
				if !public {
					break
				}
			}
		}
	}
	return 0, fmt.Errorf("无效的文档类型")
}

// scanRaw returns the literal body length and the position after the closing tag.
// HTML script has three levels: data, escaped and double escaped.
func scanRaw(s, name string, svg bool) (int, int, error) {
	script := !svg && name == "script"
	level := 0
	closeName := "</" + name
	for i := 0; i < len(s); {
		sub := s[i:]
		if svg {
			var n int
			var err error
			if strings.HasPrefix(sub, "<!--") {
				n, err = comment(sub)
			} else if strings.HasPrefix(sub, "<![CDATA[") {
				n, err = cdata(sub)
			}
			if err != nil {
				return 0, 0, err
			}
			if n > 0 {
				i += n
				continue
			}
		}
		if script {
			if level == 0 && strings.HasPrefix(sub, "<!--") {
				level = 1
				i += 2
				continue
			}
			if level > 0 && strings.HasPrefix(sub, "-->") {
				level = 0
				i += 3
				continue
			}
			if level == 1 && len(sub) > 7 && prefix(sub, "<script") && delim(sub[7]) {
				level = 2
				i += 8
				continue
			}
		}
		if sub[0] == '<' && prefix(sub, closeName) {
			k := len(closeName)
			if level == 2 {
				if len(sub) > k && delim(sub[k]) {
					level = 1
					i += k + 1
					continue
				}
			} else if len(sub) == k || !nameByte(sub[k]) {
				_, n, e := readTag(sub)
				return i, i + n, e
			}
		}
		i++
	}
	return 0, 0, fmt.Errorf("<%s> 未闭合", name)
}
func checkInput(s string) error {
	if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
		return fmt.Errorf("输入必须是有效的 UTF-8 HTML 且不含 NUL")
	}
	return nil
}

// html.UnescapeString accepts legacy prefixes, e.g. it consumes "&not"
// from "&notAName;". Keep the complete unknown reference in that case.
func decode(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var out strings.Builder
	for {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			out.WriteString(s)
			break
		}
		out.WriteString(s[:i])
		s = s[i:]
		n := 1
		numeric := n < len(s) && s[n] == '#'
		if numeric {
			n++
		}
		for n < len(s) && (letter(s[n]) || s[n] >= '0' && s[n] <= '9') {
			n++
		}
		if n < len(s) && s[n] == ';' {
			n++
		}
		raw := s[:n]
		s = s[n:]
		value := html.UnescapeString(raw)
		if !numeric && value != ";" && strings.HasSuffix(value, ";") {
			value = raw
		}
		out.WriteString(value)
	}
	return out.String()
}
