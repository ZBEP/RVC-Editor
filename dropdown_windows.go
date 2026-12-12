package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	w "github.com/lxn/win"
)

const rowHeight = 31

// An anchored list shares the window's DPI, type and colour palette.
// Selection stays provisional until a click or Enter confirms it.
type dropdown struct {
	wheel                        int
	anchor, box                  hit
	items                        []string
	selected, focus, first, rows int
	down, dragOffset             int
	prefix                       string
	typed                        time.Time
}

func (u *window) openField(key string) {
	for _, h := range u.hits {
		if h.key == key {
			u.openList(h)
			return
		}
	}
}
func (u *window) openList(h hit) {
	u.stopMotion()
	if u.cancel != nil && h.key != "device" {
		return
	}
	u.finishEdit(true)
	d := &dropdown{anchor: h, down: -1, dragOffset: -1}
	width := h.width
	switch h.key {
	case "device":
		d.selected = u.refreshDevices()
		counts := map[string]int{}
		for _, device := range u.devices {
			counts[device.Name]++
		}
		for _, device := range u.devices {
			name := device.Name
			if counts[name] > 1 {
				name += fmt.Sprintf("  ·  #%d", device.Number)
			}
			d.items = append(d.items, name)
		}
		width = max(width, 360)
	case "model":
		d.items = u.names
		d.selected = slices.Index(d.items, u.s.Model)
	case "index":
		d.items = append([]string{tr("No index", "Без индекса", "无索引")}, u.indices...)
		if u.s.Index != "" {
			d.selected = slices.Index(u.indices, u.s.Index) + 1
		}
	case "method":
		d.items = methods
		d.selected = slices.Index(methods, u.s.Method)
		width = max(width, 205)
	case "hz":
		d.items = []string{"0", "16000", "22050", "32000", "44100", "48000", "88200", "96000"}
		d.selected = slices.Index(d.items, u.values["hz"])
		width = 128
		h.x -= 93
		h.width = 128
		d.anchor = h
	default:
		return
	}
	if len(d.items) == 0 {
		u.status(tr("No models found", "Модели не найдены", "未找到模型"))
		return
	}
	below, above := u.height-h.y-h.height-14, h.y-14
	d.rows = min(len(d.items), 10, max(1, max(below, above)/rowHeight))
	height := d.rows*rowHeight + 10
	y := h.y + h.height + 4
	if y+height > u.height-4 && above > below {
		y = h.y - height - 4
	}
	width = min(width, u.width-16)
	d.box = hit{x: max(8, min(h.x, u.width-width-8)), y: y, width: width, height: height}
	d.focus = max(0, d.selected)
	d.scroll(d.focus - d.rows/2)
	u.drop = d
	u.hover = ""
	u.invalidate()
}
func (u *window) dismissList() {
	if u.drop == nil {
		return
	}
	captured := u.drop.dragOffset >= 0 || u.drop.down >= 0
	u.drop = nil
	u.hover = ""
	if captured && u.h != 0 {
		w.ReleaseCapture()
	}
	u.invalidate()
}
func (u *window) selectRow(i int) {
	d := u.drop
	if d == nil || i < 0 || i >= len(d.items) {
		return
	}
	v := d.items[i]
	u.dismissList()
	switch d.anchor.key {
	case "model":
		u.selectModel(v)
	case "index":
		u.s.Index = ""
		if i > 0 {
			u.s.Index = v
		}
	case "method":
		u.s.Method = v
	case "hz":
		u.values["hz"] = v
	case "device":
		dev := u.devices[i]
		u.s.Device = dev.Name
		u.s.DeviceID = dev.ID
		if i != d.selected && u.player.h != 0 && u.p != nil {
			u.restartPlayback()
		}
	}
}
func (d *dropdown) scroll(first int) { d.first = max(0, min(first, len(d.items)-d.rows)) }
func (d *dropdown) move(i int) {
	d.focus = max(0, min(i, len(d.items)-1))
	if d.focus < d.first {
		d.scroll(d.focus)
	} else if d.focus >= d.first+d.rows {
		d.scroll(d.focus - d.rows + 1)
	}
}
func (u *window) listKey(k int) bool {
	d := u.drop
	switch k {
	case w.VK_ESCAPE, w.VK_F4:
		u.dismissList()
	case w.VK_RETURN, w.VK_TAB:
		u.selectRow(d.focus)
	case w.VK_UP:
		d.move(d.focus - 1)
	case w.VK_DOWN:
		d.move(d.focus + 1)
	case w.VK_PRIOR:
		d.move(d.focus - d.rows)
	case w.VK_NEXT:
		d.move(d.focus + d.rows)
	case w.VK_HOME:
		d.move(0)
	case w.VK_END:
		d.move(len(d.items) - 1)
	case w.VK_BACK:
		d.prefix = ""
	default:
		return false // TranslateMessage sends printable text to WM_CHAR.
	}
	u.invalidate()
	return true
}
func (u *window) listChar(r rune) {
	d := u.drop
	if !unicode.IsPrint(r) {
		return
	}
	now := time.Now()
	if now.Sub(d.typed) > time.Second {
		d.prefix = ""
	}
	d.typed = now
	d.prefix += strings.ToLower(string(r))
	for i, v := range d.items {
		if strings.Contains(strings.ToLower(v), d.prefix) {
			d.move(i)
			u.invalidate()
			return
		}
	}
}
func (d *dropdown) row(x, y int) int {
	b := d.box
	if !b.inside(x, y) || y < b.y+5 || y >= b.y+b.height-5 || d.rows < len(d.items) && x >= b.x+b.width-15 {
		return -1
	}
	return d.first + (y-b.y-5)/rowHeight
}
func (d *dropdown) thumb() (int, int) {
	track := d.rows * rowHeight
	if d.rows >= len(d.items) {
		return 0, 0
	}
	h := max(20, track*d.rows/len(d.items))
	return d.box.y + 5 + (track-h)*d.first/(len(d.items)-d.rows), h
}
func (u *window) listMouse(msg uint32, x, y int) bool {
	d := u.drop
	row := d.row(x, y)
	switch msg {
	case w.WM_RBUTTONDOWN:
		u.dismissList()
	case w.WM_LBUTTONDOWN, w.WM_LBUTTONDBLCLK:
		if !d.box.inside(x, y) {
			same := d.anchor.inside(x, y)
			u.dismissList()
			// Allow switching directly between fields, but never click through to the waveform.
			field, _, _ := strings.Cut(u.at(x, y).key, ":")
			switch field {
			case "device", "model", "index", "method", "hz", "recent", "batchMode", "mode":
				return same
			}
			return true
		}
		if top, h := d.thumb(); h > 0 && x >= d.box.x+d.box.width-15 {
			if y < top {
				d.scroll(d.first - d.rows)
			} else if y >= top+h {
				d.scroll(d.first + d.rows)
			} else {
				d.dragOffset = y - top
			}
		} else if row >= 0 {
			d.down = row
			d.focus = row
		}
		if u.h != 0 && (d.down >= 0 || d.dragOffset >= 0) {
			w.SetCapture(u.h)
		}
	case w.WM_MOUSEMOVE:
		if d.dragOffset >= 0 {
			_, h := d.thumb()
			track := d.rows*rowHeight - h
			d.scroll(((y-d.dragOffset-d.box.y-5)*(len(d.items)-d.rows) + track/2) / max(1, track))
		} else if row >= 0 && row != d.focus {
			d.focus = row
		} else {
			return true
		}
	case w.WM_LBUTTONUP:
		accept := row >= 0 && d.down == row
		d.dragOffset = -1
		d.down = -1
		if u.h != 0 {
			w.ReleaseCapture()
		}
		if accept {
			u.selectRow(row)
		}
	}
	u.invalidate()
	return true
}
func (u *window) drawList() {
	s, d := &u.surface, u.drop
	// Flush underlying labels before painting the popup over them.
	s.flush()
	b := d.box
	s.box(b.x-2, b.y+2, b.width+4, b.height+3, 10, 0x0b0e13)
	s.box(b.x, b.y, b.width, b.height, 8, 0x444e5f)
	s.box(b.x+1, b.y+1, b.width-2, b.height-2, 7, panel)
	width := b.width - 10
	if top, h := d.thumb(); h > 0 {
		s.box(b.x+b.width-10, top, 5, h, 3, muted)
		width -= 10
	}
	for j := 0; j < d.rows; j++ {
		i, y := d.first+j, b.y+5+j*rowHeight
		fg := ink
		if i == d.focus {
			s.box(b.x+5, y, width, rowHeight, 5, control)
		}
		if i == d.selected {
			fg = accent
			if i == d.focus {
				s.box(b.x+5, y, width, rowHeight, 5, mintDark)
			}
			s.text(b.x+8, y, 24, rowHeight, "\ue73e", fg, icons, true)
		}
		s.text(b.x+36, y, width-42, rowHeight, d.items[i], fg, body, false)
	}
}
