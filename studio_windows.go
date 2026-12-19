package main

import (
	"fmt"
	w "github.com/lxn/win"
	"math"
	"path/filepath"
	"strings"
)

const (
	tabHeight     = 36
	toolbarHeight = 46
	top           = tabHeight + toolbarHeight
	trackTop      = top + 23
	statusHeight  = 30
	stripHeight   = 38
)

func (u *window) bottom() int    { return u.height - statusHeight - stripHeight }
func (u *window) controlsY() int { return u.bottom() + (stripHeight-30)/2 }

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
	drawnBars                      []bar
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
	s.fill(0, 0, width+1, tabHeight, 0x15181f)
	s.fill(0, tabHeight-1, width+1, tabHeight, edge)
	tabs := []string{tr("Editor", "Редактор", "编辑器"), tr("Conversion", "Конвертация", "转换"), tr("Multi-convert", "Мультиконвертация", "多重转换")}
	for i, k := range []string{"editor", "batch", "variants"} {
		x, ww := []int{12, 145, 307}[i], []int{130, 159, 202}[i]
		col := muted
		active := !u.batchPage && i == 0 || u.batchPage && ((i == 2) == u.multiPage) && i > 0
		if u.target(k, x, 0, ww, tabHeight) {
			col = ink
			s.box(x, 3, ww, tabHeight-6, 7, control)
		}
		if active {
			col = accent
			s.box(x+8, tabHeight-3, ww-16, 3, 1, accent)
		}
		s.text(x+9, 0, 25, tabHeight, []string{"\ue8c6", "\ue720", "\ue8fd"}[i], col, icons, true)
		s.text(x+39, 0, ww-40, tabHeight, tabs[i], col, bold, false)
	}
	u.button("release", width-322, (tabHeight-28)/2, 161, 28, "\ue7e8", tr("Unload RVC", "Выгрузить RVC", "卸载 RVC"), 3)
	s.fill(width-151, 9, width-150, tabHeight-9, edge)
	for i, n := range []int{7, 15, 23, 11, 18, 8} {
		s.box(width-131+i*5, (tabHeight-n)/2, 3, n, 2, accent)
	}
	s.text(width-98, 0, 94, tabHeight, "RVC Editor", ink, heading, false)
	if u.batchPage {
		u.drawConversion()
	} else {
		u.drawEditor()
	}
	y := h - statusHeight
	s.fill(0, y, width, y+1, edge)
	col := accent
	if u.cancel != nil {
		col = 0xffc475
		u.button("cancel", width-223, y+2, 98, 26, "", tr("Cancel", "Отмена", "取消"), 0)
	} else if u.savedPath != "" {
		u.button("showExport", width-232, y+1, 111, 28, "\ue838", tr("Show file", "Показать", "显示文件"), 3)
	}
	s.box(19, y+(statusHeight-7)/2, 7, 7, 4, col)
	s.text(36, y, width-270, statusHeight, u.message, muted, body, false)
	u.button("log", width-115, y+1, 104, 28, "\ue9d5", tr("Log", "Журнал", "日志"), 3)
	if u.cancel != nil {
		s.fill(0, h-2, max(3, width*u.progress/100), h, accent)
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
	const cy = tabHeight + toolbarHeight/2
	const buttonY = cy - 17
	u.button("open", 14, buttonY, 36, 34, "\ue838", "", 0)
	s.text(60, buttonY, fileWidth, 34, name, ink, bold, false)
	u.target("open", 54, buttonY, fileWidth+4, 34)
	x := 65 + fileWidth
	u.button("save", x, buttonY, 36, 34, "\ue74e", "", 0)
	s.fill(x+48, cy-13, x+49, cy+13, edge)
	icon := "\ue768"
	if u.player.h != 0 {
		icon = "\ue769"
	}
	u.button("play", x+62, buttonY, 38, 34, icon, "", 0)
	s.box(x+113, cy-3, 7, 7, 4, active)
	s.text(x+127, buttonY, 87, 34, label, active, bold, false)
	s.fill(x+220, cy-13, x+221, cy+13, edge)
	dev := min(240, max(168, width/5))
	right := width - 178 - dev
	model := stem(u.s.Model)
	if u.s.Model == "" {
		model = tr("Select model", "Выбрать модель", "选择模型")
	}
	s.text(x+236, cy-19, right-x-250, 19, model, ink, bold, false)
	summary := fmt.Sprintf("%s   %+d   I %.2f   P %.2f   F %d", u.s.Method, u.s.Pitch, u.s.Rate, u.s.Protect, u.s.Filter)
	s.text(x+236, cy, right-x-250, 18, summary, muted, small, false)
	u.target("batch", x+230, tabHeight+2, right-x-240, toolbarHeight-4)
	u.button("refresh", right, buttonY, 32, 34, "\ue72c", "", 3)
	u.fieldBox("device", right+34, buttonY, dev, 34, u.s.Device, "\ue767", true)
	u.button("run", width-132, buttonY, 118, 34, "\ue945", tr("Run", "Запуск", "运行"), 1)
	badges := u.trackBadges()
	u.hits = append(u.hits, badges[:]...)
	u.drawTrackPanel()
	y := u.controlsY()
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
		u.button(fmt.Sprintf("blend:%d", n), width-246+i*41, y, 38, 30, "", fmt.Sprint(n), style)
	}
	s.text(width-34, y, 31, 30, tr("ms", "мс", "毫秒"), muted, small, false)
}
func (u *window) trackBadges() [2]hit {
	const size, inset = barHeight, 5
	return [2]hit{
		{"result", gutter + inset, trackTop + 1, size, size},
		{"source", gutter + inset, u.bottom() - 2 - size, size, size},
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
		u.drawnBars = nil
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
				s.text(x+6, top, 94, 18, label, muted, small, false)
			}
			s.fill(x, start-7, x+1, start, 0x637084)
			if x < left || x >= right {
				s.fill(x, start, x+1, b, 0x202530)
			}
		}
		for j := 1; j < min(5, inc); j++ {
			tick := u.x(i + j*inc/min(5, inc))
			if tick >= gutter && tick < end {
				s.fill(tick, start-4, tick+1, start, 0x485267)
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
	u.drawPartHeaders()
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
		s.fill(x, start-5, x+1, b, 0xffdc83)
		s.box(x-4, start-8, 9, 8, 3, 0xffdc83)
	}
}

