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

// Reopen by handle, never by path. Refuse conflicting writers before
// taking a snapshot and deny writes/deletes until the handle is closed.
// Only the temp file needs delete access and sharing for publication.
func reopenReadOnly(f *os.File, access, share uintptr) (*os.File, error) {
	defer f.Close()
	h, _, callErr := reopenFile.Call(f.Fd(), syscall.GENERIC_READ|syscall.SYNCHRONIZE|access, share, 0)
	if syscall.Handle(h) == syscall.InvalidHandle {
		return nil, callErr
	}
	return os.NewFile(h, f.Name()), nil
}

func openSnapshot(f *os.File, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	return reopenReadOnly(f, 0, syscall.FILE_SHARE_READ)
}

// Write sharing is denied for the lifetime of each verified handle.
func sameChangeTime(a, b os.FileInfo) bool { return true }

func (t *Output) openForPublish(name string) (*os.File, error) {
	temp, err := t.root.Open(name)
	if err != nil {
		return nil, err
	}
	const deleteAccess = 0x10000
	return reopenReadOnly(temp, deleteAccess, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_DELETE)
}

// Use FileRenameInformation with ReplaceIfExists=false. Root.Rename always
// allows replacement, and Root.Link would exclude FAT and exFAT volumes.
// Both handles come from the pinned directory. Only a leaf name goes to NT.
func (t *Output) publishNew(_ string, temp *os.File) (moved bool, err error) {
	dir, err := t.root.Open(".")
	if err != nil {
		return false, err
	}
	defer dir.Close()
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
	status, _, _ := setFileInfo.Call(temp.Fd(), uintptr(unsafe.Pointer(&iosb)), uintptr(unsafe.Pointer(&rename)),
		unsafe.Sizeof(rename), fileRenameInformation)
	if uint32(status) != 0 {
		code, _, _ := dosError.Call(status)
		return false, syscall.Errno(code)
	}
	return true, nil
}
