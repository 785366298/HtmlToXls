package main

import (
	"unsafe"
)

type colors struct{ background, surface, text, muted, border, primary, pressed, tint, dash, disabled, bad uintptr }

var pal colors
var editBrush, normal, medium, large, small uintptr

func rgb(hex uintptr) uintptr { return hex>>16 | hex&0xff00 | (hex&255)<<16 }
func px(v int) uintptr        { return uintptr((v*dpi + 48) / 96) }
func loadTheme() {
	var value uint32 = 1
	size := uint32(4)
	win(adv, "RegGetValueW", ^uintptr(0x7ffffffe), uintptr(unsafe.Pointer(str("Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize"))), uintptr(unsafe.Pointer(str("AppsUseLightTheme"))), 16, 0, uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&size)))
	dark := value == 0
	if dark {
		pal = colors{rgb(0x131a27), rgb(0x1e293b), rgb(0xf1f5f9), rgb(0xb2bfd0), rgb(0x40526a), rgb(0x2456aa), rgb(0x163e83), rgb(0x1a3355), rgb(0x90b9ff), rgb(0x34445c), rgb(0xff998f)}
	} else {
		pal = colors{rgb(0xf5f7fb), rgb(0xffffff), rgb(0x152b48), rgb(0x52657c), rgb(0xd0dae7), rgb(0x153f88), rgb(0x0c2c61), rgb(0xe7f1ff), rgb(0x3768af), rgb(0xa7b9d2), rgb(0xba3226)}
	}
	if editBrush != 0 {
		win(gdi, "DeleteObject", editBrush)
	}
	editBrush = win(gdi, "CreateSolidBrush", pal.surface)
	mode := uint32(flag(dark))
	if p := dwm.NewProc("DwmSetWindowAttribute"); p.Find() == nil {
		win(dwm, "DwmSetWindowAttribute", hwnd, 20, uintptr(unsafe.Pointer(&mode)), 4)
	}
}
func font(size, weight int) uintptr {
	return win(gdi, "CreateFontW", uintptr(-int(px(size))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(str("Microsoft YaHei UI"))))
}
func fonts() {
	old := []uintptr{normal, medium, large, small}
	normal = font(15, 400)
	medium = font(15, 600)
	large = font(20, 600)
	small = font(13, 400)
	for _, h := range []uintptr{inEdit, outEdit} {
		win(user, "SendMessageW", h, 0x30, normal, 1)
	}
	for _, h := range old {
		if h != 0 {
			win(gdi, "DeleteObject", h)
		}
	}
}
func layout() {
	var r rect
	win(user, "GetClientRect", hwnd, uintptr(unsafe.Pointer(&r)))
	width, height = (int(r.Right)*96+dpi/2)/dpi, (int(r.Bottom)*96+dpi/2)/dpi
	y := height - 254
	move(inEdit, 108, y+9, width-283, 23)
	move(openButton, width-148, y, 124, 40)
	move(outEdit, 108, y+61, width-283, 23)
	move(saveButton, width-148, y+52, 124, 40)
	move(startButton, 24, y+110, width-48, 46)
	win(user, "InvalidateRect", hwnd, 0, 0)
}
func bounds(x, y, w, h int) rect {
	return rect{int32(px(x)), int32(px(y)), int32(px(x + w)), int32(px(y + h))}
}
func selectObj(dc, obj uintptr) uintptr { return win(gdi, "SelectObject", dc, obj) }
func fill(dc uintptr, r rect, color uintptr) {
	brush := win(gdi, "CreateSolidBrush", color)
	win(user, "FillRect", dc, uintptr(unsafe.Pointer(&r)), brush)
	win(gdi, "DeleteObject", brush)
}
func rounded(dc uintptr, r rect, corner int, color, edge uintptr, dashed bool) {
	brush := win(gdi, "CreateSolidBrush", color)
	pen := win(gdi, "CreatePen", flag(dashed), 1, edge)
	oldPen := selectObj(dc, pen)
	oldBrush := selectObj(dc, brush)
	win(gdi, "SetBkMode", dc, 1)
	win(gdi, "RoundRect", dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), px(corner*2), px(corner*2))
	selectObj(dc, oldBrush)
	selectObj(dc, oldPen)
	win(gdi, "DeleteObject", brush)
	win(gdi, "DeleteObject", pen)
}
func text(dc uintptr, r rect, s string, f, color uintptr, center bool) {
	old := selectObj(dc, f)
	win(gdi, "SetTextColor", dc, color)
	win(gdi, "SetBkMode", dc, 1)
	win(user, "DrawTextW", dc, uintptr(unsafe.Pointer(str(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x8824|flag(center))
	selectObj(dc, old)
}
func button(item drawItem) {
	r, dc := item.Bounds, item.DC
	fill(dc, r, pal.background)
	color, bg, edge := pal.text, pal.surface, pal.border
	label := "选择文件…"
	if item.ID == saveID {
		label = "另存为…"
	}
	if item.ID == startID {
		label = "开始转换"
		if app.Busy {
			label = "正在转换…"
		}
		bg = pal.primary
		color = 0xffffff
		if item.State&1 != 0 {
			bg = pal.pressed
		}
		if item.State&4 != 0 {
			bg = pal.disabled
		}
		edge = bg
	} else if item.State&1 != 0 {
		bg = pal.tint
	} else if item.State&4 != 0 {
		color = pal.muted
	}
	rounded(dc, r, 9, bg, edge, false)
	text(dc, r, label, medium, color, true)
	if item.State&16 != 0 && item.State&0x200 == 0 {
		pad := int32(px(5))
		r.Left += pad
		r.Top += pad
		r.Right -= pad
		r.Bottom -= pad
		win(user, "DrawFocusRect", dc, uintptr(unsafe.Pointer(&r)))
	}
}
func paint() {
	var ps paintData
	screen := win(user, "BeginPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
	defer win(user, "EndPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
	var r rect
	win(user, "GetClientRect", hwnd, uintptr(unsafe.Pointer(&r)))
	w, h := uintptr(r.Right), uintptr(r.Bottom)
	if w == 0 || h == 0 {
		return
	}
	dc := win(gdi, "CreateCompatibleDC", screen)
	bitmap := win(gdi, "CreateCompatibleBitmap", screen, w, h)
	prev := selectObj(dc, bitmap)
	fill(dc, r, pal.background)
	y := height - 254
	center := (y + 2) / 2
	bg, edge := pal.surface, pal.dash
	prompt := "拖放 HTML 文件到这里"
	if highlight {
		bg = pal.tint
		prompt = "松开以选择文件"
	}
	rounded(dc, bounds(24, 20, width-48, y-40), 15, bg, edge, true)
	icon := px(40)
	win(user, "DrawIconEx", dc, px(width/2-20), px(center-47), logo, icon, icon, 0, 0, 3)
	text(dc, bounds(24, center-3, width-48, 28), prompt, large, pal.text, true)
	text(dc, bounds(24, center+26, width-48, 21), "支持 .html 和 .htm　·　每次转换一个文件", small, pal.muted, true)
	for i, label := range []string{"输入文件", "输出位置"} {
		top := y + i*52
		text(dc, bounds(24, top, 68, 40), label, normal, pal.text, false)
		border := pal.border
		if win(user, "GetFocus") == []uintptr{inEdit, outEdit}[i] {
			border = pal.dash
		}
		rounded(dc, bounds(96, top, width-256, 40), 8, pal.surface, border, false)
	}
	fill(dc, bounds(0, height-78, width, 78), pal.surface)
	fill(dc, bounds(0, height-78, width, 1), pal.border)
	color := pal.dash
	if app.Failed {
		color = pal.bad
	}
	rounded(dc, bounds(25, height-55, 9, 9), 5, color, color, false)
	text(dc, bounds(44, height-64, width-62, 26), app.Line1, medium, pal.text, false)
	text(dc, bounds(44, height-38, width-62, 24), app.Line2, small, pal.muted, false)
	win(gdi, "BitBlt", screen, 0, 0, w, h, dc, 0, 0, 0x00cc0020)
	selectObj(dc, prev)
	win(gdi, "DeleteObject", bitmap)
	win(gdi, "DeleteDC", dc)
}
