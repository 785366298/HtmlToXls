package core

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Keep the handle open so a replacement cannot reuse the identity.
// Equal length and timestamp alone do not rule out an in-place edit.
type fileSnapshot struct {
	file *os.File
	info os.FileInfo
	sum  [sha256.Size]byte
}

func sameVersion(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// Bound the read even if another process keeps appending. On the first
// input pass, hash exactly the bytes sent to the HTML parser.
func (s *fileSnapshot) digest(dst io.Writer) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	h := sha256.New()
	var w io.Writer = h
	if dst != nil {
		w = io.MultiWriter(dst, h)
	}
	size := s.info.Size()
	n, err := io.Copy(w, io.NewSectionReader(s.file, 0, size))
	if err != nil {
		return sum, err
	}
	now, err := s.file.Stat()
	if err != nil {
		return sum, err
	}
	if n != size || !sameVersion(s.info, now) {
		return sum, errors.New("读取期间文件已改变")
	}
	h.Sum(sum[:0])
	return sum, nil
}

func (s *fileSnapshot) unchanged() bool {
	// Observe ctime only across the final read and publication checks.
	// Metadata may have settled since the original snapshot was taken.
	before, err := s.file.Stat()
	if err != nil || !sameVersion(s.info, before) {
		return false
	}
	s.info = before
	sum, err := s.digest(nil)
	return err == nil && sum == s.sum
}

// Output binds an overwrite decision to the directory and file inspected
// before the GUI prompt (or before the CLI starts reading). All changes are
// made relative to root, never by resolving the user-supplied path again.
type Output struct {
	root *os.Root
	dir  os.FileInfo
	name string
	old  fileSnapshot
}

// PrepareOutput returns a single-use destination. The caller must Close it.
func PrepareOutput(path string) (*Output, error) {
	if !ValidOutput(path) {
		return nil, fmt.Errorf("请指定 .xls 输出路径")
	}
	// Split preserves the meaning of a symlink followed by "..".
	dir, name := filepath.Split(path)
	// CreateFile expects non-root Windows directories without a trailing separator.
	if runtime.GOOS == "windows" {
		dir = filepath.Dir(path)
	}
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("无法打开输出目录：%w", err)
	}
	t := &Output{root: root, name: name}
	if err := t.inspect(); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

func (t *Output) inspect() error {
	dir, err := t.root.Stat(".")
	if err != nil {
		return fmt.Errorf("无法检查输出目录：%w", err)
	}
	t.dir = dir
	dest, err := t.root.Lstat(t.name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法检查输出文件：%w", err)
	}
	if dest.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("输出是符号链接，请选择普通文件，输入与输出不能指向同一文件")
	}
	if !dest.Mode().IsRegular() {
		return fmt.Errorf("目标不是普通文件")
	}
	t.old.file, err = openSnapshot(t.root.Open(t.name))
	if err != nil {
		return fmt.Errorf("无法检查已有目标：%w", err)
	}
	t.old.info, err = t.old.file.Stat()
	if err != nil || !sameVersion(t.old.info, dest) {
		return errTargetChanged
	}
	t.old.sum, err = t.old.digest(nil)
	if err != nil {
		return fmt.Errorf("无法核对已有目标：%w", err)
	}
	return nil
}

var errTargetChanged = errors.New("输出目录或目标已改变，请重新确认")
var errInputChanged = errors.New("输入文件已改变，请重新转换")

func (t *Output) Exists() bool { return t.old.info != nil }

func (t *Output) Close() {
	if t.old.file != nil {
		t.old.file.Close()
	}
	t.root.Close()
}

func (t *Output) createTemp() (*os.File, string, error) {
	for i := 0; i < 10; i++ {
		name := ".htmltoxls-" + rand.Text()
		f, err := t.root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if !errors.Is(err, os.ErrExist) {
			return f, name, err
		}
	}
	return nil, "", os.ErrExist
}

