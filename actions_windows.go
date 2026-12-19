package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	w "github.com/lxn/win"
)

var statusLine = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func (u *window) status(s string) {
	u.savedPath = ""
	u.log = append(u.log, s)
	if len(u.log) > 60 {
		u.log = u.log[1:]
	}
	u.message = statusLine.Replace(s)
	u.invalidate()
}
func (u *window) fail(err error) bool {
	if err == nil {
		return false
	}
	u.status(err.Error())
	if !u.closing && !errors.Is(err, context.Canceled) {
		u.dialog(err.Error(), w.MB_ICONERROR)
	}
	return true
}
func (u *window) post(f func()) {
	u.callbacks <- f
	if u.h != 0 {
		w.PostMessage(u.h, w.WM_APP, 0, 0)
	}
}

// The worker reads immutable job inputs. Only the window thread changes the project.
func (u *window) work(task func(context.Context) (func() error, error), discard ...func()) {
	if u.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.progress = 7
	u.cancel = cancel
	u.layout()
	start := time.Now()
	go func() {
		finish, err := task(ctx)
		u.post(func() {
			// A completed export has already published the file. A late Cancel
			// must not turn it into a reported failure.
			saving := u.saving
			u.saving = ""
			if saving == "" && ctx.Err() != nil {
				err = ctx.Err()
			}
			cancel()
			u.cancel = nil
			if err != nil || u.closing {
				for _, cleanup := range discard {
					cleanup()
				}
			}
			u.layout()
			if saving != "" && err != nil {
				u.closing = false
			}
			if u.closing {
				u.close()
				return
			}
			if err == nil && finish != nil {
				err = finish()
			}
			if u.fail(err) {
				return
			}
			if saving != "" {
				u.status(tr("Saved", "Сохранено", "已保存") + "   " + saving)
				u.savedPath = saving
			} else {
				u.status(fmt.Sprintf("%s    %.2f s", tr("Done", "Готово", "完成"), time.Since(start).Seconds()))
			}
			u.invalidate()
		})
	}()
}
func (u *window) stop() {
	u.player.stop()
	if u.h != 0 {
		w.KillTimer(u.h, 1)
	}

	u.invalidate()
}

// The edit cursor is the paste point. The transport owns its own playhead.
func (p *Project) playRange() (int, int) {
	if l, r := p.selection(); l < r {
		return l, r
	}
	return p.Cursor, p.n()
}

func (u *window) play() {
	if u.p == nil {
		return
	}
	start, end := u.p.playRange()
	u.playFrom(start, start, end)
}

func (p *Project) playbackAudio() (Audio, string) {
	if p.Track == "result" && p.Result.audio.frames() > 0 {
		return p.Result.audio, "M"
	}
	return p.Source.audio, p.Mode
}

func (u *window) refreshPlaybackAudio() {
	if u.player.h != 0 {
		// Use the new track or mix for the next buffer, without seeking.
		u.player.audio, u.player.mode = u.p.playbackAudio()
	}
}

func (u *window) playFrom(origin, start, end int) {
	p := u.p
	u.stop()
	if p == nil || start < origin || start >= end || end > p.n() {
		return
	}
	a, mode := p.playbackAudio()
	device := 0
	if u.s.DeviceID != "" || len(u.devices) > 0 && u.s.Device != u.devices[0].Name {
		idx := u.refreshDevices()
		device = u.devices[idx].Number
	}
	if !u.fail(u.player.play(a, start, end, device, mode)) && u.player.h != 0 {
		u.player.origin = origin
		if u.h != 0 {
			w.SetTimer(u.h, 1, 24, 0)
		}
		u.invalidate()
	}
}

// Reopen the output without reinterpreting a selection or moving its anchor.
func (u *window) restartPlayback() {
	if u.player.h != 0 {
		u.playFrom(u.player.origin, u.player.position(), u.player.end)
	}
}

