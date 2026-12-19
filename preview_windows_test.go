package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestResultBadgeKeepsClipEdgesAccessible(t *testing.T) {
	u := window{width: 948, height: 628, p: &Project{Source: peaks(tone(44100))}}
	u.p.Zoom = 1
	badge := u.trackBadges()[0]
	x := badge.x + badge.width/2
	frame := u.sample(x)
	for _, part := range []*Part{{Start: 0, End: frame}, {Start: frame, End: u.p.n()}} {
		u.p.Parts = []*Part{part}
		if u.barAt(x, badge.y) != nil || u.barAt(x, badge.y+badge.height+6) != part {
			t.Fatal("clip edge should remain draggable below R")
		}
	}
}

func TestPartHeaders(t *testing.T) {
	u := window{width: 948, height: 628, p: &Project{Source: peaks(tone(10000))}}
	u.p.Zoom = 1
	whole := &Part{End: u.p.n(), Files: []string{"a", "b"}, Versions: make([]*Version, 2)}
	outer := &Part{Start: 1000, End: 8000, Files: []string{"a", "b"}, Versions: make([]*Version, 2), Order: 1}
	inner := &Part{Start: 2000, End: 5000, Files: []string{base, "v"}, Versions: make([]*Version, 2), HasBase: true, Active: 1, Order: 2}
	single := &Part{Start: 8000, End: 9000, Files: []string{"a"}, Versions: make([]*Version, 1), Order: 3}
	u.p.Parts = []*Part{inner, single, outer, whole}
	s := &u.surface
	s.width, s.height, s.dpi = u.width, u.height, 96
	s.pixels = make([]uint32, s.width*s.height)
	check := func(row, frame, color int, part *Part) {
		t.Helper()
		x, y := u.x(frame), trackTop+1+row*barStep+barHeight/2
		if got := int(s.pixels[y*s.width+x]); got != color || u.barAt(x, y) != part {
			t.Fatalf("row %d frame %d: got #%06x, want #%06x and matching hit area", row, frame, got, color)
		}
	}
	u.drawPartHeaders()
	check(0, 1500, partNeutral, whole)
	check(1, 1500, partActive, outer)
	check(1, 3000, partNeutral, outer)
	check(2, 3000, partActive, inner)
	check(1, 8500, partNeutral, single)
	inner.Active = 0
	u.drawPartHeaders()
	check(1, 3000, partActive, outer)
	check(2, 3000, partNeutral, inner)
	// A partial clip filling the viewport at high zoom is still a partial clip.
	u.p.Zoom, u.p.Offset = 4, 3000
	u.drawPartHeaders()
	check(0, 4000, partNeutral, whole)
	check(1, 4000, partActive, outer)
}

