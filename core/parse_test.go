package core

import (
	"os"
	"strings"
	"testing"
)

func parsed(t *testing.T, s string) *Book {
	t.Helper()
	b, e := Parse(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func tableOf(text string) string { return "<table><tr><td>" + text + "</table>" }
func TestSample(t *testing.T) {
	data, e := os.ReadFile("../samples/synthetic.html")
	if e != nil {
		t.Fatal(e)
	}
	b := parsed(t, string(data))
	s := b.Sheets[0]
	if b.Report != (Report{Sheets: 1, Rows: 3, Embedded: 1, Media: 1}) || s.Name != "导出示例" || s.Columns != 12 || !s.Header || s.Rows[2][1].Text != "00123" {
		t.Fatal(b.Report, s.Name)
	}
}
func TestLex(t *testing.T) {
	for _, pair := range [][2]string{
		{"A<!--FAKE<!-->B<!---->", "AB"},
		{"&notFAKE;&ampFAKE;&semi;&amp;#133;", "&notFAKE;&ampFAKE;;&#133;"},
		{"&amp;&lt;&gt;&AMP;&Lt;&Gt;&aMp;&#x85;&#133;&#128;&#129;", "&<>&≪≫&aMp;……€\u0081"},
		{"<foo-一>A</foo-一><svg><title>B</title><![CDATA[<C>&amp; ]]></svg><br/>D\vE", "AB<C>&amp; D E"},
		{"<textarea>x</textarea中文>&lt;</textarea>", "x</textarea中文><"},
		{"<svg><script/><style/><script><![CDATA[</script>]]><!--</script>--></script><style><!--</style>--></style>X</svg>", "X"},
		{"<img src=/><img alt=FAKE/><img alt=FAKE />", "[图片][图片: FAKE/][图片: FAKE]"},
		{"A<script><!--><script></script>B", "AB"},
		{"A<script><!---><script></script>B", "AB"},
		{"A<script><!--<script\vFAKE></script>B", "AB"},
		{"A<style></style一></style>B", "AB"},
	} {
		b := parsed(t, tableOf(pair[0]))
		if got := b.Sheets[0].Rows[0][0].Text; got != pair[1] {
			t.Errorf("%s => %q", pair[0], got)
		}
	}
	for _, suffix := range []string{"/", " FAKE", "\tFAKE", " /"} {
		for _, wrap := range []bool{true, false} {
			x := "<script><!--<script></script" + suffix + "></script>"
			if wrap {
				x = "<svg><foreignObject>" + x + "<svg><script/></svg></foreignObject></svg>"
			}
			b := parsed(t, tableOf("A"+x+"B<td>C"+x+"D"))
			row := b.Sheets[0].Rows[0]
			if len(row) != 2 || row[0].Text != "AB" || row[1].Text != "CD" {
				t.Fatal(row)
			}
		}
	}
}
func TestStructure(t *testing.T) {
	b := parsed(t, "\ufeff<!DOCTYPE HTML><table><caption>K[]</caption><tr><td rowspan='&#x30;' colspan='&#50;'>A<table><caption>K</caption><tr><td>inner</table>B<td rowspan='3'>C<tr><td>D</table>")
	s := b.Sheets[0]
	if s.Name != "K" || b.Sheets[1].Name != "K (2)" || s.Rows[0][0].Text != "AB" || s.Rows[0][0].Down != 3 || s.Rows[1][0].Col != 3 || len(s.Rows) != 3 {
		t.Fatal(s)
	}
	b = parsed(t, "<h1>"+strings.Repeat("😀", 30)+"</h1><table><thead><tr><th>A<tbody><tr><td>1<tfoot><tr><td>2</table>")
	if units(b.Sheets[0].Name) != 30 || b.Report.Rows != 3 {
		t.Fatal(b)
	}
}

func TestASCIITagNames(t *testing.T) {
	for _, name := range []string{"scrİpt", "tİtle", "İmg", "lİnk", "linK", "中文"} {
		body := "A<" + name + ">V</" + name + ">B<td>C<ScRiPt>hidden</sCrIpT>D"
		row := parsed(t, tableOf(body)).Sheets[0].Rows[0]
		if len(row) != 2 || row[0].Text != "AVB" || row[1].Text != "CD" {
			t.Errorf("%s: %#v", name, row)
		}
	}
}

func TestDoctypeAndTitle(t *testing.T) {
	for _, decl := range []string{
		"<!DOCTYPE html>", "<!dOcTyPe HTmL\tSyStEm 'about:legacy-compat' >",
		`<!DOCTYPE html PUBLIC "-//FAKE//EN" 'FAKE.dtd'>`, `<!DOCTYPE html PUBLIC "FAKE">`,
	} {
		b := parsed(t, decl+tableOf("X")+tableOf("Y"))
		if len(b.Sheets) != 2 || b.Sheets[0].Rows[0][0].Text != "X" || b.Sheets[1].Rows[0][0].Text != "Y" {
			t.Fatal(decl, b.Report)
		}
	}
	s := parsed(t, "<title>DOC</title>"+tableOf("A<title>B</title><svg><title>C</title></svg>")).Sheets[0]
	if s.Name != "DOC" || s.Rows[0][0].Text != "ABC" {
		t.Fatal(s.Name, s.Rows[0])
	}
}

func TestNumericReferences(t *testing.T) {
	for _, test := range [][2]string{
		{"&#4294967361;|&#x100000041;|&#x110000;|&#65;|&#x41;", "�|�|�|A|A"},
		{"&#0;&#xD800;&#xDfff;&#1114111;&#x10FFFF;&#1114112;", "���\U0010ffff\U0010ffff�"},
		{"&#" + strings.Repeat("9", 200) + "Z&#X" + strings.Repeat("f", 200) + ";!", "�Z�!"},
		{"&#" + strings.Repeat("0", 200) + "65;|&#x85|&#X41Z|&#x;|&#;", "A|…|AZ|&#x;|&#;"},
	} {
		if got := parsed(t, tableOf(test[0])).Sheets[0].Rows[0][0].Text; got != test[1] {
			t.Errorf("got %q, want %q", got, test[1])
		}
	}
}

func TestNameAndAttributeEntities(t *testing.T) {
	const name = "A\u0081\u008d\u008f\u0090\u009dB"
	const refs = "A&#129;&#141;&#143;&#144;&#157;B"
	const alt = "Q&copy=1 &notOK &ampB &copy2 &foo; &#133; &copy; &amp! &notin; &notin"
	const want = "Q&copy=1 &notOK &ampB &copy2 &foo; … © &! ∉ &notin"
	b := parsed(t, "<table><caption>"+refs+"</caption><tr><td>"+refs+"<td><img alt='"+alt+"'>"+
		"<td>&copy=1 &notOK &ampB</table><table><caption>AB</caption><tr><td>B</table>")
	s := b.Sheets[0]
	if s.Name != name || b.Sheets[1].Name != "AB" || s.Rows[0][0].Text != name {
		t.Errorf("names %q %q, text %q", s.Name, b.Sheets[1].Name, s.Rows[0][0].Text)
	}
	if s.Rows[0][1].Text != "[图片: "+want+"]" || s.Rows[0][2].Text != "©=1 ¬OK &B" {
		t.Errorf("unexpected entity decoding: %q %q", s.Rows[0][1].Text, s.Rows[0][2].Text)
	}
}
