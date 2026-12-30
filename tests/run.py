"""Integration fixtures are entirely synthetic (FAKE / example)."""
from pathlib import Path
import os
import re
import subprocess
import resource
import tempfile
import xml.etree.ElementTree as ET

from verify import (BUILD, ROOT, MAGIC, WIDTH_CASES, calc, compare, compare_native, compare_stress,
                    check_format, check_stress, workbook, records, u16, u32)

CLI = BUILD/"html2xls_cli"
SCRIPT_TAILS = ("/", " attr", "\tX", " /", "\rX", "\nX", "\fX")
BUILD.mkdir(exist_ok=True)
if not __debug__:
    raise RuntimeError("Tests require enabled assertions")


def run(*args, status=0):
    p = subprocess.run([CLI, *args], capture_output=True, text=True, timeout=55)
    assert p.returncode == status, (p.returncode, p.stderr)
    if status == 1:
        assert p.stderr
    return p.stdout+p.stderr


def table(value, caption=""):
    cap = f"<caption>{caption}</caption>" if caption else ""
    return f"<table>{cap}<tr><td>{value}</td></tr></table>"


def twin_scripts(body):
    return (f'<tr><td>A<script>const a="{body}";</script>B</td>'
            '<td>C<script>const b="-->";</script>D</td></tr>')


def example(name, html):
    src = BUILD/(name+".html")
    src.write_text(html, encoding="utf-8")
    return src


def release_metadata():
    version=ET.parse(ROOT/"HtmlToXls.manifest").find("{*}assemblyIdentity").get("version")
    label="v"+version.rsplit(".",1)[0]
    # Source-only build mirrors omit the release notes.
    for name in ("README.md","TASK.md","progress-v11.md","build.sh","main_win32.c",
                 "tests/winmock.c","scripts/check_pe.py","scripts/resources.py","HtmlToXls.manifest"):
        path=ROOT/name
        if not path.exists() and name.endswith(".md"):
            continue
        text=path.read_text(encoding="utf-8")
        if name not in ("scripts/resources.py","scripts/check_pe.py","HtmlToXls.manifest"):
            assert "HtmlToXls "+label in text,name
            assert set(re.findall(r"\bv1(?:\.\d+)+\b",text))=={label},name
        versions=set(re.findall(r"\b1\.\d+\.\d+\.\d+\b",text))
        if name in ("TASK.md","progress-v11.md","scripts/check_pe.py","HtmlToXls.manifest"):
            assert versions=={version},name
        else:
            assert not versions,name
        if name=="progress-v11.md":
            assert "build/checksums.txt" in text and "build/allocations.txt" in text
            assert not re.search(r"\b[a-fA-F0-9]{64}\b|\d+\s*(次|处)\s*(内存)?分配",text)
    print("PASS 发布版本及摘要、分配注错记录引用")


