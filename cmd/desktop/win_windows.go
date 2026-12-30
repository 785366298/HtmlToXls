package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user       = syscall.NewLazyDLL("user32.dll")
	kernel     = syscall.NewLazyDLL("kernel32.dll")
	gdi        = syscall.NewLazyDLL("gdi32.dll")
	dialogs    = syscall.NewLazyDLL("comdlg32.dll")
	shell      = syscall.NewLazyDLL("shell32.dll")
	ole        = syscall.NewLazyDLL("ole32.dll")
	adv        = syscall.NewLazyDLL("advapi32.dll")
	dwm        = syscall.NewLazyDLL("dwmapi.dll")
	post       = user.NewProc("PostMessageW")
	procedures = map[string]*syscall.LazyProc{}
)

// All calls through win are on the window thread. The worker owns a
// separate PostMessageW procedure and never touches controls or this map.
//
//go:uintptrescapes
func win(d *syscall.LazyDLL, name string, args ...uintptr) uintptr {
	p := procedures[name]
	if p == nil {
		p = d.NewProc(name)
		procedures[name] = p
	}
	r, _, _ := p.Call(args...)
	return r
}
func str(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type message struct {
	Window  uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	SmallIcon                          uintptr
}
type paintData struct {
	DC              uintptr
	Erase           int32
	Bounds          rect
	Restore, Update int32
	Reserved        [32]byte
}
type drawItem struct {
	Kind, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Bounds                        rect
	Data                          uintptr
}
type openFile struct {
	Size                           uint32
	Owner, Instance                uintptr
	Filter, Custom                 *uint16
	MaxCustom, Index               uint32
	File                           *uint16
	MaxFile                        uint32
	FileTitle                      *uint16
	MaxTitle                       uint32
	Initial, Title                 *uint16
	Flags                          uint32
	Offset, Ext                    uint16
	DefaultExt                     *uint16
	Data, Hook, Template, Reserved uintptr
	Reserved2, FlagsEx             uint32
}

func pick(save bool) string {
	var f openFile
	buf := make([]uint16, 32768)
	filter := "HTML 文件 (*.html, *.htm)\x00*.html;*.htm\x00所有文件\x00*.*\x00\x00"
	action := "GetOpenFileNameW"
	f.Flags = 0x80000 | 0x800 | 8 | 0x1000
	if save {
		filter = "Excel 97-2003 工作簿 (*.xls)\x00*.xls\x00\x00"
		action = "GetSaveFileNameW"
		f.Flags &^= 0x1000
		f.DefaultExt = str("xls")
		copy(buf, syscall.StringToUTF16(app.Output))
	}
	raw := make([]uint16, 0, len(filter))
	for _, r := range filter {
		raw = append(raw, uint16(r))
	}
	f.Size = uint32(unsafe.Sizeof(f))
	f.Owner = hwnd
	f.Filter = &raw[0]
	f.Index = 1
	f.File = &buf[0]
	f.MaxFile = uint32(len(buf))
	if win(dialogs, action, uintptr(unsafe.Pointer(&f))) == 0 {
		if win(dialogs, "CommDlgExtendedError") != 0 {
			app.Fail("无法打开文件对话框，请检查路径")
			refresh()
		}
		return ""
	}
	return syscall.UTF16ToString(buf)
}
func setText(h uintptr, s string) { win(user, "SetWindowTextW", h, uintptr(unsafe.Pointer(str(s)))) }
func getText(h uintptr) string {
	n := win(user, "GetWindowTextLengthW", h) + 1
	buf := make([]uint16, n)
	win(user, "GetWindowTextW", h, uintptr(unsafe.Pointer(&buf[0])), n)
	return syscall.UTF16ToString(buf)
}
func flag(on bool) uintptr {
	if on {
		return 1
	}
	return 0
}
func child(class, label string, id, style uintptr) uintptr {
	return win(user, "CreateWindowExW", 0, uintptr(unsafe.Pointer(str(class))), uintptr(unsafe.Pointer(str(label))), 0x50010000|style, 0, 0, 10, 10, hwnd, id, instance, 0)
}
func move(h uintptr, x, y, w, hgt int) {
	win(user, "MoveWindow", h, px(x), px(y), px(w), px(hgt), 1)
}
func readMemory(dst unsafe.Pointer, src, n uintptr) {
	win(kernel, "RtlMoveMemory", uintptr(dst), src, n)
	runtime.KeepAlive(dst)
}
