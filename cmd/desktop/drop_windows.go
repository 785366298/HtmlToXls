package main

import (
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Windows x64 passes POINTL (two packed LONGs) in a single argument.
type dataObject struct{ methods *[12]uintptr }
type formatEtc struct {
	format uint16
	target uintptr
	aspect uint32
	index  int32
	medium uint32
}
type storage struct {
	kind            uint32
	handle, release uintptr
}

var (
	oleReady, registered, acceptable bool
	dropMethods                      [7]uintptr
	dropObject                       struct{ methods *[7]uintptr }
	references                       atomic.Uint32
)

func queryInterface(this uintptr, id *syscall.GUID, out *uintptr) uintptr {
	*out = 0
	if id != nil && (id.Data1 == 0 || id.Data1 == 0x122) && id.Data2 == 0 && id.Data3 == 0 && id.Data4 == [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46} {
		*out = this
		references.Add(1)
		return 0
	}
	return 0x80004002
}
func supported(data *dataObject) bool {
	if data == nil || app.Busy {
		return false
	}
	f := formatEtc{format: 15, aspect: 1, index: -1, medium: 1}
	result, _, _ := syscall.SyscallN(data.methods[5], uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&f)))
	return int32(result) == 0
}
func dragOver(this, key, pt uintptr, effect *uint32) uintptr {
	*effect &= 1
	if !acceptable || app.Busy {
		*effect = 0
	}
	active := *effect == 1
	if active != highlight {
		highlight = active
		win(user, "InvalidateRect", hwnd, 0, 0)
	}
	return 0
}
func dragEnter(this uintptr, data *dataObject, key, pt uintptr, effect *uint32) uintptr {
	acceptable = supported(data)
	return dragOver(this, key, pt, effect)
}
func dragLeave(this uintptr) uintptr {
	acceptable = false
	highlight = false
	win(user, "InvalidateRect", hwnd, 0, 0)
	return 0
}
func drop(this uintptr, data *dataObject, key, pt uintptr, effect *uint32) uintptr {
	dragLeave(this)
	allowed := *effect & 1
	*effect = 0
	if allowed == 0 || !supported(data) {
		return 0
	}
	f := formatEtc{format: 15, aspect: 1, index: -1, medium: 1}
	var st storage
	result, _, _ := syscall.SyscallN(data.methods[3], uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&st)))
	if int32(result) == 0 {
		if st.kind == 1 && receiveDrop(st.handle) {
			*effect = 1
		}
		win(ole, "ReleaseStgMedium", uintptr(unsafe.Pointer(&st)))
	}
	return 0
}
func receiveDrop(handle uintptr) bool {
	if app.Busy {
		return false
	}
	if win(shell, "DragQueryFileW", handle, 0xffffffff, 0, 0) != 1 {
		app.Multiple()
		refresh()
		return false
	}
	size := win(shell, "DragQueryFileW", handle, 0, 0, 0) + 1
	buf := make([]uint16, size)
	if win(shell, "DragQueryFileW", handle, 0, uintptr(unsafe.Pointer(&buf[0])), size) == 0 {
		return false
	}
	choose(syscall.UTF16ToString(buf))
	return true
}
func startDrop() {
	oleReady = int32(win(ole, "OleInitialize", 0)) >= 0
	if oleReady {
		references.Store(1)
		dropMethods = [7]uintptr{
			syscall.NewCallback(queryInterface),
			syscall.NewCallback(func(this uintptr) uintptr { return uintptr(references.Add(1)) }),
			syscall.NewCallback(func(this uintptr) uintptr { return uintptr(references.Add(^uint32(0))) }),
			syscall.NewCallback(dragEnter), syscall.NewCallback(dragOver), syscall.NewCallback(dragLeave), syscall.NewCallback(drop),
		}
		dropObject.methods = &dropMethods
		registered = int32(win(ole, "RegisterDragDrop", hwnd, uintptr(unsafe.Pointer(&dropObject)))) == 0
	}
	if !registered {
		win(shell, "DragAcceptFiles", hwnd, 1)
	}
}
func stopDrop() {
	if registered {
		win(ole, "RevokeDragDrop", hwnd)
	} else {
		win(shell, "DragAcceptFiles", hwnd, 0)
	}
}