// Only use the original path to detect moves. Even a change immediately
// after this check cannot redirect a rename, link or cleanup to another dir.
func (t *Output) checkDestination() error {
	current, err := os.Stat(t.root.Name())
	if err != nil || !os.SameFile(t.dir, current) {
		return errTargetChanged
	}
	if t.Exists() {
		dest, err := t.root.Lstat(t.name)
		if err != nil || !sameVersion(t.old.info, dest) || !sameChangeTime(t.old.info, dest) {
			return errTargetChanged
		}
	}
	return nil
}

var errTempChanged = errors.New("临时工作簿已改变，请重新转换")

// Do not publish or remove somebody else's file under a reused temp name.
func (t *Output) checkTemp(name string, original os.FileInfo) error {
	info, err := t.root.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(info, original) {
		return errTempChanged
	}
	return nil
}

func (t *Output) publish(force bool, write func(io.WriteSeeker) error, input *fileSnapshot, progress Progress) (result error) {
	if t.Exists() && !force {
		return fmt.Errorf("输出文件已存在，未覆盖")
	}
	f, name, err := t.createTemp()
	if err != nil {
		return fmt.Errorf("不能在输出目录创建临时文件：%w", err)
	}
	original, statErr := f.Stat()
	moved := false
	defer func() {
		if moved {
			return
		}
		var cleanErr error
		if original != nil {
			cleanErr = t.checkTemp(name, original)
		}
		if cleanErr == nil {
			cleanErr = t.root.Remove(name)
		}
		if cleanErr != nil && !errors.Is(cleanErr, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("临时工作簿清理失败：%w", cleanErr))
		}
	}()
	if statErr != nil {
		f.Close()
		return fmt.Errorf("无法检查临时工作簿：%w", statErr)
	}
	expected := newTempWriter(f)
	if err := writeAndClose(expected, write); err != nil {
		return err
	}
	if progress != nil {
		progress("正在核对文件内容…")
	}
	if err := t.checkTemp(name, original); err != nil {
		return err
	}
	temp, err := t.openForPublish(name)
	if err != nil {
		return fmt.Errorf("无法复核临时工作簿：%w", err)
	}
	defer temp.Close()
	verified, err := expected.checkTempContent(temp, original)
	if err != nil {
		return err
	}
	// A workbook can be much larger than its HTML. Rehash the input
	// and approved target only after that entire read, even on volumes
	// where two saves can have identical timestamps.
	if input != nil && !input.unchanged() {
		return errInputChanged
	}
	if t.Exists() && !t.old.unchanged() {
		return errTargetChanged
	}
	// No more bulk reads or progress callbacks. Check all three paths
	// again, including changes to already-read parts of the temp file.
	if current, err := t.root.Lstat(name); err != nil || !sameVersion(verified, current) || !sameChangeTime(verified, current) {
		return errTempChanged
	}
	if input != nil {
		if current, err := os.Stat(input.file.Name()); err != nil || !sameVersion(input.info, current) || !sameChangeTime(input.info, current) {
			return errInputChanged
		}
	}
	if err := t.checkDestination(); err != nil {
		return err
	}
	if t.Exists() {
		// Older Windows filesystems need the previous handle closed to rename.
		if runtime.GOOS == "windows" {
			if err := t.old.file.Close(); err != nil {
				return err
			}
			t.old.file = nil
		}
		err = t.root.Rename(name, t.name)
		moved = err == nil
	} else {
		// --force cannot authorize an overwrite of a file that did not
		// exist at inspection time. Publish without replacement.
		moved, err = t.publishNew(name, temp)
	}
	if err != nil {
		return fmt.Errorf("发布失败，请检查目标是否已存在、被占用或不可写：%w", err)
	}
	return nil
}

func writeAndClose(w *tempWriter, write func(io.WriteSeeker) error) (result error) {
	defer func() {
		if err := w.file.Close(); err != nil {
			result = errors.Join(result, fmt.Errorf("关闭临时文件失败：%w", err))
		}
	}()
	if err := write(w); err != nil {
		return fmt.Errorf("生成工作簿失败：%w", err)
	}
	if err := w.file.Sync(); err != nil {
		return fmt.Errorf("刷新临时文件失败：%w", err)
	}
	return nil
}
