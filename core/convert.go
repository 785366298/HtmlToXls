package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func DefaultPath(input string) string { return strings.TrimSuffix(input, filepath.Ext(input)) + ".xls" }
func ValidPath(path string) bool {
	return path != "" && !strings.HasPrefix(path, "--") && strings.TrimSpace(path) != ""
}
func ValidOutput(path string) bool {
	ext := filepath.Ext(path)
	return ValidPath(path) && len(ext) == len(".xls") && prefix(ext, ".xls")
}

type Progress func(string)

func Convert(input, output string, force bool, progress Progress) (Report, error) {
	t, err := PrepareOutput(output)
	if err != nil {
		return Report{}, err
	}
	defer t.Close()
	return t.Convert(input, force, progress)
}

// Convert keeps the input open until the workbook has been published.
func (t *Output) Convert(input string, force bool, progress Progress) (Report, error) {
	var report Report
	if !ValidPath(input) {
		return report, fmt.Errorf("请指定输入文件")
	}
	phase := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	src, e := os.Stat(input)
	if e != nil || !src.Mode().IsRegular() {
		return report, fmt.Errorf("无法读取输入文件")
	}
	inputFile, e := openSnapshot(os.Open(input))
	if e != nil {
		return report, fmt.Errorf("无法打开输入文件：%w", e)
	}
	defer inputFile.Close()
	opened, e := inputFile.Stat()
	source := fileSnapshot{file: inputFile, info: opened}
	if e != nil || !sameVersion(opened, src) {
		return report, errInputChanged
	}
	if t.Exists() {
		if os.SameFile(opened, t.old.info) {
			return report, fmt.Errorf("输入与输出不能是同一文件")
		}
		if !force {
			return report, fmt.Errorf("输出文件已存在，未覆盖")
		}
	}
	phase("正在读取 HTML…")
	var data strings.Builder
	data.Grow(int(min(opened.Size(), 256<<20)))
	source.sum, e = source.digest(&data)
	if e != nil {
		return report, fmt.Errorf("读取 HTML 失败：%w", e)
	}
	phase("正在解析表格和图片…")
	b, e := Parse(data.String())
	if e != nil {
		return report, e
	}
	phase("正在生成 Excel 工作簿…")
	e = t.publish(force, b.Write, &source, progress)
	if e != nil {
		return report, e
	}
	return b.Report, nil
}
