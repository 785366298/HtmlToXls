package main

import (
	"htmltoxls/core"
	"htmltoxls/internal/args"
	"htmltoxls/internal/ui"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	title   = "HtmlToXls v2.0.14"
	inputID = 101 + iota
	outputID
	openID
	saveID
	startID
	updateMessage = 0x8001
)

var (
	hwnd, instance, logo, inEdit, outEdit, openButton, saveButton, startButton uintptr
	app                                                                        ui.State
	dpi                                                                        = 96
	width, height                                                              = 720, 420
	highlight                                                                  bool
)

type update struct {
	job       uintptr
	phase     string
	report    core.Report
	err       error
	confirm   chan bool
	cancelled *ui.State
}

var events = make(chan update, 8)

func refresh() {
	win(user, "EnableWindow", startButton, flag(app.CanStart()))
	for _, h := range []uintptr{openButton, saveButton, outEdit} {
		win(user, "EnableWindow", h, flag(!app.Busy))
	}
	win(user, "InvalidateRect", hwnd, 0, 0)
}
func choose(path string) {
	if path == "" || app.Busy {
		return
	}
	app.Select(path)
	setText(inEdit, app.Input)
	setText(outEdit, app.Output)
	refresh()
}
func begin() {
	previous := app
	if !app.Start() {
		refresh()
		return
	}
	app.Line1 = "正在检查输出文件…"
	refresh()
	if win(user, "SetTimer", hwnd, 1, 150, 0) == 0 {
		app.Finish(app.Job, core.Report{}, os.ErrInvalid)
		refresh()
		return
	}
	go func(h, id uintptr) {
		send := func(u update) { events <- u; post.Call(h, updateMessage, id, 0) }
		// Reading the old workbook may be slow. Keep the same snapshot
		// across the prompt, but only show the dialog on the UI thread.
		target, err := core.PrepareOutput(previous.Output)
		if err != nil {
			send(update{job: id, err: err})
			return
		}
		if target.Exists() {
			reply := make(chan bool, 1)
			send(update{job: id, confirm: reply})
			if !<-reply {
				target.Close()
				send(update{job: id, cancelled: &previous})
				return
			}
		}
		report, err := target.Convert(previous.Input, target.Exists(), func(phase string) { send(update{job: id, phase: phase}) })
		target.Close()
		send(update{job: id, report: report, err: err})
	}(hwnd, app.Job)
}
func poll() {
	for {
		select {
		case ev := <-events:
			current := app.Busy && app.Job == ev.job
			if ev.confirm != nil {
				ev.confirm <- current && win(user, "MessageBoxW", hwnd, uintptr(unsafe.Pointer(str("输出文件已存在，确定覆盖？\n"+app.Output))), uintptr(unsafe.Pointer(str(title))), 0x134) == 6
			} else if current {
				if ev.phase != "" {
					app.Line1 = ev.phase
				} else {
					if ev.cancelled != nil {
						app.Cancel(ev.job, *ev.cancelled)
					} else {
						app.Finish(ev.job, ev.report, ev.err)
					}
					win(user, "KillTimer", hwnd, 1)
				}
				refresh()
			}
		default:
			return
		}
	}
}
func proc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 1: // WM_CREATE
		hwnd = h
		app.Reset()
		inEdit = child("EDIT", "", inputID, 0x880)
		openButton = child("BUTTON", "选择文件…", openID, 11)
		outEdit = child("EDIT", "", outputID, 0x80)
		saveButton = child("BUTTON", "另存为…", saveID, 11)
		startButton = child("BUTTON", "开始转换", startID, 11)
		for _, v := range []uintptr{inEdit, outEdit, openButton, saveButton, startButton} {
			if v == 0 {
				return ^uintptr(0)
			}
		}
		win(user, "SendMessageW", outEdit, 0xc5, 32767, 0)
		if p := user.NewProc("GetDpiForWindow"); p.Find() == nil {
			dpi = int(win(user, "GetDpiForWindow", h))
		}
		loadTheme()
		fonts()
		layout()
		refresh()
	case 5: // WM_SIZE
		if w != 1 && hwnd != 0 {
			layout()
		}
	case 0x24:
		var m [5]point
		readMemory(unsafe.Pointer(&m), l, unsafe.Sizeof(m))
		m[3] = point{int32(px(610)), int32(px(432))}
		win(kernel, "RtlMoveMemory", l, uintptr(unsafe.Pointer(&m)), unsafe.Sizeof(m))
	case 0x2e0:
		dpi = int(w & 65535)
		var r rect
		readMemory(unsafe.Pointer(&r), l, unsafe.Sizeof(r))
		win(user, "SetWindowPos", h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
		fonts()
		layout()
	case 0x1a, 0x31a:
		if hwnd != 0 {
			loadTheme()
			refresh()
		}
	case 0x111:
		switch w & 65535 {
		case openID:
			if !app.Busy {
				choose(pick(false))
			}
		case saveID:
			if !app.Busy {
				if path := pick(true); path != "" {
					setText(outEdit, path)
				}
			}
		case startID:
			begin()
		case inputID:
			if w>>16 == 0x100 || w>>16 == 0x200 {
				win(user, "InvalidateRect", hwnd, 0, 0)
			}
		case outputID:
			if w>>16 == 0x100 || w>>16 == 0x200 {
				win(user, "InvalidateRect", hwnd, 0, 0)
			}
			if w>>16 == 0x300 && !app.Busy {
				app.Edit(getText(outEdit))
				refresh()
			}
		}
	case 0x113, updateMessage:
		poll()
	case 0x138, 0x133: // read-only EDIT receives WM_CTLCOLORSTATIC
		win(gdi, "SetTextColor", w, pal.text)
		win(gdi, "SetBkColor", w, pal.surface)
		return editBrush
	case 0x2b:
		var item drawItem
		readMemory(unsafe.Pointer(&item), l, unsafe.Sizeof(item))
		button(item)
		return 1
	case 0x14:
		return 1
	case 0x0f:
		paint()
	case 0x233:
		receiveDrop(w)
		win(shell, "DragFinish", w)
	case 0x10:
		if !app.Busy {
			win(user, "DestroyWindow", h)
		}
	case 2:
		stopDrop()
		win(user, "PostQuitMessage", 0)
	default:
		return win(user, "DefWindowProcW", h, msg, w, l)
	}
	return 0
}
func main() {
	if len(os.Args) > 1 {
		code, msg := args.Run(os.Args[1:], false)
		if code == 0 {
			os.Stdout.WriteString(msg + "\n")
		} else {
			os.Stderr.WriteString(msg + "\n")
		}
		os.Exit(code)
	}
	runtime.LockOSThread()
	instance = win(kernel, "GetModuleHandleW", 0)
	if p := user.NewProc("GetDpiForSystem"); p.Find() == nil {
		dpi = int(win(user, "GetDpiForSystem"))
	}
	class := str("HtmlToXls.Main")
	wc := wndClass{Proc: syscall.NewCallback(proc), Style: 3, Instance: instance, Class: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Cursor = win(user, "LoadCursorW", 0, 32512)
	wc.Icon = win(user, "LoadImageW", instance, 1, 1, px(32), px(32), 0)
	logo = win(user, "LoadImageW", instance, 1, 1, 128, 128, 0)
	wc.SmallIcon = win(user, "LoadImageW", instance, 1, 1, px(16), px(16), 0)
	if win(user, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		os.Exit(1)
	}
	const style = 0x02cf0000
	r := rect{Right: int32(px(720)), Bottom: int32(px(420))}
	if p := user.NewProc("AdjustWindowRectExForDpi"); p.Find() == nil {
		win(user, "AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&r)), style, 0, 0, uintptr(dpi))
	} else {
		win(user, "AdjustWindowRectEx", uintptr(unsafe.Pointer(&r)), style, 0, 0)
	}
	h := win(user, "CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(str(title))), style, 0x80000000, 0x80000000, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0, 0, instance, 0)
	if h == 0 {
		os.Exit(1)
	}
	startDrop()
	win(user, "ShowWindow", h, 5)
	win(user, "UpdateWindow", h)
	var m message
	for {
		status := int32(win(user, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0))
		if status < 0 {
			os.Exit(1)
		}
		if status == 0 {
			break
		}
		if m.Message == 0x100 && m.W == 13 {
			if m.Window == openButton || m.Window == saveButton {
				win(user, "SendMessageW", m.Window, 0xf5, 0, 0)
			} else {
				begin()
			}
			continue
		}
		if win(user, "IsDialogMessageW", h, uintptr(unsafe.Pointer(&m))) == 0 {
			win(user, "TranslateMessage", uintptr(unsafe.Pointer(&m)))
			win(user, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		}
	}
	if oleReady {
		win(ole, "OleUninitialize")
	}
}