func (u *window) previewVersion(g *Part) {
	p := u.p
	pos := p.Cursor
	if pos < g.Start || pos >= g.End {
		pos = g.Start
	}
	end := p.n()
	if l, r := p.selection(); l <= pos && pos < r {
		end = r
	}
	u.playFrom(pos, pos, end)
}

func (u *window) close() {
	u.stopMotion()
	if u.cancel != nil {
		u.closing = true
		if u.saving == "" {
			u.cancel()
		}
		return
	}
	u.closing = false
	u.stop()
	if u.p != nil {
		if err := u.p.flush(); err != nil && !u.ask(err.Error()+"\n"+tr("Close without saving the project?", "Закрыть без сохранения проекта?", "不保存项目并退出？")) {
			return
		}
	}
	if err := u.read(); err != nil {
		if !u.ask(err.Error() + "\n" + tr("Close without saving settings?", "Выйти без сохранения настроек?", "不保存设置并退出？")) {
			return
		}
		if u.p != nil {
			u.p.Source.audio.close()
		}
		w.DestroyWindow(u.h)
		return
	}
	var r w.WINDOWPLACEMENT
	r.Length = uint32(unsafe.Sizeof(r))
	w.GetWindowPlacement(u.h, &r)
	pos := r.RcNormalPosition
	u.s.Geometry = fmt.Sprintf("%dx%d+%d+%d", units(int(pos.Right-pos.Left), u.dpi), units(int(pos.Bottom-pos.Top), u.dpi), pos.Left, pos.Top)
	u.s.State = "normal"
	if r.ShowCmd == w.SW_SHOWMAXIMIZED {
		u.s.State = "zoomed"
	}
	if u.fail(saveJSON(filepath.Join(u.engine.Dir, "settings.json"), u.s)) {
		return
	}
	if u.p != nil {
		u.p.Source.audio.close()
	}
	w.DestroyWindow(u.h)
}
func (u *window) load(path string) {
	if path == "" || u.cancel != nil || u.fail(u.read()) {
		return
	}
	u.stop()
	if u.p != nil && u.fail(u.p.flush()) {
		return
	}
	out := u.s.Output
	u.status(tr("Loading", "Открытие", "打开") + "  " + path)
	var pending *Project
	u.work(func(ctx context.Context) (func() error, error) {
		p, err := openProject(ctx, u.engine.root(), path, out)
		pending = p
		return func() error {
			u.stop()
			if u.p != nil {
				u.p.Source.audio.close()
			}
			u.wave = [2]waveView{}
			u.p = p
			u.s.File = path
			u.batchPage = false
			set(u.h, filepath.Base(path)+"   •   RVC Editor")
			u.layout()
			return nil
		}, err
	}, func() {
		if pending != nil {
			pending.Source.audio.close()
		}
	})
}
func (u *window) run() {
	p := u.p
	if p == nil || u.cancel != nil || u.fail(u.read()) {
		return
	}
	l, r := p.selection()
	if r == l {
		if len(p.Parts) > 0 && !u.ask(tr("Convert the entire file?", "Обработать весь файл?", "转换整个文件？")) {
			return
		}
		l, r = 0, p.n()
	}
	s, mode, keep, a := u.s, p.Mode, preserve(), p.Source.audio
	u.status(fmt.Sprintf("RVC   •   %s    %s    [%s]    %.2f s", s.Model, s.Method, mode, float64(r-l)/float64(a.Rate)))
	u.work(func(ctx context.Context) (func() error, error) {
		data, info, err := u.engine.segment(ctx, s.Params, a, l, r, mode)
		return func() error {
			u.status(info)
			u.stop()
			if e := p.add(l, r, data, Version{Params: s.Params, Mode: mode}, s, keep); e != nil {
				return e
			}
			return p.commit(true)
		}, err
	})
}
func (u *window) folderRun(multi bool) {
	if u.cancel != nil || u.fail(u.read()) {
		return
	}
	var v map[string]Params
	if multi {
		v = map[string]Params{}
		for i := 1; i <= 12; i++ {
			k := fmt.Sprint("F", i)
			p, ok := u.presets[k]
			if !ok || u.excluded[i] {
				continue
			}
			p.Model = u.s.Model
			p.Index = u.s.Index
			p.Pitch = u.s.Pitch
			p.Format = u.s.Format
			v[k] = p
		}
	}
	list, err := jobs(u.s, v)
	if u.fail(err) {
		return
	}
	for _, j := range list {
		if _, e := os.Stat(j.out); e == nil {
			if !u.ask(tr("Replace existing outputs?", "Заменить существующие результаты?", "覆盖已有结果？") + "\n" + u.s.Output) {
				return
			}
			break
		}
	}
	u.work(func(ctx context.Context) (func() error, error) {
		count := 0
		return nil, u.engine.batch(ctx, list, func(msg string) {
			count++
			pct := max(3, (count-1)*100/len(list))
			u.post(func() { u.progress = pct; u.status(msg) })
		})
	})
}
func (u *window) preset(k string) {
	if u.cancel != nil || u.fail(u.read()) {
		return
	}
	p, ok := u.presets[k]
	if !ok {
		u.status(k + " —")
		return
	}
	u.s.Params = u.s.preset(p)
	u.populate()
	u.refresh()
	u.status(k + "    " + p.Method)
	if !u.batchPage {
		u.run()
	}
}
func (u *window) action(k string) {
	defer u.invalidate()
	p := u.p
	switch k {
	case "log":
		lines := u.log[max(0, len(u.log)-12):]
		u.dialog(strings.Join(lines, "\n"), 0)
		return
	case "cancel":
		if u.cancel != nil {
			u.cancel()
		}
		return
	case "play":
		if u.player.h != 0 {
			u.stop()
		} else {
			u.play()
		}
		return
	case "editor", "batch", "variants":
		if u.batchPage && u.fail(u.read()) {
			return
		}
		u.multiPage = k == "variants"
		u.stop()
		u.batchPage = k != "editor"
		u.layout()
		return
	case "loadModel":
		u.s.LoadModel = !u.s.LoadModel
		return
	case "loadPitch":
		u.s.LoadPitch = !u.s.LoadPitch
		return
	case "loadF0":
		u.s.LoadF0 = !u.s.LoadF0
		return
	}
	if u.cancel != nil {
		return
	}
	switch k {
	case "refresh":
		if !u.fail(u.read()) {
			u.refresh()
		}
		return
	case "open":
		u.load(u.openFile())
		return
	case "showExport":
		if u.savedPath != "" {
			u.fail(showExport(u.savedPath))
		}
		return
	case "release":
		u.engine.Close()
		u.status(tr("RVC unloaded", "RVC выгружен", "已卸载 RVC"))
		return
	case "defaults":
		d := defaults()
		d.Model = u.s.Model
		d.Index = u.s.Index
		u.s.Params = d
		u.populate()
		return
	case "browsein", "browseout":
		u.folder(k[6:])
		return
	case "openin", "openout":
		path := u.values[k[4:]]
		if st, e := os.Stat(path); e == nil && st.IsDir() {
			w.ShellExecute(u.h, nil, str(path), nil, nil, w.SW_SHOW)
		}
		return
	case "folder", "multi":
		u.folderRun(k == "multi")
		return
	case "reset":
		if u.ask(tr("Reset all presets?", "Сбросить все пресеты?", "重置全部预设？")) {
			u.presets = defaultPresets()
			u.fail(saveJSON(filepath.Join(u.engine.Dir, "presets.json"), u.presets))
		}
		return
	}
	if strings.HasPrefix(k, "F") {
		if !u.fail(u.read()) {
			u.presets[k] = u.s.Params
			if !u.fail(saveJSON(filepath.Join(u.engine.Dir, "presets.json"), u.presets)) {
				u.status(k + "  ✓")
			}
		}
		return
	}
	if p == nil {
		if k == "run" || k == "save" {
			u.status(tr("Open audio first", "Сначала откройте аудиофайл", "请先打开音频"))
		}
		return
	}
	if k == "run" {
		u.run()
		return
	}
	if k == "save" {
		a := p.Result.audio
		if a.frames() == 0 {
			u.status(tr("No result", "Нет результата", "暂无结果"))
			return
		}
		path, err := saveWAVDialog(u.h, exportName(p.Path, u.s.Model))
		if !u.fail(err) && path != "" {
			u.exportResult(path)
		}
		return
	}
	if k == "copy" {
		u.copyResult()
		return
	}
	if k == "paste" {
		u.pasteResult()
		return
	}
	if k == "zoom" {
		u.stopMotion()
		p.Zoom = 1
		p.Offset = 0
		u.invalidate()
		return
	}
	if u.fail(u.read()) {
		return
	}
	u.stop()
	l, r := p.selection()
	g := p.at(p.Cursor)
	switch k {
	case "undo":
		u.fail(p.undo(-1))
		return
	case "redo":
		u.fail(p.undo(1))
		return
	case "mark":
		if r-l > 100 && p.Track == "result" && g != nil && g.Start < l && g.End > r {
			raw, _ := json.Marshal(g)
			var dup Part
			json.Unmarshal(raw, &dup)
			dup.ID = id()
			dup.Start = l
			dup.End = r
			p.Parts = append(p.Parts, &dup)
			p.activate(&dup, u.s, false)
			break
		}
		points := []int{p.Cursor}
		if r-l > 100 {
			points = []int{l, r}
		}
		for _, i := range points {
			if i > 0 && i < p.n() && !slices.Contains(p.Markers, i) {
				p.Markers = append(p.Markers, i)
			}
		}
		slices.Sort(p.Markers)
		u.fail(p.commit(false))
		return
	case "silence":
		if r-l <= 100 {
			u.status(tr("Select a region", "Выделите фрагмент", "请选择片段"))
			return
		}
		if u.fail(p.add(l, r, Audio{}, Version{Silent: true}, u.s, preserve())) {
			return
		}
	case "flat":
		if len(p.Parts) == 0 {
			return
		}
		old := p.Parts
		p.Parts = []*Part{}
		if u.fail(p.add(0, p.n(), p.Result.audio, Version{Pasted: true}, Settings{}, false)) {
			p.Parts = old
			return
		}
		p.Parts[0].HasBase = false
		p.Parts[0].Active = 0
		p.Parts[0].Files = p.Parts[0].Files[len(p.Parts[0].Files)-1:]
		p.Parts[0].Versions = p.Parts[0].Versions[len(p.Parts[0].Versions)-1:]
	case "delete":
		if g == nil {
			return
		}
		p.deleteVersion(g)
	case "+", "-":
		if g == nil {
			return
		}
		delta := 1
		if k == "-" {
			delta = -1
		}
		if l >= g.Start && r <= g.End && r > l && r-l < g.size() {
			g = &Part{ID: id(), Start: l, End: r, HasBase: true, Files: []string{base}, Versions: []*Version{nil}}
			p.Parts = append(p.Parts, g)
			p.activate(g, u.s, false)
		}
		for _, q := range p.Parts {
			if q == g || !preserve() && g.contains(q) {
				q.DB = min(60, max(-96, q.DB+delta))
			}
		}
	default:
		return
	}
	u.fail(p.commit(true))
	u.invalidate()
}
func (u *window) version(g *Part, i int, play bool) {
	if g == nil || i < 0 || i >= len(g.Files) || u.cancel != nil || u.fail(u.read()) {
		return
	}
	u.stop()
	g.Active = i
	u.p.activate(g, u.s, preserve())
	if !u.fail(u.p.commit(true)) && play {
		u.previewVersion(g)
	}
}
func (u *window) hotkey(k int, repeat bool) bool {
	if u.drop != nil {
		return u.listKey(k)
	}
	ctrl, shift := key(w.VK_CONTROL), key(w.VK_SHIFT)
	return u.editorKey(k, ctrl, shift, repeat)
}

