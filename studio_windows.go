package main

import (
	"fmt"
	w "github.com/lxn/win"
	"math"
	"path/filepath"
	"strings"
)

type hit struct {
	key                 string
	x, y, width, height int
}

func (h hit) inside(x, y int) bool {
	return x >= h.x && x < h.x+h.width && y >= h.y && y < h.y+h.height
}

type desk struct {
	excluded                       [13]bool
	wave                           [2]waveView
	dpi                            int
	edit                           w.HWND
	editBG                         w.HBRUSH
	field, hover, pressed, message string
	values                         map[string]string
	names                          []string
	devices                        []outputDevice
	scanDevices                    func() []outputDevice
	drop                           *dropdown
	hits                           []hit
	slider                         hit
	multiPage                      bool
	files                          int
	progress                       int
}

func (u *window) trackWidth() int { return max(1, u.width-gutter-14) }
func (u *window) target(k string, x, y, width, height int) bool {
	u.hits = append(u.hits, hit{k, x, y, width, height})
	return k == u.hover
}
func (u *window) at(x, y int) hit {
	for i := len(u.hits) - 1; i >= 0; i-- {
		if h := u.hits[i]; h.inside(x, y) {
			return h
		}
	}
	return hit{}
}
func (u *window) button(k string, x, y, width, height int, icon, label string, style int) {
	s := &u.surface
	hot := u.target(k, x, y, width, height)
	color, fg := control, ink
	if hot {
		color = 0x343b49
	}
	switch style {
	case 1:
		color = accent
		fg = 0x0b2824
		if hot {
			color = bright
		}
	case 2:
		color = mintDark
		fg = accent
		if hot {
			color = 0x245349
		}
	case 3:
		fg = muted
		if !hot {
			color = 0
		} else {
			fg = ink
		}
	}
	if u.pressed == k {
		color = 0x395764
		fg = ink
	}
	if color != 0 {
		s.box(x, y, width, height, 7, color)
	}
	if icon != "" {
		if label == "" {
			s.text(x, y, width, height, icon, fg, icons, true)
			return
		}
		s.text(x+5, y, 24, height, icon, fg, icons, true)
		x += 27
		width -= 32
	}
	s.text(x, y, width, height, label, fg, bold, true)
}
func (u *window) fieldBox(k string, x, y, width, height int, val, icon string, combo bool) {
	s := &u.surface
	line := edge
	if u.target(k, x, y, width, height) {
		line = 0x58647b
	}
	if u.field == k || u.drop != nil && u.drop.anchor.key == k {
		line = accent
	}
	s.box(x, y, width, height, 7, line)
	s.box(x+1, y+1, width-2, height-2, 6, inputColor)
	if u.field == k {
		return
	}
	if combo {
		arrow := "\ue70d"
		if u.drop != nil && u.drop.anchor.key == k {
			arrow = "\ue70e"
		}
		s.text(x+width-27, y, 23, height, arrow, muted, icons, true)
		width -= 20
	}
	if icon != "" {
		s.text(x+5, y, 26, height, icon, muted, icons, true)
		x += 24
		width -= 24
	}
	s.text(x+9, y, width-16, height, val, ink, body, false)
}
func (u *window) draw() {
	if u.drop != nil {
		defer u.drawList()
	}
	u.hits = u.hits[:0]
	s := &u.surface
	width, h := u.width, u.height
	s.fill(0, 0, width+1, h+1, bg)
	s.fill(0, 0, width+1, 47, 0x15181f)
	s.fill(0, 46, width+1, 47, edge)
	tabs := []string{tr("Editor", "Редактор", "编辑器"), tr("Conversion", "Конвертация", "转换"), tr("Multi-convert", "Мультиконвертация", "多重转换")}
	for i, k := range []string{"editor", "batch", "variants"} {
		x, ww := []int{12, 145, 307}[i], []int{130, 159, 202}[i]
		col := muted
		active := !u.batchPage && i == 0 || u.batchPage && ((i == 2) == u.multiPage) && i > 0
		if u.target(k, x, 2, ww, 45) {
			col = ink
			s.box(x, 5, ww, 36, 7, control)
		}
		if active {
			col = accent
			s.box(x+8, 44, ww-16, 3, 1, accent)
		}
		s.text(x+9, 0, 25, 46, []string{"\ue8c6", "\ue720", "\ue8fd"}[i], col, icons, true)
		s.text(x+39, 0, ww-40, 46, tabs[i], col, bold, false)
	}
	u.button("release", width-322, 9, 161, 28, "\ue7e8", tr("Unload RVC", "Выгрузить RVC", "卸载 RVC"), 3)
	s.fill(width-151, 14, width-150, 33, edge)
	for i, n := range []int{7, 15, 23, 11, 18, 8} {
		s.box(width-131+i*5, 23-n/2, 3, n, 2, accent)
	}
	s.text(width-98, 0, 94, 46, "RVC Editor", ink, heading, false)
	if u.batchPage {
		u.drawConversion()
	} else {
		u.drawEditor()
	}
	s.fill(0, h-37, width, h-36, edge)
	col := accent
	if u.cancel != nil {
		col = 0xffc475
		u.button("cancel", width-223, h-33, 98, 28, "", tr("Cancel", "Отмена", "取消"), 0)
	}
	s.box(19, h-22, 7, 7, 4, col)
	s.text(36, h-36, width-270, 36, u.message, muted, body, false)
	u.button("log", width-115, h-33, 104, 28, "\ue9d5", tr("Log", "Журнал", "日志"), 3)
	if u.cancel != nil {
		s.fill(0, h-3, max(3, width*u.progress/100), h, accent)
	}
}
func (u *window) drawEditor() {
	s := &u.surface
	width, p := u.width, u.p
	name := tr("Open audio", "Открыть файл", "打开音频")
	mode, active, label := "F", blue, tr("Source", "Исходник", "源音频")
	if p != nil {
		name = filepath.Base(p.Path)
		mode = p.Mode
		if p.Track == "result" {
			active = coral
			label = tr("Result", "Результат", "结果")
		}
	}
	fileWidth := min(220, max(118, (width-660)/3))
	u.button("open", 14, 59, 36, 35, "\ue838", "", 0)
	s.text(60, 58, fileWidth, 36, name, ink, bold, false)
	u.target("open", 54, 58, fileWidth+4, 36)
	x := 65 + fileWidth
	u.button("save", x, 59, 36, 35, "\ue74e", "", 0)
	s.fill(x+48, 63, x+49, 90, edge)
	icon := "\ue768"
	if u.player.h != 0 {
		icon = "\ue769"
	}
	u.button("play", x+62, 59, 38, 35, icon, "", 0)
	s.box(x+113, 73, 7, 7, 4, active)
	s.text(x+127, 58, 87, 36, label, active, bold, false)
	s.fill(x+220, 63, x+221, 90, edge)
	dev := min(240, max(168, width/5))
	right := width - 178 - dev
	model := stem(u.s.Model)
	if u.s.Model == "" {
		model = tr("Select model", "Выбрать модель", "选择模型")
	}
	s.text(x+236, 55, right-x-250, 21, model, ink, bold, false)
	summary := fmt.Sprintf("%s   %+d   I %.2f   P %.2f   F %d", u.s.Method, u.s.Pitch, u.s.Rate, u.s.Protect, u.s.Filter)
	s.text(x+236, 76, right-x-250, 20, summary, muted, small, false)
	u.target("batch", x+230, 53, right-x-240, 46)
	u.button("refresh", right, 59, 32, 35, "\ue72c", "", 3)
	u.fieldBox("device", right+34, 59, dev, 35, u.s.Device, "\ue767", true)
	u.button("run", width-132, 58, 118, 37, "\ue945", tr("Run", "Запуск", "运行"), 1)
	b := u.bottom()
	badges := u.trackBadges()
	u.hits = append(u.hits, badges[:]...)
	u.drawTrackPanel()
	y := b + 10
	if mode == "M" || p == nil {
		s.box(14, y, 30, 30, 7, control)
		s.text(14, y, 30, 30, mode, muted, bold, true)
	} else {
		u.channelButton("mode", 14, y, 30, mode)
	}
	times := "00:00.000  /  00:00.000"
	sel := ""
	if p != nil {
		times = clock(p.Cursor, p.rate()) + "  /  " + clock(p.n(), p.rate())
		l, r := p.selection()
		if r > l {
			sel = fmt.Sprintf("%s   %.3f s", tr("Selection", "Выделено", "选择"), float64(r-l)/float64(p.rate()))
		} else {
			sel = fmt.Sprintf("%d Hz    ×%.1f", p.rate(), p.Zoom)
		}
	}
	s.text(57, y, 206, 30, times, ink, mono, false)
	s.text(270, y, width-670, 30, sel, muted, body, false)
	curve := tr("Linear", "Линейный", "线性")
	if u.s.Curve == 1 {
		curve = "Sin / Cos"
	}
	u.button("curve", width-389, y, 132, 30, "\ue8ab", curve, 0)
	for i, n := range blends {
		style := 0
		if n == u.s.Blend {
			style = 2
		}
		u.button(fmt.Sprintf("blend%d", n), width-246+i*41, y, 38, 30, "", fmt.Sprint(n), style)
	}
	s.text(width-34, y, 31, 30, tr("ms", "мс", "毫秒"), muted, small, false)
}
func (u *window) trackBadges() [2]hit {
	const size, inset = 20, 5
	return [2]hit{
		{"result", gutter + inset, trackTop + inset, size, size},
		{"source", gutter + inset, u.bottom() - inset - size, size, size},
	}
}

