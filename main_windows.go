package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	w "github.com/lxn/win"
)

var language, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()

func tr(en, ru, zh string) string {
	switch language & 1023 {
	case 25:
		return ru
	case 4:
		return zh
	}
	return en
}
func str(s string) *uint16 {
	v, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return v
}
func set(h w.HWND, s string) { w.SendMessage(h, w.WM_SETTEXT, 0, uintptr(unsafe.Pointer(str(s)))) }
func get(h w.HWND) string {
	b := make([]uint16, w.SendMessage(h, w.WM_GETTEXTLENGTH, 0, 0)+1)
	w.SendMessage(h, w.WM_GETTEXT, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])))
	return syscall.UTF16ToString(b)
}
func key(k int32) bool { return w.GetKeyState(k) < 0 }
func preserve() bool   { return w.GetKeyState(w.VK_CAPITAL)&1 == 0 }
func rect(x, y, r, b int) w.RECT {
	return w.RECT{Left: int32(x), Top: int32(y), Right: int32(r), Bottom: int32(b)}
}
func (u *window) dialog(text string, style uint32) int32 {
	return w.MessageBox(u.h, str(text), str("RVC Editor"), style)
}
func (u *window) ask(s string) bool { return u.dialog(s, w.MB_YESNO|w.MB_ICONQUESTION) == w.IDYES }
func (u *window) file(save bool) string {
	var buf [32768]uint16
	filter := "Audio\x00*.wav;*.mp3;*.flac;*.ogg;*.m4a;*.wma;*.aac\x00*.*\x00*.*\x00\x00"
	of := w.OPENFILENAME{HwndOwner: u.h, LpstrFile: &buf[0], NMaxFile: uint32(len(buf)), Flags: w.OFN_NOCHANGEDIR | w.OFN_EXPLORER | w.OFN_PATHMUSTEXIST}
	of.LStructSize = uint32(unsafe.Sizeof(of))
	if save {
		filter = "WAV • PCM 24-bit\x00*.wav\x00\x00"
		of.LpstrDefExt = str("wav")
		of.Flags |= w.OFN_OVERWRITEPROMPT
		of.LpstrInitialDir = str(u.p.Dir)
		name := strings.ReplaceAll(stem(u.p.Path), "_(Vocals)_(No Reverb)", "")
		if u.s.Model != "" {
			name = stem(u.s.Model) + " " + name
		} else {
			name += "_converted"
		}
		copy(buf[:], utf16.Encode([]rune(name+".wav")))
	} else {
		of.Flags |= w.OFN_FILEMUSTEXIST
		if u.s.File != "" {
			of.LpstrInitialDir = str(filepath.Dir(u.s.File))
		}
	}
	f := utf16.Encode([]rune(filter))
	of.LpstrFilter = &f[0]
	if save && w.GetSaveFileName(&of) || !save && w.GetOpenFileName(&of) {
		return syscall.UTF16ToString(buf[:])
	}
	return ""
}
func (u *window) folder(k string) {
	var path [32768]uint16
	info := w.BROWSEINFO{HwndOwner: u.h, UlFlags: 0x41, PszDisplayName: &path[0]}
	id := w.SHBrowseForFolder(&info)
	if id != 0 {
		defer w.CoTaskMemFree(id)
		if w.SHGetPathFromIDList(id, &path[0]) {
			u.values[k] = syscall.UTF16ToString(path[:])
			u.countFiles()
		}
	}
}

type window struct {
	surface surface
	h       w.HWND
	desk
	width, height      int
	engine             Engine
	s                  Settings
	presets            map[string]Params
	indices            []string
	p                  *Project
	player             player
	motion             viewMotion
	wheelHistory       wheelHistory
	versionWheel       int
	clip               Audio
	cancel             context.CancelFunc
	callbacks          chan func()
	closing, batchPage bool
	drag               drag
	log                []string
}

var ui window

const top = 107
const trackTop = top + 29