func (u *window) editorKey(k int, ctrl, shift, repeat bool) bool {
	if u.field != "" {
		switch k {
		case w.VK_ESCAPE:
			u.finishEdit(false)
		case w.VK_RETURN:
			u.finishEdit(true)
		case w.VK_TAB:
			u.nextField(shift)
		default:
			return false
		}
		return true
	}
	if k == w.VK_ESCAPE {
		u.action("cancel")
		w.SetFocus(u.h)
		return true
	}
	if u.drag.kind != "" || u.slider.key != "" {
		return true
	}
	if k >= w.VK_F1 && k <= w.VK_F12 {
		n := k - w.VK_F1 + 1
		if ctrl && n <= 3 {
			u.action([]string{"loadModel", "loadPitch", "loadF0"}[n-1])
		} else {
			u.preset(fmt.Sprintf("F%d", n))
		}
		return true
	}
	if ctrl && k == 'O' {
		u.action("open")
		return true
	}
	if u.batchPage || u.p == nil || u.cancel != nil && k != 32 {
		return false
	}
	if repeat && (k == w.VK_SPACE || ctrl && (k == 'C' || k == 'V' || k == 'S')) {
		return true
	}
	p := u.p
	if ctrl {
		act := map[int]string{'C': "copy", 'V': "paste", 'S': "save", 'Z': "undo", 'Y': "redo"}[k]
		if shift && k == 'Z' {
			act = "redo"
		}
		if act == "" {
			return false
		}
		u.action(act)
		return true
	}
	if k >= 96 && k <= 105 {
		k -= 48
	}
	if k >= '0' && k <= '9' {
		g := p.at(p.Cursor)
		if g != nil {
			i := k - '0'
			if !g.HasBase {
				i--
			}
			u.version(g, i, true)
		}
		return true
	}
	if k == w.VK_LEFT || k == w.VK_RIGHT || k == w.VK_HOME || k == w.VK_END {
		u.navigate(k, shift)
		return true
	}
	act := map[int]string{'I': "mark", 'R': "run", 'L': "silence", 32: "play", 46: "delete", 187: "+", 107: "+", 189: "-", 109: "-"}[k]
	if act != "" {
		u.action(act)
		return true
	}
	return false
}

