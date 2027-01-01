package core

import (
	"os"
	"syscall"
)

func openSnapshot(f *os.File, err error) (*os.File, error) {
	return f, err
}

// An in-place write, even one followed by restoring mtime, updates
// ctime. Check it again after the other files' content reads.
func sameChangeTime(a, b os.FileInfo) bool {
	return a.Sys().(*syscall.Stat_t).Ctim == b.Sys().(*syscall.Stat_t).Ctim
}

func (t *Output) openForPublish(name string) (*os.File, error) {
	return t.root.Open(name)
}

// Link is atomic and never replaces a concurrently created destination.
// The caller removes the extra temporary name through the same directory.
func (t *Output) publishNew(name string, _ *os.File) (moved bool, err error) {
	return false, t.root.Link(name, t.name)
}