def validation():
    with tempfile.TemporaryDirectory(dir=BUILD) as d:
        t = Path(d)
        src, dst = t/"样例 FAKE.html", t/"样例 FAKE.xls"
        src.write_text(table("FAKE"), encoding="utf-8")
        assert "1 张表" in run(src)
        original = dst.read_bytes()
        assert "已存在" in run(src, status=1) and dst.read_bytes() == original
        for kind in ["same", "hard", "soft"]:
            alias = t/(kind+".xls")
            if kind == "hard":
                os.link(src, alias)
            elif kind == "soft":
                alias.symlink_to(src)
            else:
                alias = t/"same.xls"
                alias.write_bytes(src.read_bytes())
                assert "同一个文件" in run(alias, alias, "--force", status=1)
                assert alias.read_bytes() == src.read_bytes()
                continue
            assert "同一个文件" in run(src, alias, "--force", status=1)
            assert src.read_text() == table("FAKE")
        src.write_text(table("example"))
        run(src, src.with_suffix(".xls"), "--force")
        assert dst.read_bytes() != original
        run(src, t/"missing"/"out.xls", status=1)
        run(t/"missing.html", status=1)
        run(status=2)
        for args in [(src, "--force"), ("--force", dst), (src, "--fake.xls"),
                     (src, t/"FAKE.xlsx"), (src, ""), (src, dst, "--force", "--force")]:
            run(*args, status=2)
        assert not (t/"FAKE.xlsx").exists()
        run(src, t/"FAKE.XlS")
        run(src, dst, "--unknown", status=2)
        # Simulate a full disk after part of the temporary file is written.
        def limit_output():
            resource.setrlimit(resource.RLIMIT_FSIZE, (1024, 1024))
        dst.write_bytes(original)
        failure = subprocess.run([CLI, src, dst, "--force"], preexec_fn=limit_output,
                                 timeout=10, capture_output=True)
        assert failure.returncode == 1 and "写入" in failure.stderr.decode()
        assert dst.read_bytes() == original and not list(t.glob(".html2xls-*"))
        print("PASS 磁盘写入中断，原文件保留且临时文件已清理")
        for tail in ("\v","\vFAKE","\t"):
            html="<table>"+twin_scripts("<!--<script"+tail+">")+"</table>"
            src.write_text(html,encoding="utf-8")
            dst.write_bytes(original)
            assert "已存在" in run(src,dst,status=1) and dst.read_bytes()==original
            run(src,dst,"--force")
            row=["AD"] if tail=="\t" else ["AB","CD"]
            compare_native(dst,[("Table1",[row],[])])
            assert src.read_bytes()==html.encode() and not list(t.glob(".html2xls-*"))
        print("PASS H9 VT 两例保留 AB、CD，TAB 对照为 AD，拒绝覆盖时保留旧目标")
        dst.unlink()
        bad = ["", "FAKE no table", "<!--<table></table>-->",
               "<style><table></table></style><script><table></table></script>",
               "<table><tr><td>FAKE", table("<script>unclosed"), table("<!--"),
               "<table><tr><td a='bad\">FAKE</td></tr></table>",
               "<table><tr><td class='broken>FAKE</td><td id='a'>bad</td></tr></table>",
               "<table><td>example</td></table>", "<table>FAKE</table>",
               table("&#xD800;"), table("&#1114112;"), table("FAKE\x00"),
               table("x"*32768), table("😀"*16384),
               "<table><tr><td colspan=257>FAKE</td></tr></table>",
               "<table><tr><td rowspan=-1>FAKE</td></tr></table>",
               "<table><tr><td colspan=0>FAKE</td></tr></table>",
               "<table><tr><td rowspan=99999999999999>FAKE</td></tr></table>",
               "<table><tr><td>F<td rowspan=2>A<tr><td colspan=2>K</table>",
               "<table><tr>"+"<td>FAKE"*257+"</table>",
               "<table>"+"<tr>"*65537+"</table>",
               b"<table><tr><td>\xff</td></tr></table>",
               b"<table><tr><td>\xf0\x80\x80\x80</td></tr></table>"]
        bad += [table(v) for v in (
            "A<td,foo>FAKE", "A<script\x60>FAKE</script>", "A<![CDATA[X>Y]]>B",
            "<svg><![CDATA[X</svg>", "<svg/>A<![CDATA[X]]>", "<svg>FAKE",
            "A<?x a='>'?>B", "A<!ENTITY x 'FAKE'>B", '<img alt="x < y">',
            "A</th><td>B", "A</td junk><td>B", "A</td/><td>B", "A</tfoot>",
            "A</td></tr></tfoot><tr><td>B")]
        for tag in ("script", "style"):
            for tail in (" attr", "/", " x=y", "!"):
                bad.append(table(f"A<{tag}>X</{tag}{tail}>B<{tag}>C</{tag}>D"))
            bad += [table(f"A<{tag}/>B"), table(f"<svg></svg><{tag} />"),
                    table(f"<svg><{tag} type=FAKE/></svg>"),
                    table(f"<svg><{tag}/></{tag}></svg>")]
            for opener in ("<![CDATA[","<!--"):
                bad.append(table(f"A<svg><{tag}>{opener}FAKE</{tag}><title>X</title></svg>B"))
            bad.append(table(f"<svg><{tag}><!----></{tag} x></{tag}></svg>"))
            for html in (f"<{tag}/>", f"<div><{tag} />X</div>",
                         f'<div xmlns="http://www.w3.org/1999/xhtml"><{tag}/></div>',
                         f"<svg><{tag}/></svg><{tag}/>"):
                bad.append(table(f"A<svg><foreignObject>{html}</foreignObject></svg>B"))
        for attr in ("rowspan","colspan"):
            for value in ("&#x2D;2","&#32;","1&#9;2","&#xD800;","&#0;","&amp;#50;","&#x;","&#49;X"):
                bad.append(f'<table><tr><td {attr}="{value}">FAKE</table>')
        bad += ["<table><tr><td colspan=&#48;>A</table>",
                "<table><tr><td colspan=&#50;57>A</table>",
                "<table><tr><td rowspan=6553&#55;>A</table>",
                "<table><tr><td>A<td rowspan=&#50;>B<tr><td colspan=&#x32;>C</table>",
                "<table><thead><tr><td rowspan=&#50;>A<tbody><tr><td>B</table>"]
        bad += ["<table><caption>A</caption><caption>B</caption></table>",
                "<table><thead><tr><th rowspan=2>A</thead><tbody><tr><td>B</table>",
                "<table><tr><td rowspan=2>A<tbody><tr><td>B</table>",
                "<table><tbody><tr><td rowspan=2>A</tbody></table>",
                "<table><tbody><tr><td>A</thead></table>"]
        bad += [table(v) for v in (
            "<svg><title><![CDATA[X</title></svg>", "<svg><title>X</svg>",
            "A<!-->X<!--Y-->B", "A<!-->X<td>B<!--Y-->C", "A<!--->X<td>B<!--Y-->C",
            "A<!--X--!>B<!--Y-->C", "A<!--X--!><td>B<!--Y-->C", "A<!--X<!--Y-->B",
            "A<!-->B", "A<!--FAKE<!--->B", "A<!--FAKE<!--!>B", "A<!--FAKE<!--",
            "A<!--FAKE<!--X-->Y-->B", "A<!--FAKE<!---->B", "A<!--FAKE<!-->B<!--",
            "A<td colspan=2/>B", "A<td rowspan=1/>B",
            "<b>A</i>", "A</script>B", "A</style>B", "</title>", "</textarea>",
            "<b><i>A</b></i>", "A</span>", "<x-f>A</x-f.a>", "</br>", "</>",
            "<b>A<td>B</b>", "<b>"+table("</b>")+"</b>",
            # The nine wrong-end mutations previously accepted as valid.
            "Name<b>F</i>", "FAKESECRETEXAMPL</script>E000", "4</style>2", "TOT</style>P",
            "0<b>F</i>0123", "FAKESECRETEXAMPLE111</script>", "</script>Issuer",
            "</style>12345678901234567890", "-</script>")]
        bad += ["</script>"+table("X"), table("X")+"</style>",
                "<table><caption><b>A</i></caption><tr><td>B</table>"]
        bad.append(table("A<x-示例>X</x-别名>B"))
        bad += [table("<script><!--<script></script>"),
                table("A<script><!--x</script attr>Y</script>B"),
                table("A<textarea>X</textarea/>Y</textarea>B"),
                "<title>FAKE</title attr>X</title>"+table("AB")]
        # H9/M19. The same spellings at a real close must protect an old workbook.
        bad.append(table("A<script\v>FAKE</script>B"))
        for prefix in (" ", " id=X", " id='X'"):
            bad.append(f"<table><tr><td{prefix}\vcolspan=2>FAKE<td>B</table>")
        for tail in (*SCRIPT_TAILS, "\v", " \v", "\x1f"):
            for prefix in ("", "<!--", "<!--<script></script/"):
                bad.append(table(f"A<script>{prefix}X</script{tail}>Y</script>B"))
        for tag in ("script","style","textarea"):
            bad.append(table(f"A<{tag}>X</{tag}示>B"))  # No real close.
        for case in bad:
            src.write_bytes(case if isinstance(case, bytes) else case.encode())
            message = run(src, dst, status=1)
            if case == "FAKE no table":
                assert "未找到" in message
            if isinstance(case,str) and case.startswith("<table><tr><td>A<!--"):
                assert "注释" in message
            if isinstance(case,str) and "<![CDATA[FAKE</" in case:
                assert "CDATA 未闭合" in message
            if isinstance(case,str) and "<!--FAKE</" in case:
                assert "注释未闭合" in message
            if isinstance(case, str) and len(case)>32767 and "xxxx" in case:
                assert "32767" in message
            assert not dst.exists() and not list(t.glob(".html2xls-*"))
            dst.write_bytes(original)
            run(src, dst, "--force", status=1)
            assert dst.read_bytes() == original and not list(t.glob(".html2xls-*"))
            assert src.read_bytes() == (case if isinstance(case, bytes) else case.encode())
            dst.unlink()
        print(f"PASS CLI 默认输出、同文件/软硬链接、覆盖保护、{len(bad)} 种异常输入及失败清理")


