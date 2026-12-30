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
	var report Report
	if !ValidPath(input) || !ValidOutput(output) {
		return report, fmt.Errorf("请指定输入文件和 .xls 输出路径")
	}
	phase := func(s string) {
		if progress != nil {
			progress(s)
		}
	}
	phase("正在读取 HTML…")
	src, e := os.Stat(input)
	if e != nil || !src.Mode().IsRegular() {
		return report, fmt.Errorf("无法读取输入文件")
	}
	if dest, err := os.Stat(output); err == nil {
		if os.SameFile(src, dest) {
			return report, fmt.Errorf("输入与输出不能是同一文件")
		}
		if !force {
			return report, fmt.Errorf("输出文件已存在，未覆盖")
		}
		if !dest.Mode().IsRegular() {
			return report, fmt.Errorf("目标不是普通文件")
		}
	} else if !os.IsNotExist(err) {
		return report, fmt.Errorf("无法检查输出文件")
	}
	f, e := os.Open(input)
	if e != nil {
		return report, fmt.Errorf("无法打开输入文件")
	}
	var data strings.Builder
	data.Grow(int(min(src.Size(), 256<<20)))
	_, e = io.Copy(&data, f)
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		return report, fmt.Errorf("读取 HTML 失败")
	}
	phase("正在解析表格和图片…")
	b, e := Parse(data.String())
	if e != nil {
		return report, e
	}
	phase("正在生成 Excel 工作簿…")
	e = publish(output, force, b.Write)
	if e != nil {
		return report, e
	}
	return b.Report, nil
}
func publish(path string, force bool, write func(io.WriteSeeker) error) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".htmltoxls-*")
	if e != nil {
		return fmt.Errorf("不能在输出目录创建临时文件")
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()
	if e = write(f); e != nil {
		return fmt.Errorf("生成工作簿失败：%w", e)
	}
	if f.Sync() != nil {
		return fmt.Errorf("刷新临时文件失败")
	}
	if f.Close() != nil {
		return fmt.Errorf("关闭临时文件失败")
	}
	if e = commit(name, path, force); e != nil {
		return fmt.Errorf("发布失败，请检查目标是否已存在、被占用或不可写")
	}
	return nil
}
