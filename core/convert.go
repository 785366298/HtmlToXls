package core

import (
	"fmt"
	"io"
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
	inputFile, e := os.Open(input)
	if e != nil {
		return report, fmt.Errorf("无法打开输入文件")
	}
	defer inputFile.Close()
	opened, e := inputFile.Stat()
	if e != nil || !os.SameFile(src, opened) {
		return report, fmt.Errorf("输入文件已改变")
	}
	if t.Exists() {
		if os.SameFile(opened, t.original) {
			return report, fmt.Errorf("输入与输出不能是同一文件")
		}
		if !force {
			return report, fmt.Errorf("输出文件已存在，未覆盖")
		}
	}
	phase("正在读取 HTML…")
	var data strings.Builder
	data.Grow(int(min(opened.Size(), 256<<20)))
	_, e = io.Copy(&data, inputFile)
	if e != nil {
		return report, fmt.Errorf("读取 HTML 失败")
	}
	phase("正在解析表格和图片…")
	b, e := Parse(data.String())
	if e != nil {
		return report, e
	}
	phase("正在生成 Excel 工作簿…")
	e = t.publish(force, func(w io.WriteSeeker) error {
		if err := b.Write(w); err != nil {
			return err
		}
		if current, err := os.Stat(input); err != nil || !os.SameFile(opened, current) {
			return fmt.Errorf("输入文件已改变")
		}
		return nil
	})
	if e != nil {
		return report, e
	}
	return b.Report, nil
}
