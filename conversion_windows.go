package main

import (
	"fmt"
	"math"
	"os"

	w "github.com/lxn/win"
	"slices"
	"strconv"
	"strings"
)

type scale struct {
	low, high, step float64
	reset           string
}

var scales = map[string]scale{
	"pitch": {-24, 24, 1, "0"}, "rate": {0, 1, .01, "0.9"}, "protect": {0, .5, .01, "0.33"},
	"filter": {0, 7, 1, "3"}, "rms": {0, 1, .01, "0.25"}, "hop": {16, 512, 1, "120"},
}

func (u *window) countFiles() {
	files, _ := os.ReadDir(u.values["in"])
	u.files = 0
	for _, f := range files {
		if !f.IsDir() && isAudio(f.Name()) {
			u.files++
		}
	}
}
func (u *window) rangeField(k string, x, y, ww, h int) {
	s := &u.surface
	sc := scales[k]
	v, _ := strconv.ParseFloat(strings.ReplaceAll(u.values[k], ",", "."), 64)
	if math.IsNaN(v) {
		v = 0
	}
	line := ww - 82
	cx := x + int(float64(line)*max(0, min(1, (v-sc.low)/(sc.high-sc.low))))
	cy := y + h/2
	color := accent
	if u.target("slide:"+k, x-5, y, line+10, h) {
		color = bright
	}
	s.box(x, cy-2, line, 4, 2, edge)
	s.box(x, cy-2, cx-x, 4, 2, color)
	s.box(cx-7, cy-7, 14, 14, 7, color)
	s.box(cx-3, cy-3, 6, 6, 3, mintDark)
	u.fieldBox("edit:"+k, x+ww-63, y, 63, h, u.values[k], "", false)
}
func (u *window) drawConversion() {
	s := &u.surface
	width := u.width
	step := min(46, max(31, (u.height-151)/14))
	hh := min(34, step-4)
	extra := max(0, (u.height-151-14*step)/4)
	right := width - 29
	header := func(y, b int, txt string) {
		s.box(14, y, width-28, b-y, 10, panel)
		s.text(29, y+2, 450, step-2, txt, ink, bold, false)
	}
	label := func(x, y, ww int, txt string) { s.text(x, y, ww, hh, txt, muted, body, false) }
	y := 55 + extra
	header(y, y+step*3+5, tr("Model", "Модель", "模型"))
	u.drawRecentModels(143, right-42, y, step)
	y += step
	label(29, y, 110, tr("Model", "Модель", "模型"))
	u.fieldBox("model", 143, y, right-185, hh, u.s.Model, "\ue720", true)
	u.button("refresh", right-36, y, 36, hh, "\ue72c", "", 0)
	y += step
	label(29, y, 110, tr("Index", "Индекс", "索引"))
	idx := u.s.Index
	if idx == "" {
		idx = tr("No index", "Без индекса", "无索引")
	}
	u.fieldBox("index", 143, y, right-143, hh, idx, "\ue8f1", true)
	y += step + 14 + extra
	header(y, y+step*3+5, tr("Folders", "Папки", "目录"))
	s.text(145, y+2, width-436, step-2, fmt.Sprintf("%s  %d", tr("Audio files", "Аудиофайлов", "音频文件"), u.files), muted, small, false)
	label(right-hh-60, y+2, 56, tr("Channel", "Канал", "声道"))
	u.channelButton("batchMode", right-hh, y+2, hh, u.s.BatchMode)
	for i, k := range []string{"in", "out"} {
		y += step
		label(29, y, 110, []string{tr("Input", "Исходники", "输入"), tr("Output", "Результат", "输出")}[i])
		u.fieldBox("edit:"+k, 143, y, right-225, hh, u.values[k], "", false)
		u.button("browse"+k, right-77, y, 36, hh, "\ue712", "", 0)
		u.button("open"+k, right-36, y, 36, hh, "\ue838", "", 0)
	}
	y += step + 14 + extra
	bottom := u.height - 45
	if u.multiPage {
		u.drawVariants(y, bottom, step, hh, right)
	} else {
		header(y, bottom, tr("Parameters", "Параметры", "参数"))
		s.text(145, y+2, width-208, step-2, tr("Double-click a label to reset", "Двойной щелчок по названию сбрасывает параметр", "双击标签重置参数"), muted, small, false)
		y += step
		label(29, y, 110, tr("F0 method", "Метод F0", "F0 方法"))
		u.target("reset:method", 29, y, 109, hh)
		for i, k := range []string{"rmvpe", "mangio-crepe", "crepe"} {
			style := 0
			if u.s.Method == k {
				style = 2
			}
			u.button("method:"+k, 143+i*121, y, 116, hh, "", k, style)
		}
		other := tr("More", "Другие", "其他")
		if !slices.Contains([]string{"rmvpe", "mangio-crepe", "crepe"}, u.s.Method) {
			other = u.s.Method
		}
		u.fieldBox("method", 508, y, 162, hh, other, "", true)
		if strings.HasPrefix(u.s.Method, "mangio") {
			label(686, y, 40, "Hop")
			u.target("reset:hop", 686, y, 40, hh)
			u.rangeField("hop", 730, y, right-730, hh)
		}
		y += step + 5
		mid := width / 2
		for i, k := range []string{"pitch", "rate", "protect"} {
			col := mid + 25
			row := y + i*step
			left := []string{tr("Pitch", "Тон", "音高"), tr("Index rate", "Влияние индекса", "索引影响"), tr("Protect", "Защита согласных", "辅音保护")}[i]
			label(29, row, 151, left)
			labelWidth := 150
			if i == 0 {
				labelWidth = 47
			}
			u.target("reset:"+k, 29, row, labelWidth, hh)
			if i == 0 {
				for j, v := range []string{"-12", "0", "+12"} {
					u.button("tone:"+v, 76+j*36, row, 33, hh, "", v, 0)
				}
			}
			u.rangeField(k, 199, row, mid-220, hh)
			k2 := []string{"filter", "rms", "hz"}[i]
			label(col, row, 145, []string{tr("Pitch filter", "Фильтр тона", "音高滤波"), tr("RMS mix", "Микс громкости", "音量混合"), tr("Resample", "Ресемплинг", "重采样")}[i])
			u.target("reset:"+k2, col, row, 145, hh)
			if i == 2 {
				u.fieldBox("edit:hz", col+150, row, 89, hh, u.values["hz"], "", false)
				u.button("hz", col+243, row, 35, hh, "\ue70d", "", 0)
				label(col+290, row, right-col-290, tr("Hz  ·  0 = off", "Гц  ·  0 = выкл.", "Hz  ·  0 = 关闭"))
			} else {
				u.rangeField(k2, col+150, row, right-col-150, hh)
			}
		}
		y += step*3 + 7
		s.fill(29, y-6, right, y-5, edge)
		u.button("reset", 29, y, 34, hh, "\ue777", "", 3)
		label(68, y, 90, tr("Presets", "Пресеты", "预设"))
		size := min(66, (right-160)/12)
		for i := range 12 {
			name := fmt.Sprintf("F%d", i+1)
			style := 0
			if p, ok := u.presets[name]; ok && p == u.s.Params {
				style = 2
			}
			u.button(name, 160+i*size, y, size-5, hh, "", name, style)
		}
		y += step
		label(29, y, 135, tr("Load with preset", "Загружать", "同时加载"))
		for i, on := range []bool{u.s.LoadModel, u.s.LoadPitch, u.s.LoadF0} {
			x := 160 + i*190
			k := []string{"loadModel", "loadPitch", "loadF0"}[i]
			color := muted
			if u.target(k, x, y, 185, hh) {
				color = ink
			}
			s.box(x, y+hh/2-8, 16, 16, 4, edge)
			if on {
				s.box(x, y+hh/2-8, 16, 16, 4, accent)
				s.text(x, y, 16, hh, "\ue73e", bg, icons, true)
				color = ink
			}
			name := []string{tr("Model", "Модель", "模型"), tr("Pitch", "Тон", "音高"), tr("F0 method", "Метод F0", "F0 方法")}[i]
			s.text(x+24, y, 161, hh, fmt.Sprintf("%s (Ctrl+F%d)", name, i+1), color, body, false)
		}
	}
	y = bottom - hh - 10
	u.button("defaults", 29, y, 34, hh, "\ue777", "", 3)
	label(68, y, 90, tr("Format", "Формат", "格式"))
	for i, k := range formats {
		style := 0
		if u.s.Format == k {
			style = 2
		}
		u.button("format:"+k, 160+i*72, y, 67, hh, "", strings.ToUpper(k), style)
	}
	if u.multiPage {
		u.button("multi", right-230, y, 230, hh, "\ue8fd", fmt.Sprintf("%s  ·  %d", tr("Convert", "Конвертировать", "转换"), u.variantCount()), 1)
	} else {
		u.button("folder", right-188, y, 188, hh, "\ue945", tr("Convert folder", "Конвертировать", "转换文件夹"), 1)
	}
}
func (u *window) beginEdit(h hit) {
	u.field = h.key
	set(u.edit, u.values[strings.TrimPrefix(h.key, "edit:")])
	s := &u.surface
	w.MoveWindow(u.edit, int32(s.px(h.x+8)), int32(s.px(h.y+(h.height-19)/2)), int32(s.px(h.width-16)), int32(s.px(20)), true)
	w.ShowWindow(u.edit, w.SW_SHOW)
	w.SetFocus(u.edit)
	w.SendMessage(u.edit, w.EM_SETSEL, 0, ^uintptr(0))
	u.invalidate()
}
func (u *window) finishEdit(save bool) {
	if u.field == "" {
		return
	}
	k := strings.TrimPrefix(u.field, "edit:")
	u.field = ""
	if save {
		u.values[k] = get(u.edit)
		if k == "in" {
			u.countFiles()
		}
	}
	w.ShowWindow(u.edit, w.SW_HIDE)
	w.SetFocus(u.h)
	u.invalidate()
}
func (u *window) nextField(back bool) {
	var fields []hit
	var pos int
	for _, h := range u.hits {
		if strings.HasPrefix(h.key, "edit:") {
			if h.key == u.field {
				pos = len(fields)
			}
			fields = append(fields, h)
		}
	}
	u.finishEdit(true)
	if len(fields) > 0 {
		dir := 1
		if back {
			dir = -1
		}
		u.beginEdit(fields[(pos+dir+len(fields))%len(fields)])
	}
}
func (u *window) slide(x int) {
	h := u.slider
	k := strings.TrimPrefix(h.key, "slide:")
	r := scales[k]
	ratio := max(0, min(1, float64(x-h.x-5)/float64(h.width-10)))
	n := math.Round((r.low+(r.high-r.low)*ratio)/r.step) * r.step
	decimals := 0
	if r.step < 1 {
		decimals = 2
	}
	u.values[k] = strconv.FormatFloat(n, 'f', decimals, 64)
	u.invalidate()
}
func (u *window) click(h hit, double bool) {
	defer u.invalidate()
	k := h.key
	if u.cancel != nil && k != "cancel" && k != "log" && k != "play" && k != "device" {
		return
	}
	head, value, _ := strings.Cut(k, ":")
	switch head {
	case "edit":
		u.beginEdit(h)
	case "variant":
		i, _ := strconv.Atoi(value)
		if _, ok := u.presets[fmt.Sprint("F", i)]; ok {
			u.excluded[i] = !u.excluded[i]
		}
	case "allVariants":
		exclude := u.variantCount() > 0
		for i := 1; i <= 12; i++ {
			u.excluded[i] = exclude
		}
	case "tone":
		u.values["pitch"] = value
	case "blend":
		u.s.Blend, _ = strconv.Atoi(value)
	case "method":
		if value == "" {
			u.openList(h)
			return
		}
		u.s.Method = value
	case "format":
		u.s.Format = value
	case "curve":
		u.s.Curve = 1 - u.s.Curve
	case "mode":
		u.cycleSource()
	case "batchMode":
		u.s.BatchMode = nextChannel(u.s.BatchMode)
		u.status(tr("Folder conversion channel", "Канал конвертации папки", "文件夹转换声道") + "   " + channelLabel(u.s.BatchMode))
	case "recent":
		// The first click moves the chosen model. Ignore the second half
		// of a double click so it cannot pick the newly exposed neighbour.
		if !double {
			u.selectModel(value)
		}
	case "device", "model", "index", "hz":
		u.openList(h)
	case "result", "source":
		if u.p != nil {
			u.stop()
			u.p.Track = k
		}
	case "reset":
		if value == "" {
			u.action(k)
		} else if double {
			switch value {
			case "method":
				u.s.Method = "rmvpe"
			case "hz":
				u.values["hz"] = "0"
			default:
				u.values[value] = scales[value].reset
			}
		}
	default:
		u.action(k)
	}
}

