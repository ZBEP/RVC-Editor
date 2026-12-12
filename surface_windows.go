package main

import (
	w "github.com/lxn/win"
	"math"
	"unicode/utf16"
	"unsafe"
)

const (
	bg         = 0x101217
	panel      = 0x191c23
	control    = 0x252a34
	edge       = 0x303542
	inputColor = 0x11141b
	ink        = 0xf0f2f7
	muted      = 0x9ca6ba
	accent     = 0x62e3c3
	bright     = 0x91f5da
	mintDark   = 0x193b37
	coral      = 0xff786b
	blue       = 0x67b7ff
	gutter     = 14
)
const (
	body = iota
	bold
	small
	mono
	icons
	heading
	title
	largeIcon
	numFonts
)

func rgb(c int) w.COLORREF { return w.COLORREF((c&255)<<16 | c&0xff00 | (c>>16)&255) }
func px(i, dpi int) int    { return (i*dpi + 48) / 96 }
func units(i, dpi int) int { return (i*96 + dpi/2) / dpi }

type textRun struct {
	x, y, width, height int
	value               string
	color, font         int
	center              bool
}
type surface struct {
	dc                 w.HDC
	bitmap             w.HBITMAP
	old                w.HGDIOBJ
	width, height, dpi int
	dirty, tracksDirty bool
	pixels             []uint32
	fonts              [numFonts]w.HFONT
	labels             []textRun
}

func (s *surface) initFonts(dpi int) {
	s.dpi = dpi
	for i, size := range []int{14, 14, 12, 14, 16, 16, 20, 23} {
		face := "Segoe UI"
		if i == icons || i == largeIcon {
			face = "Segoe Fluent Icons"
		} else if i == mono {
			face = "Consolas"
		}
		lf := w.LOGFONT{LfHeight: -int32(px(size, dpi)), LfWeight: 400, LfQuality: 5}
		if i == bold || i == heading || i == title {
			lf.LfWeight = 600
		}
		copy(lf.LfFaceName[:], utf16.Encode([]rune(face)))
		s.fonts[i] = w.CreateFontIndirect(&lf)
	}
}
func (s *surface) dispose() {
	if s.dc != 0 {
		w.SelectObject(s.dc, s.old)
		w.DeleteObject(w.HGDIOBJ(s.bitmap))
		w.DeleteDC(s.dc)
		s.dc = 0
		s.pixels = nil
	}
}
func (s *surface) close() {
	s.dispose()
	for _, font := range s.fonts {
		w.DeleteObject(w.HGDIOBJ(font))
	}
}
func (s *surface) resize(width, height int) {
	if width == s.width && height == s.height {
		return
	}
	s.dispose()
	s.width = width
	s.height = height
	s.dirty = true
	s.dc = w.CreateCompatibleDC(0)
	info := w.BITMAPINFOHEADER{BiWidth: int32(width), BiHeight: -int32(height), BiPlanes: 1, BiBitCount: 32}
	info.BiSize = uint32(unsafe.Sizeof(info))
	var ptr unsafe.Pointer
	s.bitmap = w.CreateDIBSection(s.dc, &info, 0, &ptr, 0, 0)
	if ptr == nil {
		panic("CreateDIBSection")
	}
	s.old = w.SelectObject(s.dc, w.HGDIOBJ(s.bitmap))
	s.pixels = unsafe.Slice((*uint32)(ptr), width*height)
	w.SetBkMode(s.dc, w.TRANSPARENT)
}
func (s *surface) px(i int) int               { return px(i, s.dpi) }
func (s *surface) fill(x, y, r, b, color int) { s.box(x, y, r-x, b-y, 0, color) }

