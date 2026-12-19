package main

import (
	w "github.com/lxn/win"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func proc(hwnd w.HWND, msg uint32, wp, lp uintptr) uintptr {
	u := &ui
	if msg == w.WM_GETMINMAXINFO {
		// WM_GETMINMAXINFO supplies a native pointer in the LPARAM union.
		info := *(**w.MINMAXINFO)(unsafe.Pointer(&lp))
		info.PtMinTrackSize = w.POINT{X: int32(px(950, u.dpi)), Y: int32(px(674, u.dpi))}
		return 0
	}
	if u.h == 0 || u.h != hwnd {
		return w.DefWindowProc(hwnd, msg, wp, lp)
	}
	x, y := units(int(int16(lp)), u.dpi), units(int(int16(lp>>16)), u.dpi)
	switch msg {
	case w.WM_KILLFOCUS, w.WM_CANCELMODE:
		u.stopMotion()
		u.versionWheel = 0
		u.dismissList()
		return w.DefWindowProc(hwnd, msg, wp, lp)
	case w.WM_CHAR:
		if u.drop != nil {
			u.listChar(rune(wp))
			return 0
		}
		return w.DefWindowProc(hwnd, msg, wp, lp)
	case w.WM_SIZE:
		if wp != 1 /* SIZE_MINIMIZED */ {
			u.layout()
		}
	case w.WM_CTLCOLOREDIT:
		w.SetBkColor(w.HDC(wp), rgb(inputColor))
		w.SetTextColor(w.HDC(wp), rgb(ink))
		return uintptr(u.editBG)
	case w.WM_SETCURSOR:
		if w.HWND(wp) != hwnd {
			return 0 // Let the child edit control choose its own cursor.
		}
		var pt w.POINT
		if lp&0xffff == w.HTCLIENT && w.GetCursorPos(&pt) && w.ScreenToClient(hwnd, &pt) {
			setMouseCursor(u.cursorAt(units(int(pt.X), u.dpi), units(int(pt.Y), u.dpi), key(w.VK_SHIFT)))
			return 1
		}
		return w.DefWindowProc(hwnd, msg, wp, lp)
	case w.WM_APP:
		select {
		case fn := <-u.callbacks:
			fn()
		default:
		}
	case w.WM_PAINT:
		u.paint()
	case w.WM_ERASEBKGND:
		return 1
	case w.WM_TIMER:
		if wp == motionTimer {
			u.advanceMotion(time.Now())
			return 0
		}
		if wp == 1 && u.player.h != 0 {
			if u.fail(u.player.fill()) || u.player.h == 0 {
				u.stop()
			} else {
				w.InvalidateRect(hwnd, nil, false)
			}
		}
	case w.WM_LBUTTONDOWN, w.WM_LBUTTONUP, w.WM_MOUSEMOVE, w.WM_LBUTTONDBLCLK, w.WM_RBUTTONDOWN:
		if msg == w.WM_LBUTTONDOWN || msg == w.WM_LBUTTONDBLCLK || msg == w.WM_RBUTTONDOWN {
			u.stopMotion()
			u.versionWheel = 0
		}
		if u.drop != nil && u.listMouse(msg, x, y) {
			return 0
		}
		if !u.controls(msg, x, y) {
			u.mouse(msg, x, y)
			// While captured Windows does not send WM_SETCURSOR.
			if (msg == w.WM_LBUTTONDOWN || msg == w.WM_LBUTTONDBLCLK) && u.drag.kind != "" {
				setMouseCursor(u.cursorAt(x, y, key(w.VK_SHIFT)))
			}
		}
	case w.WM_CAPTURECHANGED:
		if d := u.drop; d != nil {
			d.down = -1
			d.dragOffset = -1
		}
		u.slider = hit{}
		u.pressed = ""
		if u.drag.kind != "" && u.p != nil {
			u.drag = drag{}
			u.p.restore(u.p.history.Position)
			u.invalidate()
		}
	case w.WM_MOUSEWHEEL, horizontalWheel:
		pt := w.POINT{X: int32(int16(lp)), Y: int32(int16(lp >> 16))}
		w.ScreenToClient(hwnd, &pt)
		delta := int(int16(wp >> 16))
		if delta == 0 {
			return 0
		}
		if d := u.drop; d != nil {
			if msg == horizontalWheel {
				return 0
			}
			d.wheel += delta
			steps := d.wheel / wheelUnit
			d.wheel %= wheelUnit
			if steps == 0 {
				return 0
			}
			d.scroll(d.first - 3*steps)
			d.focus = max(d.first, min(d.focus, d.first+d.rows-1))
			u.invalidate()
			return 0
		}
		u.wheel(units(int(pt.X), u.dpi), units(int(pt.Y), u.dpi), delta, msg == horizontalWheel)
	case w.WM_DROPFILES:
		var path [32768]uint16
		w.DragQueryFile(w.HDROP(wp), 0, &path[0], uint(len(path)))
		syscall.NewLazyDLL("shell32.dll").NewProc("DragFinish").Call(wp)
		u.load(syscall.UTF16ToString(path[:]))
	case w.WM_CLOSE:
		u.close()
	case w.WM_DESTROY:
		u.surface.close()
		w.PostQuitMessage(0)
	default:
		return w.DefWindowProc(hwnd, msg, wp, lp)
	}
	return 0
}

func setMouseCursor(id uintptr) {
	w.SetCursor(w.LoadCursor(0, w.MAKEINTRESOURCE(id)))
}

func (u *window) cursorAt(x, y int, shift bool) uintptr {
	kind := u.drag.kind
	if kind == "" {
		if d := u.drop; d != nil {
			if d.row(x, y) >= 0 {
				return w.IDC_HAND
			}
			return w.IDC_ARROW
		}
		if u.slider.key != "" || u.pressed != "" || u.at(x, y).key != "" {
			return w.IDC_HAND
		}
		kind = u.trackTarget(x, y).kind
		if kind == "resize" && shift {
			return w.IDC_ARROW // Shift-click extends the selection instead.
		}
	}
	switch kind {
	case "left", "right", "marker", "resize":
		return w.IDC_SIZEWE
	case "move":
		return w.IDC_SIZEALL
	default:
		return w.IDC_ARROW
	}
}

func (u *window) controls(msg uint32, x, y int) bool {
	h := u.at(x, y)
	if u.drag.kind != "" {
		return false
	}
	switch msg {
	case w.WM_MOUSEMOVE:
		if u.slider.key != "" {
			u.slide(x)
			return true
		}
		if h.key != u.hover {
			u.hover = h.key
			u.invalidate()
		}
	case w.WM_LBUTTONDOWN, w.WM_LBUTTONDBLCLK:
		u.finishEdit(true)
		w.SetFocus(u.h)
		if h.key == "" {
			return false
		}
		if u.cancel == nil && strings.HasPrefix(h.key, "slide:") {
			u.slider = h
			w.SetCapture(u.h)
			u.slide(x)
			return true
		}
		if msg == w.WM_LBUTTONDBLCLK {
			u.click(h, true)
			return true
		}
		u.pressed = h.key
		w.SetCapture(u.h)
		u.invalidate()
		return true
	case w.WM_LBUTTONUP:
		if u.slider.key != "" {
			u.slide(x)
			u.slider = hit{}
			w.ReleaseCapture()
			return true
		}
		if u.pressed != "" {
			k := u.pressed
			u.pressed = ""
			w.ReleaseCapture()
			if k == h.key {
				u.click(h, false)
			}
			u.invalidate()
			return true
		}
	}
	return h.key != ""
}