func (u *window) variantCount() int {
	count := 0
	for i := 1; i <= 12; i++ {
		if _, ok := u.presets[fmt.Sprint("F", i)]; ok && !u.excluded[i] {
			count++
		}
	}
	return count
}
func (u *window) drawVariants(y, bottom, step, hh, right int) {
	s := &u.surface
	s.box(14, y, u.width-28, bottom-y, 10, panel)
	s.text(29, y, 110, step, tr("Presets", "Пресеты", "预设"), ink, bold, false)
	s.text(143, y, right-310, step, tr("One file per preset, with the selected model, pitch and format.", "Каждый пресет создаст отдельный файл с выбранными моделью, тоном и форматом.", "每个预设使用所选模型、音高和格式生成一个文件。"), muted, small, false)
	all := tr("Select all", "Выбрать все", "全选")
	if u.variantCount() > 0 {
		all = tr("Clear", "Снять выбор", "清除选择")
	}
	u.button("allVariants", right-132, y+2, 132, hh, "", all, 3)
	y += step
	col := (right - 29 + 12) / 3
	row := (bottom - hh - 20 - y - step) / 4
	for i := 1; i <= 12; i++ {
		x := 29 + (i-1)%3*col
		yy := y + (i-1)/3*row
		name := fmt.Sprint("F", i)
		p, ok := u.presets[name]
		c, fg := control, muted
		if ok && !u.excluded[i] {
			c = mintDark
			fg = accent
		}
		if ok && u.target(fmt.Sprint("variant:", i), x, yy, col-12, row-6) {
			c = 0x304c52
		}
		s.box(x, yy, col-12, row-6, 7, c)
		s.text(x+7, yy, 40, row-6, name, fg, bold, true)
		if ok {
			s.text(x+49, yy, col-105, row-6, p.Method, ink, body, false)
			s.text(x+col-135, yy, 117, row-6, fmt.Sprintf("I %.2f   P %.2f", p.Rate, p.Protect), fg, small, true)
		} else {
			s.text(x+49, yy, col-105, row-6, tr("Empty", "Свободно", "空"), muted, body, false)
		}
	}
	y += 4 * row
	s.text(29, y, 95, hh, tr("Pitch", "Тон", "音高"), muted, body, false)
	u.rangeField("pitch", 145, y, 300, hh)
	s.text(right-238, y, 235, hh, fmt.Sprintf("%s   %d  ×  %d  =  %d", tr("Files", "Файлов", "文件"), u.files, u.variantCount(), u.files*u.variantCount()), accent, body, true)
}