// Draw the client area in one top-down DIB, then let GDI rasterize the labels.
func (s *surface) box(x, y, width, height, radius, color int) {
	if width <= 0 || height <= 0 {
		return
	}
	l, r, t, b := s.px(x), s.px(x+width), s.px(y), s.px(y+height)
	rad := min(s.px(radius), (r-l)/2, (b-t)/2)
	for j := max(0, t); j < min(s.height, b); j++ {
		row := s.pixels[j*s.width : (j+1)*s.width]
		d := rad - min(j-t, b-1-j)
		off := 0
		if d > 0 {
			v := float64(d) - .5
			f := float64(rad) - math.Sqrt(float64(rad*rad)-v*v)
			off = int(f) + 1
			for _, i := range []int{l + off - 1, r - off} {
				if i >= 0 && i < len(row) {
					row[i] = mix(row[i], uint32(color), int(256*(float64(off)-f)))
				}
			}
		}
		start, end := max(0, l+off), min(len(row), r-off)
		if start >= end {
			continue
		}
		line := row[start:end]
		for i := range line {
			line[i] = uint32(color)
		}
	}
}
func mix(a, b uint32, t int) uint32 {
	x, y := uint32(256-t), uint32(t)
	return (((a&0xff00ff)*x+(b&0xff00ff)*y)>>8)&0xff00ff | (((a&0xff00)*x+(b&0xff00)*y)>>8)&0xff00
}
func (s *surface) text(x, y, width, height int, v string, color, font int, center bool) {
	if width > 3 && v != "" {
		s.labels = append(s.labels, textRun{x, y, width, height, v, color, font, center})
	}
}
func (s *surface) textWidth(v string, font int) int {
	var r w.RECT
	w.SelectObject(s.dc, w.HGDIOBJ(s.fonts[font]))
	w.DrawTextEx(s.dc, str(v), -1, &r, w.DT_SINGLELINE|w.DT_CALCRECT|w.DT_NOPREFIX, nil)
	return (int(r.Right)*96 + s.dpi - 1) / s.dpi
}
func (s *surface) flush() {
	for _, a := range s.labels {
		r := rect(s.px(a.x), s.px(a.y), s.px(a.x+a.width), s.px(a.y+a.height))
		flags := uint32(w.DT_SINGLELINE | w.DT_VCENTER | w.DT_END_ELLIPSIS | w.DT_NOPREFIX)
		if a.center {
			flags |= w.DT_CENTER
		}
		w.SelectObject(s.dc, w.HGDIOBJ(s.fonts[a.font]))
		w.SetTextColor(s.dc, rgb(a.color))
		w.DrawTextEx(s.dc, str(a.value), -1, &r, flags, nil)
	}
	s.labels = s.labels[:0]
	w.GdiFlush()
	s.dirty, s.tracksDirty = false, false
}

// Panning leaves the toolbars, controls and status text unchanged.
func (u *window) invalidateTracks() {
	s := &u.surface
	s.tracksDirty = true
	if u.h != 0 {
		r := rect(0, s.px(top-1), s.width, s.px(u.bottom()+1))
		w.InvalidateRect(u.h, &r, false)
	}
}

func (u *window) redraw() {
	s := &u.surface
	if s.dirty {
		u.draw()
	} else if s.tracksDirty {
		s.fill(0, top-1, u.width+1, u.bottom()+1, bg)
		u.drawTrackPanel()
	} else {
		return
	}
	s.flush()
}

func (u *window) paint() {
	var ps w.PAINTSTRUCT
	dc := w.BeginPaint(u.h, &ps)
	defer w.EndPaint(u.h, &ps)
	if u.width <= 0 || u.height <= 0 {
		return
	}
	var bounds w.RECT
	w.GetClientRect(u.h, &bounds)
	if bounds.Right == 0 || bounds.Bottom == 0 {
		return
	}
	s := &u.surface
	s.resize(int(bounds.Right), int(bounds.Bottom))
	u.redraw()
	playhead := -1
	if u.player.h != 0 && !u.batchPage && u.p != nil && u.drop == nil {
		playhead = u.player.position()
		y := u.bottom() + 10
		s.fill(57, y, 263, y+30, bg)
		s.text(57, y, 206, 30, clock(playhead, u.p.rate())+"  /  "+clock(u.p.n(), u.p.rate()), ink, mono, false)
		s.flush()
	}
	r := ps.RcPaint
	w.BitBlt(dc, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, s.dc, r.Left, r.Top, w.SRCCOPY)
	if playhead >= 0 {
		x := u.x(playhead)
		if x < gutter || x > u.width-14 {
			return
		}
		// The moving playhead is drawn after the cached track surface.
		for _, h := range u.trackBadges() {
			if x >= h.x && x < h.x+h.width {
				r := rect(s.px(h.x), s.px(h.y), s.px(h.x+h.width), s.px(h.y+h.height))
				w.ExcludeClipRect(dc, r.Left, r.Top, r.Right, r.Bottom)
			}
		}
		pen := w.ExtCreatePen(0, 1, &w.LOGBRUSH{LbColor: rgb(accent)}, 0, nil)
		old := w.SelectObject(dc, w.HGDIOBJ(pen))
		w.MoveToEx(dc, s.px(x), s.px(top), nil)
		w.LineTo(dc, int32(s.px(x)), int32(s.px(u.bottom())))
		w.SelectObject(dc, old)
		w.DeleteObject(w.HGDIOBJ(pen))
	}
}