func (u *window) drawTrackPanel() {
	s, width, p := &u.surface, u.width, u.p
	b := u.bottom()
	mid := u.middle()
	s.box(13, top-1, width-26, b-top+2, 9, edge)
	s.box(14, top, width-28, b-top, 8, 0x141820)
	s.fill(gutter, trackTop, width-14, b, 0x11151d)
	s.fill(gutter, mid, width-14, b, 0x10151d)
	s.fill(gutter, trackTop-1, width-14, trackTop, edge)
	if p != nil {
		u.drawTracks()
	} else {
		s.fill(gutter, mid, width-14, mid+1, edge)
		for i := 0; i < 2; i++ {
			cy := (trackTop + mid) / 2
			if i == 1 {
				cy = (mid + b) / 2
			}
			s.fill(gutter, cy, width-14, cy+1, edge)
		}
		cx := width / 2
		s.box(cx-236, mid-78, 472, 156, 16, edge)
		s.box(cx-235, mid-77, 470, 154, 15, panel)
		s.text(cx-215, mid-60, 430, 33, tr("Drop audio here", "Перетащите аудиофайл сюда", "拖放音频到这里"), ink, title, true)
		s.text(cx-215, mid-23, 430, 24, "WAV    FLAC    MP3    OGG    M4A    AAC    WMA", muted, small, true)
		u.button("open", cx-99, mid+16, 198, 39, "\ue838", tr("Open    Ctrl+O", "Открыть    Ctrl+O", "打开    Ctrl+O"), 1)
	}
	active := "source"
	if p != nil && p.Track == "result" {
		active = "result"
	}
	for _, h := range u.trackBadges() {
		tag, tint := "R", coral
		if h.key == "source" {
			tag, tint = "S", blue
		}
		fill, fg := int(mix(inputColor, uint32(tint), 40)), tint
		if h.key == active {
			fill, fg = tint, inputColor
		}
		if u.pressed == h.key {
			fill, fg = control, ink
		} else if u.hover == h.key {
			fill = int(mix(uint32(fill), ink, 48))
		}
		s.box(h.x, h.y, h.width, h.height, 4, tint)
		s.box(h.x+1, h.y+1, h.width-2, h.height-2, 3, fill)
		s.text(h.x, h.y, h.width, h.height, tag, fg, bold, true)
	}
}
func (u *window) drawTracks() {
	s, p := &u.surface, u.p
	p.clamp()
	mid, b, end := u.middle(), u.bottom(), u.width-14
	start := trackTop
	l, r := p.selection()
	left, right := max(gutter, u.x(l)), min(end, u.x(r))
	if right > left {
		s.fill(left, start, right, b, 0x20344a)
		s.fill(left, start, left+1, b, 0x487caa)
		s.fill(right-1, start, right, b, 0x487caa)
	}
	step := float64(p.visible()) / float64(p.rate()) * 110 / float64(u.trackWidth())
	scale := math.Pow(10, math.Floor(math.Log10(step)))
	for _, n := range []float64{1, 2, 5, 10} {
		if n*scale >= step {
			step = n * scale
			break
		}
	}
	inc := max(1, int(math.Round(step*float64(p.rate()))))
	for i := p.Offset / inc * inc; i <= p.Offset+p.visible(); i += inc {
		x := u.x(i)
		if x >= gutter && x < end {
			if end-x > 96 {
				label := clock(i, p.rate())
				if inc*1000 < p.rate() {
					us := i * 1000000 / p.rate()
					label = fmt.Sprintf("%02d:%02d.%06d", us/60000000, us/1000000%60, us%1000000)
				}
				s.text(x+6, top, 94, 24, label, muted, small, false)
			}
			s.fill(x, top+21, x+1, start, 0x637084)
			if x < left || x >= right {
				s.fill(x, start, x+1, b, 0x202530)
			}
		}
		for j := 1; j < min(5, inc); j++ {
			tick := u.x(i + j*inc/min(5, inc))
			if tick >= gutter && tick < end {
				s.fill(tick, top+25, tick+1, start, 0x485267)
			}
		}
	}
	s.fill(gutter, mid, end, mid+1, edge)
	for i, e := range []envelope{p.Result, p.Source} {
		y1, y2, col, light := start, mid, coral, 0xffab8c
		if i == 1 {
			y1, y2, col, light = mid, b, blue, 0x9bdcff
		}
		cy := (y1 + y2) / 2
		s.fill(gutter, cy, end, cy+1, 0x38414f)
		if e.audio.frames() > 0 {
			first, last := s.px(gutter), min(s.width, s.px(end))
			center := s.px(cy)
			amp := s.px((y2 - y1 - 14) / 2)
			if amp < 1 || last <= first {
				continue
			}
			view := &u.wave[i]
			if err := view.prepare(e, p.Offset, p.visible(), last-first); err != nil {
				s.text(gutter+10, cy-24, u.trackWidth()-20, 24, err.Error(), coral, body, false)
				continue
			}
			view.draw(s, first, center, amp, col, light)
		} else if i == 0 {
			u.wave[i] = waveView{}
			s.text(gutter, y1+(y2-y1)/2-40, u.trackWidth(), 24, tr("Select audio and press R", "Выделите фрагмент и нажмите R", "选择片段并按 R"), muted, body, true)
		}
	}
	badge := u.trackBadges()[0]
	for _, bar := range u.bars() {
		g := bar.g
		x, z := max(gutter, u.x(g.Start)), min(end, u.x(g.End))
		col, num, count := 0x7555b0, g.Active+1, len(g.Files)
		if g.HasBase {
			num--
			count--
			if num == 0 {
				col = 0x465269
			}
		}
		for _, i := range []int{u.x(g.Start), u.x(g.End)} {
			if i >= gutter && i < end {
				for y := bar.y; y < mid-2; y += 6 {
					s.fill(i, y, i+1, y+3, col)
				}
			}
		}
		s.box(x, bar.y, z-x-1, 20, 4, col)
		val := fmt.Sprintf("%d / %d", num, count)
		if g.DB != 0 {
			val += fmt.Sprintf("   %+d dB", g.DB)
		}
		if z-x > 230 {
			if v := g.Versions[g.Active]; v != nil {
				val += "     " + strings.TrimSpace(v.Model+"   "+v.Method)
			}
		}
		labelLeft := x + 2
		if bar.y < badge.y+badge.height {
			labelLeft = max(labelLeft, badge.x+badge.width+3)
		}
		s.text(labelLeft, bar.y, z-labelLeft-3, 20, val, ink, small, true)
	}
	for _, m := range p.Markers {
		x := u.x(m)
		if x < gutter || x > end {
			continue
		}
		for y := mid; y < b-2; y += 6 {
			s.fill(x, y, x+1, y+3, 0xffad59)
		}
		s.box(x-5, mid+1, 11, 14, 3, 0xffad59)
	}
	if x := u.x(p.Cursor); x >= gutter && x <= end {
		s.fill(x, top+23, x+1, b, 0xffdc83)
		s.box(x-4, top+20, 9, 9, 3, 0xffdc83)
	}
}