func (u *window) bottom() int { return u.height - 88 }
func (u *window) invalidate() {
	u.surface.dirty = true
	if u.h != 0 {
		w.InvalidateRect(u.h, nil, false)
	}
}
func (u *window) create() {
	u.values = map[string]string{}
	u.dpi = int(w.GetDpiForWindow(u.h))
	u.surface.initFonts(u.dpi)
	u.editBG = w.CreateBrushIndirect(&w.LOGBRUSH{LbColor: rgb(inputColor)})
	u.edit = w.CreateWindowEx(0, str("EDIT"), nil, w.WS_CHILD|w.ES_AUTOHSCROLL, 0, 0, 0, 0, u.h, 101, w.GetModuleHandle(nil), nil)
	w.SendMessage(u.edit, w.WM_SETFONT, uintptr(u.surface.fonts[body]), 0)
	u.refresh()
	u.populate()
	u.values["in"] = u.s.Input
	u.values["out"] = u.s.Output
	u.countFiles()
	u.status(tr("Ready", "Готово", "就绪"))
	u.layout()
}
func (u *window) refresh() {
	names, idx := models(u.engine.root())
	u.indices = idx
	u.names = names
	u.refreshDevices()
	if !slices.Contains(names, u.s.Model) && len(names) > 0 {
		u.s.Model = names[0]
		u.s.Index = bestIndex(u.s.Model, idx)
	}
	u.rememberModel()
}
func (u *window) populate() {
	s := u.s
	for k, v := range map[string]any{"pitch": s.Pitch, "rate": s.Rate, "protect": s.Protect, "rms": s.RMS, "filter": s.Filter, "hop": s.Hop, "hz": s.Resample} {
		u.values[k] = fmt.Sprint(v)
	}
}
func (u *window) read() error {
	u.finishEdit(true)
	s := u.s
	for k, v := range map[string]*int{"pitch": &s.Pitch, "filter": &s.Filter, "hop": &s.Hop, "hz": &s.Resample} {
		n, e := strconv.Atoi(strings.TrimSpace(u.values[k]))
		if e != nil {
			return fmt.Errorf("%s: %w", k, e)
		}
		*v = n
	}
	for k, v := range map[string]*float64{"rate": &s.Rate, "rms": &s.RMS, "protect": &s.Protect} {
		n, e := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(u.values[k]), ",", "."), 64)
		if e != nil || n != n {
			return fmt.Errorf("%s: invalid number", k)
		}
		*v = n
	}
	s.Input = strings.TrimSpace(u.values["in"])
	s.Output = strings.TrimSpace(u.values["out"])
	if s.Input == "" {
		s.Input = filepath.Join(u.engine.Dir, "input")
	}
	if s.Output == "" {
		s.Output = filepath.Join(u.engine.Dir, "output")
	}
	if err := s.validate(); err != nil {
		return err
	}
	u.s = s
	return nil
}
func (u *window) layout() {
	u.stopMotion()
	u.versionWheel = 0
	if u.dpi == 0 || u.h == 0 {
		return
	}
	u.dismissList()
	u.finishEdit(true)
	var r w.RECT
	w.GetClientRect(u.h, &r)
	u.width = units(int(r.Right), u.dpi)
	u.height = units(int(r.Bottom), u.dpi)
	u.invalidate()
}
func main() {
	runtime.LockOSThread()
	syscall.NewLazyDLL("user32.dll").NewProc("SetProcessDPIAware").Call()
	dc := w.GetDC(0)
	ui.dpi = int(w.GetDeviceCaps(dc, w.LOGPIXELSY))
	w.ReleaseDC(0, dc)

	w.CoInitializeEx(nil, 2)
	defer w.CoUninitialize()
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	var source string
	if len(os.Args) > 1 {
		source, _ = filepath.Abs(os.Args[1])
	}
	dir := filepath.Dir(exe)
	// Resolve relative project folders from app even if launched via a shortcut.
	if err = os.Chdir(dir); err != nil {
		ui.dialog(err.Error(), w.MB_ICONERROR)
		return
	}
	ui.engine.Dir = dir
	ui.callbacks = make(chan func(), 64)
	ui.s = Settings{Params: defaults(), Input: filepath.Join(dir, "input"), Output: filepath.Join(dir, "output")}
	if err = readJSON(filepath.Join(dir, "settings.json"), &ui.s); err == nil {
		err = readJSON(filepath.Join(dir, "presets.json"), &ui.presets)
	}
	if err != nil {
		ui.dialog(err.Error(), w.MB_ICONERROR)
		return
	}
	if ui.s.Index == "(no index)" {
		ui.s.Index = ""
	}
	if ui.presets == nil {
		ui.presets = defaultPresets()
	}
	wc := w.WNDCLASSEX{Style: w.CS_DBLCLKS | w.CS_HREDRAW | w.CS_VREDRAW, HInstance: w.GetModuleHandle(nil), LpszClassName: str("RVCEditorGo"), LpfnWndProc: syscall.NewCallback(proc), HCursor: w.LoadCursor(0, w.MAKEINTRESOURCE(w.IDC_ARROW))}
	wc.HIcon = w.LoadIcon(wc.HInstance, w.MAKEINTRESOURCE(1))
	wc.HIconSm = w.HICON(w.LoadImage(wc.HInstance, w.MAKEINTRESOURCE(1), w.IMAGE_ICON, w.GetSystemMetrics(w.SM_CXSMICON), w.GetSystemMetrics(w.SM_CYSMICON), w.LR_SHARED))
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if w.RegisterClassEx(&wc) == 0 {
		panic("RegisterClassEx")
	}
	width, height, x, y := 1140, 760, 50, 45
	fmt.Sscanf(ui.s.Geometry, "%dx%d+%d+%d", &width, &height, &x, &y)
	if width < 940 || height < 664 {
		width, height = 1140, 760
	}
	width = min(px(width, ui.dpi), int(w.GetSystemMetrics(0))-40)
	height = min(px(height, ui.dpi), int(w.GetSystemMetrics(1))-60)
	if x < 0 || x > int(w.GetSystemMetrics(0))-100 {
		x = 30
	}
	if y < 0 || y > int(w.GetSystemMetrics(1))-100 {
		y = 30
	}
	ui.h = w.CreateWindowEx(0, wc.LpszClassName, str("RVC Editor  •  Go"), w.WS_OVERLAPPEDWINDOW|w.WS_CLIPCHILDREN, int32(x), int32(y), int32(width), int32(height), 0, 0, wc.HInstance, nil)
	if ui.h == 0 {
		panic("CreateWindowEx")
	}
	dark := int32(1)
	syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute").Call(uintptr(ui.h), 20, uintptr(unsafe.Pointer(&dark)), 4)
	if ui.s.BatchMode != "L" && ui.s.BatchMode != "R" {
		ui.s.BatchMode = "F"
	}
	ui.create()
	w.DragAcceptFiles(ui.h, true)
	if ui.s.State == "zoomed" {
		w.ShowWindow(ui.h, w.SW_SHOWMAXIMIZED)
	} else {
		w.ShowWindow(ui.h, w.SW_SHOW)
	}
	w.UpdateWindow(ui.h)
	if source != "" {
		ui.load(source)
	} else if _, err = os.Stat(ui.s.File); err == nil {
		ui.load(ui.s.File)
	}
	var msg w.MSG
	for w.GetMessage(&msg, 0, 0, 0) > 0 {
		if msg.Message == w.WM_SYSKEYDOWN && msg.WParam == w.VK_DOWN && msg.HWnd == ui.h {
			if ui.drop == nil {
				if ui.batchPage {
					ui.openField("model")
				} else {
					ui.openField("device")
				}
			}
			continue
		}
		if msg.Message == w.WM_KEYDOWN && ui.hotkey(int(msg.WParam), msg.LParam&(1<<30) != 0) {
			continue
		}
		if msg.Message == w.WM_KEYDOWN && msg.WParam == w.VK_TAB && w.IsDialogMessage(ui.h, &msg) {
			continue
		}
		w.TranslateMessage(&msg)
		w.DispatchMessage(&msg)
	}
	ui.engine.Close()
	w.DeleteObject(w.HGDIOBJ(ui.editBG))
}