def fidelity():
    cases = [
        ("A<script.x-f>F</script.x-f>B<script>0</script>C", "AFBC"),
        ("A<script>const x=\"<!--<script></script>FAKE<td>Y<script>-->\";</script>B", "AB"),
        ("A<svg><foreignObject><div><script>const x=\"<!--<script></script>FAKE<td>Y<script>-->\";</script></div></foreignObject></svg>B", "AB"),
        ("A<td.foo>FAKE</td.foo>B<my-el>C</my-el>", "AFAKEBC"),
        ("A<x-示例>X</x-示例>B<x-a.é>Y</x-a.é><x-😀>Z</x-😀>", "AXBYZ"),
        ("A<svg><text><![CDATA[FAKE<&amp;>]]></text></svg>B", "AFAKE<&amp;>B"),
        ('A<svg><style type="text/css"/><title>X</title></svg>B', "AXB"),
        ("A<svg><script /><title>X</title></svg>B", "AXB"),
        ("A<svg><g><style/><script type='FAKE'/></g><svg><script/></svg>"
         "<title><![CDATA[&#133;]]></title><style>FAKE</style></svg>B", "A&#133;B"),
        ("A<script>ignore </scriptx> too</sCrIpT >B<style>0</style>C", "ABC"),
        ('<img alt="x &lt; y">', "[图片: x < y]"),
        ("6", "6"), ("'6", "'6"), ("00123", "00123"),
        ("12345678901234567890", "12345678901234567890"), ("=1+2", "=1+2")]
    html = "<!DOCTYPE html><table><tr>"+"".join("<td>"+v for v,_ in cases)+"</table>"
    sheets = [("Table1", [[v for _,v in cases]], [])]
    html += ("<table><thead><tr><th>FAKE<th>B<th>C</thead>"
             "<tbody><tr><td rowspan=0 colspan=2>X<td>Y<tr><td>Z</tbody>"
             "<tfoot><tr><td>W</tfoot></table><table><tr><td rowspan=3>FAKE</table>")
    sheets += [("Table2", [["FAKE","B","C"],["X","","Y"],["","","Z"],["W","",""]], ["A2:B3"]),
               ("Table3", [["FAKE"],[""],[""]], ["A1:A3"])]
    for original, assigned in [("Łódź","Łódź"),("łódź","łódź (2)"),("Ё","Ё"),("ё","ё (2)"),
                               ("Ā","Ā"),("ā","ā (2)"),("𐐀","𐐀"),("𐐨","𐐨 (2)"),
                               ("Straße","Straße"),("STRASSE","STRASSE (2)")]:
        html += table(original, original)
        sheets.append((assigned, [[original]], []))
    src = example("fidelity", html)
    dst = src.with_suffix(".xls")
    assert "13 张表，18 行" in run(src, dst, "--force")
    stream = workbook(dst)
    assert [v[8:].decode("utf-16le") for k,v in records(stream) if k==0x85] == [s[0] for s in sheets]
    return {dst:sheets}


