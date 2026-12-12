package main

import (
	"fmt"
	"math"
	"slices"
	"unsafe"

	w "github.com/lxn/win"
)

func (p *Project) visible() int { return max(1, int(math.Round(float64(p.n())/p.Zoom))) }
func (p *Project) clamp()       { p.Offset = max(0, min(p.Offset, p.n()-p.visible())) }
func (u *window) x(i int) int {
	return max(-100000, min(100000, gutter+int(math.Round(float64(i-u.p.Offset)*float64(u.trackWidth())/float64(u.p.visible())))))
}
func (u *window) framesForPixels(dx int) int {
	return int(math.Round(float64(dx) * float64(u.p.visible()) / float64(u.trackWidth())))
}
func (u *window) frameOffset(x int) int { return u.framesForPixels(x - gutter) }
func (u *window) sample(x int) int {
	return max(0, min(u.p.n(), u.p.Offset+u.frameOffset(x)))
}
func (u *window) middle() int { return (trackTop + u.bottom()) / 2 }
func clock(i, sr int) string {
	ms := i * 1000 / sr
	return fmt.Sprintf("%02d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

type bar struct {
	g *Part
	y int
}

func (u *window) bars() []bar {
	var bars []bar
	badge := u.trackBadges()[0]
	for _, g := range u.p.Parts {
		if g.End < u.p.Offset || g.Start > u.p.Offset+u.p.visible() {
			continue
		}
		y := badge.y
		// Keep both drag handles accessible when an edge falls under R.
		if badge.inside(u.x(g.Start), y) || badge.inside(u.x(g.End), y) {
			y += 23
		}
		for _, b := range bars {
			if g.Start < b.g.End && b.g.Start < g.End {
				y = max(y, b.y+23)
			}
		}
		bars = append(bars, bar{g, min(y, u.middle()-22)})
	}
	return bars
}
func (u *window) barAt(x, y int) *Part {
	for _, b := range u.bars() {
		if y >= b.y && y <= b.y+21 && x >= u.x(b.g.Start)-4 && x <= u.x(b.g.End)+4 {
			return b.g
		}
	}
	return nil
}
func (u *window) menu(items []string, active int) int {
	h := w.CreatePopupMenu()
	defer w.DestroyMenu(h)
	for i, label := range items {
		info := w.MENUITEMINFO{FMask: w.MIIM_ID | w.MIIM_STRING | w.MIIM_STATE, WID: uint32(i + 1), DwTypeData: str(label)}
		info.CbSize = uint32(unsafe.Sizeof(info))
		if active == i {
			info.FState = w.MFS_CHECKED
		}
		w.InsertMenuItem(h, uint32(i), true, &info)
	}
	var pt w.POINT
	w.GetCursorPos(&pt)
	return int(w.TrackPopupMenu(h, w.TPM_RETURNCMD, pt.X, pt.Y, 0, u.h, nil)) - 1
}
func (u *window) partMenu(g *Part) {
	labels := []string{}
	for i, f := range g.Files {
		label := fmt.Sprintf("%d  ", i+1)
		switch f {
		case base:
			label = tr("Base", "Основа", "原始")
		case silent:
			label += tr("Silence", "Тишина", "静音")
		default:
			if v := g.Versions[i]; v != nil {
				label += fmt.Sprintf("%s   %s   %+d   I %.2f   P %.2f   %s", v.Model, v.Method, v.Pitch, v.Rate, v.Protect, v.Mode)
			}
		}
		labels = append(labels, label)
	}
	i := u.menu(append(labels, tr("Delete version", "Удалить версию", "删除版本"), tr("Keep this version", "Оставить эту версию", "仅保留此版本"), tr("Remove part", "Удалить фрагмент", "删除片段"), tr("Flatten all", "Свести всё", "全部合并")), g.Active)
	if i < 0 {
		return
	}
	switch i - len(labels) {
	case 0:
		u.p.deleteVersion(g)
	case 1:
		if g.Files[g.Active] == base {
			u.p.remove(g)
		} else {
			g.Files = []string{g.Files[g.Active]}
			g.Versions = []*Version{g.Versions[g.Active]}
			g.HasBase = false
			g.Active = 0
		}
	case 2:
		u.p.remove(g)
	case 3:
		u.action("flat")
		return
	default:
		u.version(g, i, true)
		return
	}
	u.fail(u.p.commit(true))
	u.invalidate()
}

type drag struct {
	kind               string
	part               *Part
	start, end, index  int
	anchorX, threshold int
}

func (u *window) beginHandleDrag(x int, d drag) {
	d.anchorX = x
	// At overview scale even a one-pixel tremor can mean seconds of audio.
	// Keep single-sample edits possible when zoomed in.
	if u.p.visible() > u.trackWidth() {
		width := units(int(w.GetSystemMetrics(w.SM_CXDRAG)), max(96, u.dpi))
		d.threshold = (width + 1) / 2
	}
	u.drag = d
	w.SetCapture(u.h)
}

func (u *window) handleFrame(x int) int {
	d := &u.drag
	origin := d.start
	if d.kind == "right" {
		origin = d.end
	}
	dx := x - d.anchorX
	if abs(dx) < d.threshold {
		return origin
	}
	d.threshold = 0
	// Round only the displacement. A click or a return to the press point
	// must bypass snapping and preserve the original frame exactly.
	delta := u.framesForPixels(dx)
	if delta == 0 {
		return origin
	}
	return max(0, min(u.p.n(), u.snap(origin+delta, d.part, d.kind != "marker")))
}

func abs(n int) int { return max(n, -n) }
func (u *window) snap(pos int, g *Part, markers bool) int {
	p := u.p
	dist := 9
	best := pos
	check := func(i int) {
		if d := abs(u.x(pos) - u.x(i)); d < dist {
			best = i
			dist = d
		}
	}
	if markers {
		for _, m := range p.Markers {
			check(m)
		}
	}
	if p.A != nil && p.B != nil {
		check(*p.A)
		check(*p.B)
	}
	for _, q := range p.Parts {
		if q != g {
			check(q.Start)
			check(q.End)
		}
	}
	return best
}
func (u *window) mouse(msg uint32, x, y int) {
	p := u.p
	if u.batchPage || p == nil || u.cancel != nil {
		return
	}
	d := &u.drag
	if msg == w.WM_MOUSEMOVE || msg == w.WM_LBUTTONUP {
		if d.kind == "" {
			return
		}
		g := d.part
		switch d.kind {
		case "select":
			pos := u.sample(x)
			p.B = &pos
		case "marker":
			p.Markers[d.index] = u.handleFrame(x)
		case "left":
			g.Start = min(d.end-1, u.handleFrame(x))
		case "right":
			g.End = max(d.start+1, u.handleFrame(x))
		case "move":
			left := min(p.n()-g.size(), u.handleFrame(x))
			g.move(left - g.Start)
		}
		if msg == w.WM_LBUTTONUP {
			finished := *d
			*d = drag{}
			w.ReleaseCapture()
			if finished.kind == "marker" {
				if p.Markers[finished.index] != finished.start {
					slices.Sort(p.Markers)
					p.Markers = slices.Compact(p.Markers)
					u.fail(p.commit(false))
				}
			} else if g != nil {
				if g.Start != finished.start || g.End != finished.end {
					u.fail(p.commit(true))
				}
			} else {
				l, r := p.selection()
				if r-l <= 1 {
					p.A = nil
					p.B = nil
				}
			}
		}
		u.invalidate()
		return
	}
	if x < gutter || x > u.width-14 || y < top || y >= u.bottom() {
		return
	}
	u.stop()
	w.SetFocus(u.h)
	pos := u.sample(x)
	g := u.barAt(x, y)
	if y < u.middle() {
		p.Track = "result"
	} else {
		p.Track = "source"
	}
	if y >= u.middle() && y <= u.middle()+22 {
		for i, m := range p.Markers {
			if abs(u.x(m)-x) < 7 {
				if msg == w.WM_RBUTTONDOWN {
					switch u.menu([]string{tr("Remove marker", "Убрать метку", "删除标记"), tr("Clear markers", "Убрать все метки", "清除标记")}, -1) {
					case 0:
						p.Markers = slices.Delete(p.Markers, i, i+1)
					case 1:
						p.Markers = []int{}
					default:
						return
					}
					u.fail(p.commit(false))
				} else {
					u.beginHandleDrag(x, drag{kind: "marker", index: i, start: m})
				}
				return
			}
		}
	}
	if msg == w.WM_RBUTTONDOWN {
		if g != nil {
			u.partMenu(g)
		} else {
			u.playFrom(pos, pos, p.n())
		}
		return
	}
	if msg == w.WM_LBUTTONDBLCLK {
		l, r := 0, p.n()
		if p.Track == "result" {
			if g == nil {
				g = p.at(pos)
			}
			if g != nil {
				l, r = g.Start, g.End
			}
		} else {
			for _, m := range p.Markers {
				if m <= pos {
					l = max(m, l)
				} else {
					r = min(m, r)
				}
			}
		}
		p.A = &l
		p.B = &r
		return
	}
	if g != nil {
		kind := "move"
		if abs(x-u.x(g.Start)) <= 6 {
			kind = "left"
		} else if abs(x-u.x(g.End)) <= 6 {
			kind = "right"
		}
		u.beginHandleDrag(x, drag{kind: kind, part: g, start: g.Start, end: g.End})
	} else {
		anchor := pos
		if key(w.VK_SHIFT) {
			anchor = p.Cursor
			if l, r := p.selection(); l < r {
				anchor = l
				if abs(pos-l) < abs(pos-r) {
					anchor = r
				}
			}
		} else {
			p.Cursor = pos
		}
		p.A = &anchor
		p.B = &pos
		*d = drag{kind: "select"}
		w.SetCapture(u.h)
	}
}