func TestStudio(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := tone(44100 * 20)
	for i := range a.Data {
		x := float64(i) / 44100
		v := math.Sin(1.7*x)*math.Cos(2*x) + .45*math.Sin(x*3.1)
		a.Data[i] *= float32((.25 + math.Max(0, v+.25)*1.6) * (1 + .22*math.Sin(143*x) + .2*math.Cos(67*x)))
		// Include upper harmonics for the individual-sample preview.
		if x > 7 && x < 7.1 {
			a.Data[i] += float32(.48*math.Sin(x*2*math.Pi*2140) + .16*math.Sin(x*2*math.Pi*4280))
		}
		if v < -.28 {
			a.Data[i] *= .02
		}
	}
	stereo := Audio{Rate: a.Rate, Channels: 2, Data: make([]float32, 2*a.frames())}
	for i, v := range a.Data {
		stereo.Data[2*i] = v
		stereo.Data[2*i+1] = v
	}
	e := peaks(a)
	p := &Project{Source: peaks(stereo), Result: e}
	p.Path = "Studio Session (Vocals).wav"
	p.Track = "result"
	p.Mode = "F"
	p.Zoom = 1
	p.Markers = []int{172000, 518000}
	l, r := 518000, 625000
	p.A = &l
	p.B = &r
	p.Cursor = l
	p.Parts = []*Part{{Start: 0, End: a.frames(), Files: []string{"v1"}, Versions: []*Version{{Params: defaults()}}}, {Start: l, End: r, Files: []string{base, "v1", "v2"}, Versions: []*Version{nil, nil, nil}, HasBase: true, Active: 2}}
	for _, sz := range [][3]int{{1140, 720, 96}, {948, 628, 96}, {1024, 660, 120}, {1224, 800, 144}} {
		u := window{width: sz[0], height: sz[1], p: p, s: Settings{Params: defaults(), Blend: 60, LoadF0: true}, presets: defaultPresets()}
		u.s.Method = "mangio-crepe"
		u.s.Model = "Studio Voice.pth"
		u.names = []string{u.s.Model, "Aurora v2.pth", "Тенор.pth", "Echo 40k.pth", "Velvet.pth"}
		u.s.RecentModels = u.names
		u.s.Index = "logs/studio/added_IVF_Studio_v2.index"
		u.values = map[string]string{"in": "C:\\Audio\\Input", "out": "C:\\Audio\\Output"}
		u.populate()
		u.s.Device = tr("Speakers", "Динамики", "扬声器") + " (Realtek Audio)"
		u.message = tr("Ready", "Готово", "就绪")
		u.s.BatchMode = "F"
		u.scanDevices = func() []outputDevice {
			return []outputDevice{{Name: tr("Default device", "По умолчанию", "默认设备")}, {u.s.Device, "speakers", 1}, {tr("Headphones", "Наушники", "耳机") + " (USB Audio)", "usb", 2}}
		}
		u.files = 4
		u.dpi = sz[2]
		s := &u.surface
		s.initFonts(u.dpi)
		s.resize(s.px(u.width), s.px(u.height))
		for _, page := range []string{"editor", "device", "conversion", "multi", "detail", "samples", "empty"} {
			u.batchPage = page == "conversion" || page == "multi"
			u.multiPage = page == "multi"
			p.Offset, p.Zoom = 0, 1
			if page == "samples" || page == "detail" {
				frames := 3087
				if page == "samples" {
					frames = 50
				}
				p.Zoom = float64(p.n()) / float64(frames)
				p.Offset = 44100*7 + 1560
				if page == "detail" {
					p.Offset = 44100*6 + 2011
				}
			}
			if page == "empty" {
				u.p = nil
			}
			if page == "device" {
				u.openField("device")
			}
			u.draw()
			s.flush()
			if page == "detail" || page == "samples" {
				offset := p.Offset
				p.Offset += 27
				u.invalidateTracks()
				u.redraw()
				partial := slices.Clone(s.pixels)
				u.invalidate()
				u.redraw()
				if !slices.Equal(partial, s.pixels) {
					t.Fatalf("partial repaint differs on %s at %v", page, sz)
				}
				p.Offset = offset
				u.invalidateTracks()
				u.redraw()
			}
			u.dismissList()
			if !u.batchPage {
				if u.p != nil && (u.x(p.Offset) != 14 || u.x(p.Offset+p.visible()) != u.width-14) {
					t.Fatalf("tracks must use the full panel width on %v", sz)
				}
				for key, y := range map[string]int{"result": trackTop + 12, "source": u.bottom() - 12} {
					h := u.at(gutter+12, y)
					if h.key != key || h.width != h.height || h.width > 24 || h.x < gutter || h.y < trackTop || h.y+h.height > u.bottom() {
						t.Fatalf("expected a square %s badge at y=%d on %v, got %v", key, y, sz, h)
					}
					for _, y := range []int{trackTop - 1, h.y - 1, h.y + h.height} {
						if u.at(h.x, y).key != "" {
							t.Fatalf("badge captures clicks outside its bounds on %v at y=%d", sz, y)
						}
					}
				}
			}
			for _, h := range u.hits {
				if (h.key == "mode" || h.key == "batchMode") && h.width != h.height {
					t.Fatalf("channel button must be square: %v", h)
				}
				if h.x < 0 || h.y < 0 || h.width <= 0 || h.x+h.width > u.width || h.y+h.height > u.height {
					t.Fatalf("%v %v %v", sz, page, h)
				}
			}
			if dir := os.Getenv("RVC_PREVIEW"); dir != "" {
				must(t, os.MkdirAll(dir, 0755))
				img := image.NewRGBA(image.Rect(0, 0, s.width, s.height))
				for i, c := range s.pixels {
					img.Pix[i*4] = byte(c >> 16)
					img.Pix[i*4+1] = byte(c >> 8)
					img.Pix[i*4+2] = byte(c)
					img.Pix[i*4+3] = 255
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", page, u.width)))
				must(t, err)
				must(t, png.Encode(f, img))
				must(t, f.Close())
			}
		}
		s.close()
	}
}

func TestEditorActions(t *testing.T) {
	dir := t.TempDir()
	a := tone(44100)
	src := filepath.Join(dir, "edit.wav")
	must(t, writeWAV(src, a, 0, a.frames(), "F", false))
	p, err := openProject(t.Context(), "", src, dir)
	must(t, err)
	u := window{width: 1140, height: 720, p: p, s: Settings{Params: defaults(), Input: dir, Output: dir}}
	u.values = map[string]string{"in": dir, "out": dir}
	u.populate()
	l, r := 4000, 16000
	p.A = &l
	p.B = &r
	p.Cursor = l
	u.action("mark")
	if len(p.Markers) != 2 {
		t.Fatal("markers")
	}
	u.action("silence")
	if len(p.Parts) != 1 || p.Parts[0].Files[0] != silent {
		t.Fatal("mute")
	}
	u.action("undo")
	if len(p.Parts) != 0 {
		t.Fatal("undo")
	}
	u.action("redo")
	if len(p.Parts) != 1 {
		t.Fatal("redo")
	}
	must(t, p.add(l, r, a, Version{}, u.s, true))
	must(t, p.commit(true))
	u.action("copy")
	p.Cursor = 24000
	u.action("paste")
	if p.Result.audio.Data[24200] != p.Result.audio.Data[l+200] {
		t.Fatal("paste")
	}
	u.action("flat")
	if len(p.Parts) != 1 || p.Parts[0].size() != p.n() {
		t.Fatal("flatten")
	}
	must(t, p.flush())
	mix, err := readWAV(filepath.Join(p.Dir, "result.wav"))
	must(t, err)
	if mix.Data[24200] != p.Result.audio.Data[24200] {
		t.Fatal("result cache")
	}
	u.action("batch")
	u.slider = hit{key: "slide:pitch", x: 0, width: 110}
	u.slide(80)
	u.slider = hit{}
	u.action("editor")
	if u.s.Pitch != 12 {
		t.Fatal(u.s.Pitch)
	}
}

// Optional device test uses digital silence and leaves the system volume alone.
func TestWinMM(t *testing.T) {
	if os.Getenv("RVC_TEST") != "1" || len(devices()) < 2 {
		t.Skip("requires a Windows output device")
	}
	devs := devices()
	countIDs := 0
	for _, d := range devs {
		if d.ID != "" {
			countIDs++
		}
	}
	t.Logf("Outputs: %d, endpoint IDs: %d", len(devs)-1, countIDs)
	var p player
	defer p.stop()
	a := Audio{Rate: 44100, Channels: 1, Data: make([]float32, 13230)}
	must(t, p.play(a, 0, a.frames(), devs[1].Number, "M"))
	deadline := time.Now().Add(3 * time.Second)
	for p.h != 0 {
		if time.Now().After(deadline) {
			t.Fatal("playback timeout")
		}
		time.Sleep(15 * time.Millisecond)
		must(t, p.fill())
	}
}