def fixtures():
    expected = {}
    sample = BUILD/"synthetic.xls"
    out = run(ROOT/"samples/synthetic.html", sample, "--force")
    assert "1 张表，3 行，1 张图片已嵌入" in out and "0 张图片未嵌入" in out
    expected[sample] = [("导出示例", [
        ["Issuer", "Name", "Type", "QR Code", "UUID", "Note", "Favorite", "Algo",
         "Digits", "Secret", "Counter", "PIN"],
        ["Example Corp", "user@example.com", "TOTP", "",
         "00000000-1111-2222-3333-444444444444", "中文备注 & 符号 <测试>", "true",
         "SHA1", "6", "FAKESECRETEXAMPLE000", "-", "-"],
        ["", "00123", "HOTP", "", "12345678901234567890", "", "false", "SHA256",
         "8", "FAKESECRETEXAMPLE111", "42", "0000"]], [])]
    print(out.strip(), "OLE2", sample.read_bytes()[:8].hex(" ").upper())
    assert sample.read_bytes()[:8] == MAGIC

    def add(name, html, sheets, images=0):
        src = example(name, html)
        out = run(src, src.with_suffix(".xls"), "--force")
        rows = sum(len(grid) for _,grid,_ in sheets)
        assert f"{len(sheets)} 张表，{rows} 行" in out and f"{images} 张图片未嵌入" in out
        expected[src.with_suffix(".xls")] = sheets

    name = "例"*30
    html = """\ufeff<meta charset="other"><title>FAKE title</title><h1>FAKE h1</h1>
    文本<!-- <table></table> --><style>table{}</style><script>'<table>'</script>
    <TABLE><caption> [FAKE]:*?/\\ </caption>
    <tr><th ROWSPAN='2'>名<br/>字<th colspan="2">ABC</th><th>空</th></tr>
    <tr><td><b> 中</b>文&nbsp; &#x1F600; &#123; &amp; &lt; &gt; &quot; &#39; </td>
    <td> FAKE<script>var s = '</td><td>'</script><style>td</style> <br> example</td><td> </td>
    <tr><td colspan=2 rowspan=2><img src=x></td><td><img alt=' FAKE &amp;  示例 '/></td>
    <td>=1+2</td></tr><tr><td>0000</td><td>2026-01-02</td></tr></TABLE>"""
    html += table("😀", "fake") + table("FAKE", name+"😀尾") + table("FAKE", name+"😀尾")
    html += table("example") + table("外"+table("内","嵌套")+"部","外层")
    html += """<table><tbody><tr><td rowspan=0>FAKE<td>1<tr><td>2</tbody>
               <tbody><tr><td>3<td>4</tbody></table>"""
    add("multiple", html, [
        ("FAKE", [["名 字", "ABC", "", "空"], ["", "中文 😀 { & < > \" '", "FAKE example", ""],
                  ["[图片]", "", "[图片: FAKE & 示例]", "=1+2"], ["", "", "0000", "2026-01-02"]],
         ["A1:A2", "B1:C1", "A3:B4"]),
        ("fake (2)", [["😀"]], []), (name, [["FAKE"]], []),
        (name[:27]+" (2)", [["FAKE"]], []), ("Table5", [["example"]], []),
        ("外层", [["外部"]], []), ("嵌套", [["内"]], []),
        ("Table8", [["FAKE", "1"], ["", "2"], ["3", "4"]], ["A1:A2"])], 2)
    add("heading", "<h1>FAKE <em>测试</em></h1>"+table("  1 < 2 &amp; 3 > 2   "),
        [("FAKE 测试", [["1 < 2 & 3 > 2"]], [])])
    add("empty", table("&nbsp;"), [("Table1", [[""]], [])])
    add("empty-merges", """<table>
        <tr><td>A<td rowspan=2></td><td rowspan=0> &nbsp; </td><td colspan=2></td>
        <td rowspan=2>X<td colspan=2>Y<td>B
        <tr><td>C<td><td><td><td><td>D</table>""",
        [("Table1", [["A","","","","","X","Y","","B"], ["C","","","","","","","","D"]],
          ["B1:B2","C1:C2","D1:E1","F1:F2","G1:H1"])])
    add("c1-names", table("1","&#133;")+table("2","…")+table("3","&#x85;"),
        [("…",[["1"]],[]), ("… (2)",[["2"]],[]), ("… (3)",[["3"]],[])])
    add("c1-title", "<title>X&#128;&#133;Y</title>"+table("FAKE"), [("X€…Y",[["FAKE"]],[])])
    # H2/H4/H5 and M1. Compare fixed literals in both BIFF8 and Calc's XLSX.
    add("markup", """<html><head><title>FAKE &Lt;</title><body>
        <table><colgroup><col><col><tbody><tr>
        <td>A<svg><title><![CDATA[X]]></title></svg>B<td>A<svg><title>X</title></svg>B
        <td><svg><title><![CDATA[X]]></title></svg>
        <td><svg><title>中&amp;<![CDATA[<&amp;>😀]]>尾</title></svg>
        <td>A<!---->X<!--Y-->B<td>A<!-- <td> -- x -->B
        <tr><td>A<!--FAKE<!-->B<td>A<!--<!-->B<td>A<!--FAKE<! -->B
        <td>A<!--FAKE<!-->B<!---->C<td>X<!--<!--><td>Y
        <tr><td>&lt;|&Lt;|&LT;|&gt;|&Gt;|&GT;|&aMp;|&AMP;|&amp;
        <td>&quot;&QUOT;&apos;&#39;&#x1F600;&nbsp;Z<td>&lT; &gT; &fake; &NbSp;
        <td><img alt="&Lt; &aMp; &gt;"><td><B><i>A</I></b><br>Y
        <td><p>A<p>B<ul><li>C<li>D</ul>
        <tbody><tr><th>E<th>F</table></html>""",
        [("FAKE ≪", [["AXB", "AXB", "X", "中&<&amp;>😀尾", "AXB", "AB"],
                    ["AB", "AB", "AB", "ABC", "X", "Y"],
                    ["<|≪|<|>|≫|>|&aMp;|&|&", "\"\"''😀 Z", "&lT; &gT; &fake; &NbSp;",
                     "[图片: ≪ &aMp; >]", "A Y", "ABCD"], ["E", "F"]], [])], 1)
    add("entity-names", table("1","&Lt;")+table("2","&lt;")+table("3","&LT;")+
        table("4","&Gt;")+table("5","&gt;")+table("6","≫")+table("7","&aMp;"),
        [("≪",[["1"]],[]), ("<",[["2"]],[]), ("< (2)",[["3"]],[]),
         ("≫",[["4"]],[]), (">",[["5"]],[]), ("≫ (2)",[["6"]],[]), ("&aMp;",[["7"]],[])])
    # The ten mutated cells which previously lost text or changed code points.
    add("mutation-values", """<table><tr>
        <td><svg><title><![CDATA[W]]></title></svg>6<td>-<svg><title><![CDATA[Z]]></title></svg>
        <td>user@example<svg><title><![CDATA[T]]></title></svg>.com
        <td>8<svg><title><![CDATA[O]]></title></svg><td><svg><title><![CDATA[A]]></title></svg>TOTP
        <tr><td>Digit&Gt;s<td>user@example.&Lt;com<td>8&Gt;<td>FAKESECRETEXAMPL&Gt;E000<td>&Gt;PIN
        </table>""", [("Table1",[["W6","-Z","user@exampleT.com","8O","ATOTP"],
                                  ["Digit≫s","user@example.≪com","8≫","FAKESECRETEXAMPL≫E000","≫PIN"]],[])])
    add("nested-tags", table("<div>外"+table("内")+"</div>部"),
        [("Table1",[["外部"]],[]), ("Table2",[["内"]],[])])
    # H8/M7. The same opener in HTML is ordinary script/style text. Check
    # both context changes, including restoration after a nested SVG.
    svg_cases=[]
    for tag in ("script","style"):
        fake=f"</{tag}>FAKE<{tag}>"
        for body in (f"<![CDATA[/* {fake} */]]>", f"<!-- {fake} -->",
                     f"<![CDATA[</{tag}>]]>", f"<!-- </{tag}> -->",
                     f"<![CDATA[<!--{fake}]]><!-- <![CDATA[{fake} -->"):
            svg_cases.append(f"A<svg><{tag}>{body}</{tag}><title>X</title></svg>B")
        svg_cases += [f"A<{tag}><![CDATA[</{tag}>XB", f"A<{tag}><!--</{tag}>XB",
                      f"A<svg><foreignObject><div><{tag}><!--</{tag}>X</div></foreignObject></svg>B",
                      f"A<svg><foreignObject><svg><{tag}/></svg>X</foreignObject><{tag}/></svg>B",
                      f"A<SVG><foreignObject><svg><{tag}><![CDATA[{fake}]]></{tag}>X</svg>"
                      f"</foreignObject><{tag}/></SVG>B"]
    add("svg-raw","<table><tr><td>"+"<td>".join(svg_cases)+"</table>",
        [("Table1",[["AXB"]*len(svg_cases)],[])])
    # H9. A premature or a missed exit changes the number of real columns.
    bodies=["<!--><script>", "<!---><script>", "<!-->x<ScRiPt >", "<!----><script>",
            "<!--FAKE--><script>", "<script>", "<!--<script>---><script>",
            "<!--<script></script>FAKE<td>Y<script>-->",
            "<!--x-><script></script>FAKE<td>Y-->",  # One dash cannot exit.
            "<!--<script>x-></script>FAKE<td>Y-->",
            "<!--<script></script示></script>FAKE<td>Y-->"]
    bodies += ["<!--<script"+tail+">" for tail in ("\v","\vFAKE","\x01","\x1f","\x7f")]
    bodies += ["<!--<script></script"+tail+"></script>FAKE<td>Y-->" for tail in ("\v","!","x")]
    rows=[twin_scripts(body) for body in bodies]
    rows.append('<tr><td>A<svg><foreignObject><div><script><!--><script></script>B'
                '<script>--></script></div></foreignObject></svg>D</td><td>X</td></tr>')
    add("script-escapes","<table>"+"".join(rows)+"</table>",
        [("Table1",[["AB","CD"]]*len(bodies)+[["ABD","X"]],[])])
    # Only HTML delimiters switch layers. VT still folds in visible text.
    rows=[twin_scripts("<!--<ScRiPt"+tail+">") for tail in ("\t","\n","\f","\r"," ","/","")]
    add("script-delimiters","<table>"+"".join(rows)+"<tr><td>A\vB</table>"
        "<table><tr><td id=X\tcolspan=2>FAKE<td>B</table>",
        [("Table1",[["AD"]]*len(rows)+[["A B"]],[]),("Table2",[["FAKE","","B"]],["A1:B1"])])
    # M19. Do not consume a whole tag or require a '>' at the transition.
    nested=["<!--<script></script"+tail+">-->" for tail in SCRIPT_TAILS]
    nested.append("<!--<script></ScRiPt/FAKE")
    foreign=[f'<tr><td>A<svg><foreignObject><div><script>const a="{body}";</script>B'
             '</div></foreignObject></svg>C</td></tr>' for body in nested]
    add("script-double","<table>"+"".join(map(twin_scripts,nested))+"</table><table>"+"".join(foreign)+"</table>",
        [("Table1",[["AB","CD"]]*len(nested),[]), ("Table2",[["ABC"]]*len(nested),[])])
    # M15. The slash in the literal title text is removed by sheet-name cleanup.
    title="<title>A</title示></titleé></title😀>B</title>"
    rows=[]
    grid=[]
    for suffix in ("示","é","😀","x",".示","\u0301"):
        value=f"FAKE</textarea{suffix}>X"
        rows.append(f'<tr><td>A<script>const s="FAKE</script{suffix}>X";</script>B'
                    f'<td>A<style>FAKE</style{suffix}>X</style>B'
                    f'<td>A<textarea>{value}</textarea>B'
                    f'<td>A<svg><script></script{suffix}></script></svg>B')
        grid.append(["AB","AB","A"+value+"B","AB"])
    add("raw-names",title+"<table>"+"".join(rows)+"</table>",
        [("A<title示><titleé><title😀>B",grid,[])])
    add("span-entities","<table><tr><td colspan=&#50;>A<td>B<tr><td>C<td>D</table>"
        "<table><tr><td rowspan=&#x32;>A<td>B<tr><td>C<td>D</table>"
        "<table><tr><td rowspan='&#48;' colspan='&#32;&#X0032;&#9;'>A<td>B<tr><td>C</table>"
        "<table><tr><td rowspan=&#50;57 colspan=2>FAKE<td>B<tr><td>C</table>"
        "<table><tr><td rowspan=&#50;>A<td colspan='&#x32;'>B<tr><td>C</table>",
        [("Table1",[["A","","B"],["C","D"]],["A1:B1"]),
         ("Table2",[["A","B"],["","C","D"]],["A1:A2"]),
         ("Table3",[["A","","B"],["","","C"]],["A1:B2"]),
         ("Table4",[["FAKE","","B"],["","","C"]]+[[""]]*255,["A1:B257"]),
         ("Table5",[["A","B",""],["","C"]],["A1:A2","B1:C1"])])
    add("span-tail", "<table><tr><td rowspan=0>A<td rowspan=3>B</table>"
        "<table><tr><td rowspan=0 colspan=2>A<td rowspan=4>B<tr><td>C</table>"
        "<table><tbody><tr><td rowspan=0 colspan=2>A<td>B<tr><td>C<tbody><tr><td>D</table>"
        "<table><tr><td rowspan=0>X</table>",
        [("Table1",[["A","B"],["",""],["",""]],["A1:A3","B1:B3"]),
         ("Table2",[["A","","B",""],["","","","C"],["","","",""],["","","",""]],["A1:B4","C1:C4"]),
         ("Table3",[["A","","B"],["","","C"],["D"]],["A1:B2"]),
         ("Table4",[["X"]],[])])
    values = ["x"*4105+"😀FAKE", "例"*32767, "example"*3000+"🌍", "0"*1000, "尾"]
    add("long", "<table><tr>"+"".join("<td>"+v+"</td>" for v in values)+"</tr></table>",
        [("Table1", [values], [])])
    add("duplicates", table("FAKE", "example")+table("2", "example (2)")+
        table("3", "EXAMPLE")+table("4", "example"),
        [(name, [[value]], []) for name, value in
         [("example", "FAKE"), ("example (2)", "2"), ("EXAMPLE (3)", "3"), ("example (4)", "4")]])
    expected.update(fidelity())
    from pictures import images
    inspect = images(expected, example, run, sample)
    for name, grid in [
        ("display", [["WWWWWWWWWW","X","FAKE","X"], ["FAKEWWWWMMMM88WW","X","6","X"],
                     ["FAKEWM@example.com","X","00123","X"], ["FAKEWWWWWWWWWWWW","X","'6","X"],
                     ["FAKE123456789012","X","=1+2","X"], ["iiiifakeiiiiiiii","X","0000","X"]]),
        ("head", [["FAKEWWWWWWWWWWWW","X"],["FAKEWWWWWWWWWWWW","X"],
                  ["6","X"],["00123","X"],["2026-01-01","X"]])]:
        html="<table>"+"".join("<tr>"+("<th>" if i==0 else "<td>")+
                ("<th>" if i==0 else "<td>").join(row) for i,row in enumerate(grid))+"</table>"
        add(name,html,[("Table1",grid,[])])
    # Independent sheets keep the widest test from masking clipping in the others.
    for name,cases in WIDTH_CASES.items():
        add(name,"".join("<table><tr><td>"+v.replace("&","&amp;")+"<td>NEXT</table>" for v,_,_ in cases),
            [(f"Table{i}",[[v,"NEXT"]],[]) for i,(v,_,_) in enumerate(cases,1)])
    for path in expected:
        check_format(path)
    print("PASS CFB 链、BIFF8 BOF、文本格式、列宽、加粗、冻结窗格、BLANK")
    calc(expected)
    for path, sheets in expected.items():
        compare(path, sheets)
    inspect()
    from verify import layout_checks
    layout_checks()


