package main

import "slices"

var channelModes = []string{"F", "L", "R"}

func channelLabel(mode string) string {
	switch mode {
	case "L":
		return tr("L   Left", "L   Левый", "L   左声道")
	case "R":
		return tr("R   Right", "R   Правый", "R   右声道")
	case "M":
		return tr("M   Mono", "M   Моно", "M   单声道")
	default:
		return tr("F   Both", "F   Оба канала", "F   双声道")
	}
}

func nextChannel(mode string) string {
	return channelModes[(slices.Index(channelModes, mode)+1)%len(channelModes)]
}

func (u *window) cycleSource() {
	p := u.p
	if p == nil || p.Source.audio.Channels != 2 {
		return
	}
	p.setMode(nextChannel(p.Mode))
	if p.Track == "source" || p.Result.audio.frames() == 0 {
		u.restartPlayback()
	}
	u.status(tr("Conversion channel", "Канал конвертации", "转换声道") + "   " + channelLabel(p.Mode))
}

func (u *window) channelButton(key string, x, y, h int, mode string) {
	u.button(key, x, y, h, h, "", mode, 2)
}

const maxRecentModels = 16

// Most recent first. Presets can set their own index, so updating the history
// is separate from changing the model in the picker.
func (u *window) rememberModel() {
	recent := make([]string, 0, maxRecentModels)
	if slices.Contains(u.names, u.s.Model) {
		recent = append(recent, u.s.Model)
	}
	for _, name := range u.s.RecentModels {
		if len(recent) == maxRecentModels {
			break
		}
		if !slices.Contains(recent, name) && slices.Contains(u.names, name) {
			recent = append(recent, name)
		}
	}
	u.s.RecentModels = recent
}

func (u *window) selectModel(name string) {
	if !slices.Contains(u.names, name) {
		return
	}
	if name != u.s.Model {
		u.s.Model = name
		u.s.Index = bestIndex(name, u.indices)
	}
	u.rememberModel()
}

func (u *window) drawRecentModels(left, right, y, step int) {
	s := &u.surface
	h := min(27, step-7)
	top := y + (step-h)/2 + 1
	for i, name := range u.s.RecentModels {
		label := stem(name)
		width := max(45, s.textWidth(label, body)+24)
		if i == 0 {
			width = min(width, right-left)
		}
		if right-width < left {
			u.s.RecentModels = u.s.RecentModels[:i]
			break
		}
		x := right - width
		key := "recent:" + name
		hot := u.target(key, x, top, width, h)
		fill, fg := control, ink
		if hot {
			fill = 0x343b49
		}
		if name == u.s.Model {
			fill, fg = mintDark, accent
		}
		if u.pressed == key {
			fill = 0x395764
		}
		s.box(x, top, width, h, 7, fill)
		s.text(x+7, top, width-14, h, label, fg, body, true)
		right = x - 6
	}
}
