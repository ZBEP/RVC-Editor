package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	w "github.com/lxn/win"
)

func testEditor(t *testing.T, a Audio) *window {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "transport.wav")
	must(t, writeWAV(path, a, 0, a.frames(), "M", false))
	p, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	u := &window{p: p, width: 1140, height: 720, s: Settings{Params: defaults(), Input: dir, Output: dir}}
	u.values = map[string]string{"in": dir, "out": dir}
	u.populate()
	t.Cleanup(func() { u.stop(); p.Source.audio.close() })
	return u
}

func TestEditCursor(t *testing.T) {
	u := testEditor(t, tone(44100))
	p := u.p
	cursor := 18672
	for _, pos := range []int{0, cursor, 41000, p.n()} {
		p.Cursor = pos
		l, r := 22001, 1327
		p.A, p.B = &l, &r
		if start, end := p.playRange(); start != r || end != l || p.Cursor != pos {
			t.Fatal("selection", start, end, pos)
		}
		p.A, p.B = nil, nil
		if start, end := p.playRange(); start != pos || end != p.n() {
			t.Fatal("cursor", start, end, pos)
		}
	}
	u.action("play")
	if u.player.h != 0 || p.Cursor != p.n() {
		t.Fatal("wrapped to beginning at EOF")
	}
	p.Cursor = cursor
	u.editorKey(w.VK_LEFT, false, true, false)
	u.editorKey(w.VK_RIGHT, false, true, false)
	if l, r := p.selection(); l >= cursor || r <= cursor || p.Cursor != cursor {
		t.Fatal("shift selection", l, r, p.Cursor)
	}
	pl := player{audio: p.Source.audio, start: 5000, lastPos: 5000, next: 15500, end: 20000}
	for _, tc := range [][3]uint32{{2, 400, 5400}, {1, 100, 9410}, {4, 10000, 10000}, {2, 0, 10000}, {2, 0xffffffff, 10000}, {2, 19000, 10000}, {2, 6444, 11444}} {
		if pl.reportPosition(tc[0], tc[1]) != int(tc[2]) {
			t.Fatal("driver position", tc, pl.lastPos)
		}
	}
}

func TestClipboardPosition(t *testing.T) {
	u := testEditor(t, tone(44100))
	p := u.p
	// Put a different signal on the result track, then copy with S active.
	data := tone(p.n())
	for i := range data.Data {
		data.Data[i] = float32(i%997-500) / 2048
	}
	must(t, p.add(0, p.n(), data, Version{}, u.s, true))
	must(t, p.commit(true))
	p.Track = "source"
	l, r := 4501, 12023
	p.A, p.B = &r, &l
	start := 10000
	p.Cursor = start
	before := slices.Clone(p.Result.audio.Data)
	u.editorKey('C', true, false, false)
	if !slices.Equal(u.clip.Data, before[l:r]) || p.Cursor != start {
		t.Fatal("copy incorrect")
	}
	u.editorKey('V', true, false, false)
	want := slices.Clone(before)
	copy(want[start:], before[l:r])
	if !slices.Equal(want, p.Result.audio.Data) || p.Cursor != start || p.Track != "result" {
		t.Fatal("paste affected samples outside target")
	}
	if a, b := p.selection(); a != l || b != r {
		t.Fatal("selection changed")
	}
	at := p.history.Position
	u.editorKey('V', true, false, true)
	if p.history.Position != at {
		t.Fatal("auto-repeat pasted twice")
	}
	u.editorKey('Z', true, false, false)
	if !slices.Equal(before, p.Result.audio.Data) || p.Cursor != start {
		t.Fatal("undo")
	}
	u.editorKey('Y', true, false, false)
	if !slices.Equal(want, p.Result.audio.Data) || p.Cursor != start {
		t.Fatal("redo")
	}
	p.Cursor = p.n() - 333
	u.editorKey('V', true, false, false)
	copy(want[p.Cursor:], before[l:r])
	if !slices.Equal(want, p.Result.audio.Data) || !slices.Equal(u.clip.Data, before[l:r]) {
		t.Fatal("truncated paste corrupted clipboard")
	}
	g := p.at(p.Cursor)
	if g.Start != p.Cursor || g.End != p.n() || g.Versions[g.Active].WavEnd != p.n() {
		t.Fatal("wrong clipped metadata")
	}
	must(t, p.flush())
	restored, err := openProject(t.Context(), "", p.Path, u.s.Output)
	must(t, err)
	if !slices.Equal(restored.Result.audio.Data, want) || restored.Cursor != p.Cursor {
		t.Fatal("reopened project")
	}
	p.Cursor = p.n()
	at = p.history.Position
	u.action("paste")
	if p.history.Position != at || p.Cursor != p.n() {
		t.Fatal("paste at EOF")
	}
}

func TestSparseClipboard(t *testing.T) {
	a := newMix(48000, 6*3600*48000)
	start := a.frames() - maxResidentSamples - 4*pageFrames + 27
	pos := a.frames() - pageFrames - 9
	for i := range 79 {
		dst, _ := a.page(pos+i, pos+i+1, true)
		dst[0] = float32(i+1) / 100
	}
	copy := a.copyMix(start, a.frames())
	if copy.mix == nil || !copy.mix.empty(0, maxResidentSamples) {
		t.Fatal("copied silence allocated pages")
	}
	region, err := copy.rangeAudio(pos-start, pos-start+79, &audioBuffer{})
	must(t, err)
	for i, x := range region.Data {
		if x != float32(i+1)/100 {
			t.Fatal("cross-page copy", i, x)
		}
	}
}

