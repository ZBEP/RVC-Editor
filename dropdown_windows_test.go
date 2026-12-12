package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	w "github.com/lxn/win"
)

func stereoFixture() Audio {
	a := Audio{Rate: 44100, Channels: 2, Data: make([]float32, 2*44100*2)}
	for i := range a.frames() {
		a.Data[2*i] = float32(.25 * math.Sin(float64(i)*2*math.Pi*202/44100))
		a.Data[2*i+1] = float32(.625 * math.Sin(float64(i)*2*math.Pi*333/44100))
	}
	return a
}
func TestHeadphones(t *testing.T) {
	u := window{width: 1000, height: 700}
	def := outputDevice{Name: "Default"}
	speakers := outputDevice{"Speakers", "a", 1}
	phones := outputDevice{"Headphones", "b", 2}
	scans := 0
	u.scanDevices = func() []outputDevice {
		scans++
		switch scans {
		case 1:
			return []outputDevice{def, speakers}
		case 2:
			return []outputDevice{def, speakers, phones}
		case 3:
			phones.Number = 1
			speakers.Number = 2
			return []outputDevice{def, phones, speakers}
		default:
			return []outputDevice{def, speakers}
		}
	}
	h := hit{"device", 720, 59, 170, 35}
	u.click(h, false)
	if len(u.drop.items) != 2 || u.drop.box.y <= h.y+h.height || u.drop.box.x+u.drop.box.width > u.width {
		t.Fatal(u.drop)
	}
	u.listKey(w.VK_ESCAPE)
	u.cancel = func() {} // Output remains selectable during conversion.
	u.click(h, false)
	if len(u.drop.items) != 3 {
		t.Fatal("did not rescan on open")
	}
	d := u.drop
	x, y := d.box.x+54, d.box.y+rowHeight*2+10
	u.listMouse(w.WM_LBUTTONDOWN, x, y)
	u.listMouse(w.WM_LBUTTONUP, x, y)
	if u.drop != nil || u.s.DeviceID != "b" {
		t.Fatal(u.s)
	}
	u.click(h, false)
	if u.drop.selected != 1 || u.devices[1].ID != "b" || u.devices[1].Number != 1 {
		t.Fatal("renumbered")
	}
	u.dismissList()
	u.click(h, false)
	if u.drop.selected != 0 || u.s.Device != def.Name || scans != 4 {
		t.Fatal("disconnected device fallback")
	}
}
func TestLists(t *testing.T) {
	u := window{width: 1024, height: 660}
	u.values = map[string]string{"hz": "0"}
	for i := range 40 {
		u.names = append(u.names, fmt.Sprintf("name%02d.pth", i))
	}
	u.indices = []string{"added_name34.index", "added_name39.index"}
	h := hit{"model", 143, 85, 775, 32}
	u.click(h, false)
	u.listKey(w.VK_END)
	if u.drop.first != 30 {
		t.Fatal(u.drop)
	}
	u.listKey(w.VK_ESCAPE)
	if u.s.Model != "" {
		t.Fatal("cancel changed selection")
	}
	u.click(h, false)
	u.listChar('3')
	u.listChar('4')
	u.listKey(w.VK_RETURN)
	if u.s.Model != "name34.pth" || u.s.Index != "added_name34.index" {
		t.Fatal(u.s)
	}
	h.key = "index"
	u.click(h, false)
	u.listKey(w.VK_HOME)
	u.listKey(w.VK_RETURN)
	if u.s.Index != "" {
		t.Fatal(u.s.Index)
	}
	h.key = "method"
	u.click(h, false)
	u.listKey(w.VK_END)
	u.listKey(w.VK_RETURN)
	if u.s.Method != "harvest" {
		t.Fatal(u.s.Method)
	}
	h = hit{"hz", 740, 520, 35, 28}
	u.click(h, false)
	if u.drop.box.y >= h.y {
		t.Fatal("popup must open above")
	}
	u.listKey(w.VK_HOME)
	u.listKey(w.VK_DOWN)
	u.listKey(w.VK_RETURN)
	if u.values["hz"] != "16000" {
		t.Fatal(u.values)
	}
}
func TestChannelSelection(t *testing.T) {
	a := stereoFixture()
	dir := t.TempDir()
	// Write a real two-channel fixture with distinct signals, not dual mono.
	path := filepath.Join(dir, "стерео.wav")
	must(t, writeWAV(path, a, 0, a.frames(), "F", true))
	writeStereoSamples(t, path, a)
	p, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	u := window{p: p, width: 1000, height: 660}
	u.s.BatchMode = "F"
	for i, mode := range channelModes {
		if i > 0 {
			u.click(hit{"mode", 14, 580, 30, 30}, false)
		}
		if u.drop != nil {
			t.Fatal("channel button opened a list")
		}
		if p.Mode != mode || p.Source.mode != mode || u.s.BatchMode != "F" {
			t.Fatal("routing", mode)
		}
		target := filepath.Join(dir, mode+".wav")
		must(t, prepareChannel(t.Context(), "", path, target, mode))
		out, err := readWAV(target)
		must(t, err)
		if out.Channels != 1 || out.frames() != a.frames() {
			t.Fatal(mode)
		}
		for j, v := range out.Data {
			l, r := a.Data[2*j], a.Data[2*j+1]
			want := []float32{(l + r) / 2, l, r}[i]
			if math.Abs(float64(v-want)) > .00002 || math.Abs(float64(p.Source.audio.sample(j, p.Mode)-want)) > 1e-6 {
				t.Fatalf("%s sample %d got %v want %v", mode, j, v, want)
			}
		}
		if v := p.Source.span(0, a.frames()); math.Abs(float64(v.hi-outPeak(out.Data))) > .00002 {
			t.Fatal("waveform", mode, v)
		}
		must(t, p.add(0, 2000, out, Version{Mode: p.Mode}, u.s, true))
		must(t, p.commit(true))
	}
	restored, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	if restored.Mode != "R" || restored.Source.mode != "R" {
		t.Fatal("mode not restored")
	}
	for i, v := range restored.Parts[0].Versions {
		if v.Mode != channelModes[i] {
			t.Fatal("version metadata", i, v)
		}
	}
	u.click(hit{"batchMode", 760, 200, 30, 30}, false)
	if u.drop != nil {
		t.Fatal("channel button opened a list")
	}
	if p.Mode != "R" || u.s.BatchMode != "L" {
		t.Fatal("batch selection leaked into editor")
	}
	u.click(hit{key: "mode"}, false)
	if p.Mode != "F" {
		t.Fatal("R must cycle back to F")
	}
	for _, want := range []string{"R", "F"} {
		u.click(hit{key: "batchMode"}, false)
		if u.s.BatchMode != want {
			t.Fatal("batch channel", u.s.BatchMode)
		}
	}
}
func outPeak(data []float32) float32 {
	var hi float32
	for _, v := range data {
		hi = max(hi, v)
	}
	return hi
}

func writeStereoSamples(t *testing.T, path string, a Audio) {
	t.Helper()
	buf, err := os.ReadFile(path)
	must(t, err)
	for i, v := range a.Data {
		n := int(math.Round(float64(v) * 8388608))
		pos := 44 + i*3
		buf[pos] = byte(n)
		buf[pos+1] = byte(n >> 8)
		buf[pos+2] = byte(n >> 16)
	}
	must(t, os.WriteFile(path, buf, 0600))
}
