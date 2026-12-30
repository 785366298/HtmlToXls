package core

import (
	"os"
	"syscall"
)

func commit(temp, path string, force bool) error {
	a, e := syscall.UTF16PtrFromString(temp)
	if e != nil {
		return e
	}
	b, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	if force {
		return os.Rename(temp, path)
	}
	return syscall.MoveFile(a, b)
}
