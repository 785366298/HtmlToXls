package args

import (
	"htmltoxls/core"
)

func Run(a []string, allowDefault bool) (int, string) {
	if allowDefault && len(a) == 1 {
		a = append(a, core.DefaultPath(a[0]))
	}
	if len(a) != 2 && (len(a) != 3 || a[2] != "--force") || !core.ValidPath(a[0]) || !core.ValidOutput(a[1]) {
		return 2, "用法：HtmlToXls.exe 输入.html 输出.xls [--force]"
	}
	report, err := core.Convert(a[0], a[1], len(a) == 3, nil)
	if err != nil {
		return 1, err.Error()
	}
	return 0, report.Summary() + "\n" + report.Reasons()
}
