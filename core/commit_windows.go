package core

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	reopenFile  = syscall.NewLazyDLL("kernel32.dll").NewProc("ReOpenFile")
	ntdll       = syscall.NewLazyDLL("ntdll.dll")
	setFileInfo = ntdll.NewProc("NtSetInformationFile")
	dosError    = ntdll.NewProc("RtlNtStatusToDosError")
)

// Use FileRenameInformation with ReplaceIfExists=false. Root.Rename always
// allows replacement, and Root.Link would exclude FAT and exFAT volumes.
// Both handles come from the pinned directory. Only a leaf name goes to NT.
func (t *Output) publishNew(name string, original os.FileInfo) (moved bool, err error) {
	dir, err := t.root.Open(".")
	if err != nil {
		return false, err
	}
	defer dir.Close()
	temp, err := t.root.Open(name)
	if err != nil {
		return false, err
	}
	defer temp.Close()
	if info, err := temp.Stat(); err != nil || !os.SameFile(info, original) {
		return false, errTempChanged
	}

	const deleteAccess = 0x10000
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	h, _, callErr := reopenFile.Call(temp.Fd(), deleteAccess|syscall.SYNCHRONIZE, share, 0)
	if syscall.Handle(h) == syscall.InvalidHandle {
		return false, callErr
	}
	defer syscall.CloseHandle(syscall.Handle(h))

	var rename struct {
		ReplaceIfExists byte
		RootDirectory   uintptr
		FileNameLength  uint32
		FileName        [syscall.MAX_PATH]uint16
	}
	leaf, err := syscall.UTF16FromString(t.name)
	if err != nil || len(leaf) > len(rename.FileName) {
		return false, syscall.EINVAL
	}
	rename.RootDirectory = dir.Fd()
	rename.FileNameLength = uint32((len(leaf) - 1) * 2)
	copy(rename.FileName[:], leaf)
	const fileRenameInformation = 10
	var iosb [2]uintptr // IO_STATUS_BLOCK
	status, _, _ := setFileInfo.Call(h, uintptr(unsafe.Pointer(&iosb)), uintptr(unsafe.Pointer(&rename)),
		unsafe.Sizeof(rename), fileRenameInformation)
	if uint32(status) != 0 {
		code, _, _ := dosError.Call(status)
		return false, syscall.Errno(code)
	}
	return true, nil
}