// During playback the arrows seek within the original audition range.
// Shift+arrows extend the selection without changing the insertion point.
func (u *window) navigate(k int, shift bool) {
	u.stopMotion()
	p := u.p
	pos := p.Cursor
	if k == w.VK_LEFT || k == w.VK_RIGHT {
		direction := 1
		if k == w.VK_LEFT {
			direction = -1
		}
		if u.player.h != 0 {
			play := &u.player
			seek := max(play.origin, min(play.end-1, play.position()+direction*p.rate()))
			u.playFrom(play.origin, seek, play.end)
			return
		}
		step := max(1, p.visible()/200)
		if shift {
			l, r := p.selection()
			if l == r {
				l, r = pos, pos
			}
			if direction < 0 {
				l = max(0, l-step)
				pos = l
			} else {
				r = min(p.n(), r+step)
				pos = r
			}
			p.A, p.B = &l, &r
		} else {
			pos = max(0, min(p.n()-1, pos+direction*step))
			p.Cursor = pos
			p.A, p.B = nil, nil
		}
	} else {
		l, r := p.selection()
		if l == r {
			if g := p.at(pos); g != nil {
				l, r = g.Start, g.End
			} else {
				l, r = 0, p.n()
			}
		}
		if k == w.VK_HOME {
			pos = l
			if pos == p.Cursor {
				pos = 0
			}
		} else {
			pos = r
			if pos == p.Cursor {
				pos = p.n()
			}
		}
		p.Cursor = pos
		if u.player.h != 0 {
			u.playFrom(pos, pos, u.player.end)
		}
	}
	if pos < p.Offset || pos > p.Offset+p.visible() {
		p.Offset = pos - p.visible()/2
		p.clamp()
	}
	u.invalidate()
}
