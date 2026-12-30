package args

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "FAKE.html")
	output := filepath.Join(dir, "FAKE.xls")
	if err := os.WriteFile(input, []byte("<table><tr><td>FAKE</table>"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{nil, {input}, {input, "--force"}, {input, input}, {"--force", output}, {input, output, "force"}} {
		if status, _ := Run(a, false); status != 2 {
			t.Fatal(a, status)
		}
	}
	for _, x := range []struct {
		args []string
		code int
	}{{[]string{input}, 0}, {[]string{input, output}, 1}, {[]string{input, output, "--force"}, 0}, {[]string{output, output, "--force"}, 1}} {
		if status, msg := Run(x.args, true); status != x.code {
			t.Fatal(x.args, status, msg)
		}
	}
}

func TestOutputSuffix(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "合成.html")
	if err := os.WriteFile(src, []byte("<table><tr><td>FAKE</table>"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".xls", ".XlS", ".XLS", ".xlſ", ".XLſ", ".xlsx", ".xls ", ".xls.bak"} {
		dst := filepath.Join(dir, "中文 路径"+ext)
		code, _ := Run([]string{src, dst, "--force"}, false)
		_, err := os.Stat(dst)
		if ext == ".xls" || ext == ".XlS" || ext == ".XLS" {
			if code != 0 || err != nil {
				t.Fatalf("%q: %d, %v", ext, code, err)
			}
		} else if code != 2 || !os.IsNotExist(err) {
			t.Fatalf("unexpected publication for %q: %d, %v", ext, code, err)
		}
	}
}