const (
	partNeutral = 0x242832 // Same contrast against the track as #303030 on #1e1e2e.
	partActive  = 0x7555b0
)

func (g *Part) headerColor(frames int) int {
	if g.Start == 0 && g.End == frames || len(g.Files) == 1 || g.HasBase && g.Active == 0 {
		return partNeutral
	}
	return partActive
}

func (u *window) drawPartHeaders() {
	s, mid, end := &u.surface, u.middle(), u.width-14
	badge := u.trackBadges()[0]
	bars := u.bars()
	u.drawnBars = bars
	for _, bar := range bars {
		g := bar.g
		x, z := max(gutter, u.x(g.Start)), min(end, u.x(g.End))
		num, count := g.Active+1, len(g.Files)
		if g.HasBase {
			num--
			count--
		}
		for _, i := range []int{u.x(g.Start), u.x(g.End)} {
			if i >= gutter && i < end {
				for y := bar.y; y < mid-2; y += 6 {
					s.fill(i, y, i+1, y+3, partActive)
				}
			}
		}
		s.box(x, bar.y, z-x-1, barHeight, 3, g.headerColor(u.p.n()))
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
		s.text(labelLeft, bar.y, z-labelLeft-3, barHeight, val, ink, small, true)
	}
	// Bars are ordered by start. Only compare intersecting pairs, using the
	// same layer order as the audio mix. Labels are drawn after the fills.
	for i, a := range bars {
		for _, b := range bars[i+1:] {
			if b.g.Start >= a.g.End {
				break
			}
			under, over := a, b
			if a.g.Order > b.g.Order {
				under, over = b, a
			}
			if under.g.headerColor(u.p.n()) == partNeutral || over.g.HasBase && over.g.Active == 0 {
				continue
			}
			x := max(gutter, u.x(b.g.Start))
			z := min(end, u.x(min(a.g.End, b.g.End)))
			s.fill(x, under.y, z-1, under.y+barHeight, partNeutral)
		}
	}
}