def stress():
    data = [f"FAKE-example-{i:04d}".ljust(1000, "x") for i in range(5000)]
    src = BUILD/"stress.html"
    dst = src.with_suffix(".xls")
    try:
        with src.open("w", encoding="utf-8") as f:
            f.write("<table>")
            for r in range(10000):
                start = r*20 % len(data)
                f.write("<tr>"+"".join("<td>"+v+"</td>" for v in data[start:start+20])+"</tr>")
            f.write("</table>")
        assert "10000 行" in run(src, src.with_suffix(".xls"), "--force")
        src.unlink()
        check_stress(dst, data)
        calc([dst])
        compare_stress(dst, data)
        print(f"PASS 10000×20，每格 1000 字符，核对 200000 个位置和文本，DIFAT，{dst.stat().st_size} 字节")
    finally:
        src.unlink(missing_ok=True)
        dst.unlink(missing_ok=True)
        dst.with_suffix(".xlsx").unlink(missing_ok=True)
    rows = "<tr><td colspan=2>FAKE</td></tr>"*1050
    many = example("many", "<table>"+rows+"</table>")
    run(many, many.with_suffix(".xls"), "--force")
    stream = workbook(many.with_suffix(".xls"))
    offset, = [u32(v, 0) for k, v in records(stream) if k == 0x85]
    assert [u16(v, 0) for k, v in records(stream, offset) if k == 0xe5] == [1027, 23]
    print("PASS 1050 个合并区域分段")
    edge = example("edge", "<table>"+"<tr>"*65536+"<td colspan=255>FAKE<td>example</table>")
    run(edge, edge.with_suffix(".xls"), "--force")
    stream = workbook(edge.with_suffix(".xls"))
    off, = [u32(v, 0) for k, v in records(stream) if k == 0x85]
    cells = [(u16(v, 0), u16(v, 2)) for k, v in records(stream, off) if k == 0xfd]
    assert cells == [(65535, 0), (65535, 255)]
    names = example("names", table("FAKE", "example")*2048)
    run(names, names.with_suffix(".xls"), "--force")
    stream = workbook(names.with_suffix(".xls"))
    tabs = [v[8:].decode("utf-16le") for k, v in records(stream) if k == 0x85]
    assert len(set(tabs)) == 2048 and tabs[-1] == "example (2048)"
    print("PASS 65536 行 × 256 列边界和 2048 张同名表")


if __name__ == "__main__":
    release_metadata()
    validation()
    fixtures()
    stress()