func TestClipboardRate(t *testing.T) {
	if os.Getenv("RVC_TEST") != "1" {
		t.Skip("requires ffmpeg")
	}
	dir, err := os.Getwd()
	must(t, err)
	src := tone(44100)
	clip, err := resampleClip(t.Context(), filepath.Dir(dir), src, 48000)
	must(t, err)
	defer clip.close()
	if clip.frames() != 48000 || clip.Rate != 48000 || src.frames() != 44100 {
		t.Fatal("wrong duration", clip.frames(), clip.Rate)
	}
}

// Only silence is sent to WinMM, including the paste and the preview.
func TestTransportWinMM(t *testing.T) {
	if os.Getenv("RVC_TEST") != "1" || len(devices()) < 2 {
		t.Skip("requires a Windows output device")
	}
	a := Audio{Rate: 44100, Channels: 1, Data: make([]float32, 3*44100)}
	u := testEditor(t, a)
	p := u.p
	must(t, p.add(0, p.n(), Audio{}, Version{Silent: true}, u.s, true))
	must(t, p.commit(true))
	cursor := 99000
	p.Cursor = cursor
	l, r := 2001, 90000
	p.A, p.B = &r, &l
	check := func() {
		t.Helper()
		if p.Cursor != cursor || *p.A != r || *p.B != l {
			t.Fatal("moved insertion point or selection", p.Cursor)
		}
	}
	u.editorKey(w.VK_SPACE, false, false, false)
	if u.player.h == 0 || u.player.start != l || u.player.end != r {
		t.Fatal("play range")
	}
	u.editorKey(w.VK_SPACE, false, false, true)
	if u.player.h == 0 {
		t.Fatal("held space toggled")
	}
	time.Sleep(95 * time.Millisecond)
	must(t, u.player.fill())
	pos := u.player.position()
	t.Log("edit cursor", cursor, "playhead", pos)
	if pos <= l || pos >= r {
		t.Fatal("no playback progress")
	}
	u.editorKey('C', true, false, false)
	if u.player.h == 0 || u.clip.frames() != r-l {
		t.Fatal("copy stopped playback")
	}
	u.click(hit{key: "play"}, false)
	if u.player.h != 0 {
		t.Fatal("button did not stop")
	}
	check()
	u.click(hit{key: "play"}, false)
	if u.player.start != l || u.player.end != r {
		t.Fatal("restart selection")
	}
	u.navigate(w.VK_RIGHT, false)
	check()
	if u.player.start < l+p.rate() || u.player.origin != l || u.player.end != r {
		t.Fatal("seek escaped selection")
	}
	u.restartPlayback()
	check()
	u.editorKey(w.VK_SPACE, false, false, false)
	check()
	u.editorKey('V', true, false, false)
	if part := p.at(cursor); part.Start != cursor || part.End != p.n() {
		t.Fatal("paste after pause")
	}
	check()
	p.A, p.B = nil, nil
	u.action("play")
	if u.player.start != cursor {
		t.Fatal("cursor playback")
	}
	u.action("play")
	if p.Cursor != cursor {
		t.Fatal("cursor changed")
	}
	u.playFrom(500, 500, 3100)
	deadline := time.Now().Add(3 * time.Second)
	for u.player.h != 0 {
		if time.Now().After(deadline) {
			t.Fatal("playback timeout")
		}
		time.Sleep(15 * time.Millisecond)
		must(t, u.player.fill())
	}
	if p.Cursor != cursor {
		t.Fatal("end changed cursor")
	}

	// Clicking or selecting in either waveform must not change the live transport.
	u.playFrom(l, l, r)
	playing := u.player.h
	if playing == 0 {
		t.Fatal("did not start playback")
	}
	for _, tc := range []struct {
		track, mode string
		y           int
	}{
		{"source", p.Mode, u.middle() + 40},
		{"result", "M", u.middle() - 40},
		{"source", p.Mode, u.middle() + 40},
	} {
		x := u.x(40000)
		u.mouse(w.WM_LBUTTONDOWN, x, tc.y)
		u.mouse(w.WM_LBUTTONUP, x, tc.y)
		if p.Track != tc.track || p.Cursor != u.sample(x) {
			t.Fatalf("click did not update the edit cursor/track: %d / %s", p.Cursor, p.Track)
		}
		if u.player.h != playing || u.player.origin != l || u.player.start != l || u.player.end != r || u.player.mode != tc.mode {
			t.Fatalf("click on %s interrupted or reset the transport", tc.track)
		}
	}
	x, y := u.x(25000), u.middle()-40
	u.mouse(w.WM_LBUTTONDOWN, x, y)
	u.mouse(w.WM_MOUSEMOVE, x+40, y)
	u.mouse(w.WM_LBUTTONUP, x+40, y)
	if a, b := p.selection(); a != u.sample(x) || b != u.sample(x+40) || u.player.h != playing || u.player.origin != l || u.player.end != r {
		t.Fatal("drag selection changed the live playback range")
	}
	if &u.player.audio.Data[0] != &p.Result.audio.Data[0] {
		t.Fatal("did not switch the transport to the result audio")
	}
	u.mouse(w.WM_RBUTTONDOWN, x, y)
	if u.player.h == 0 || u.player.start != u.sample(x) || u.player.end != p.n() {
		t.Fatal("explicit right-click playback did not seek")
	}
}
