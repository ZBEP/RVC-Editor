package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestSignedWaveform(t *testing.T) {
	a := tone(1<<18 + 193)
	for i, x := range a.Data {
		a.Data[i] = x + .55
	}
	e := peaks(a)
	for _, n := range []int{1, 2, 111, 255, 256, 257, 4132, 16547, 122009, 204801} {
		for _, i := range []int{0, 1, 652, 8193, a.frames() - n} {
			b := e.span(i, i+n)
			want := peak{a.Data[i], a.Data[i]}
			for _, x := range a.Data[i : i+n] {
				want.add(x)
			}
			if b != want || b.lo <= 0 {
				t.Fatal(i, n, b, want)
			}
		}
	}
	var view waveView
	s := surface{width: 1024, height: 220, dpi: 96, pixels: make([]uint32, 1024*220)}
	for _, count := range []int{50, 511, 1024, 1764, 2048, 2049, 3087, 67538, 262144} {
		clear(s.pixels)
		must(t, view.prepare(e, 13, count, s.width))
		view.draw(&s, 0, 110, 100, blue, 0x9bdcff)
		for x := range s.width {
			painted := false
			for y := range s.height {
				if s.pixels[y*s.width+x] != 0 {
					if y >= 90 {
						t.Fatalf("spurious baseline fill at %d/%d (%d frames)", x, y, count)
					}
					painted = true
				}
			}
			if !painted {
				t.Fatalf("gap in waveform at %d (%d frames)", x, count)
			}
		}
	}
}

func TestOverviewTransients(t *testing.T) {
	a := Audio{Rate: 48000, Channels: 2, Data: make([]float32, 2*(1<<20+97))}
	for _, i := range []int{3, 65499, 234569, 778293, a.frames() - 1} {
		a.Data[i*2], a.Data[i*2+1] = 1, -1
	}
	indexes, err := buildPeaks(t.Context(), a)
	must(t, err)
	var v waveView
	for i, mode := range channelModes {
		e := envelope{audio: a, index: indexes[i], mode: mode}
		must(t, v.prepare(e, 3, a.frames()-3, 1920))
		peaks := 0
		for _, b := range v.bins {
			if b.hi == 1 || b.lo == -1 {
				peaks++
			}
		}
		if i == 0 && peaks != 0 || i != 0 && peaks != 5 {
			t.Fatal(mode, peaks)
		}
	}
}

// One second of real interleaved stereo repeated into an RF64 stream.
// Opt in because the file needs 6.22 GB of temporary space.
func TestSixHours(t *testing.T) {
	if os.Getenv("RVC_LONG") != "1" {
		t.Skip("set RVC_LONG=1 for the six-hour RF64 test")
	}
	const rate = 48000
	const frames = 6 * 3600 * rate
	const size = frames * 6
	dir := t.TempDir()
	path := filepath.Join(dir, "long.wav")
	f, err := os.Create(path)
	must(t, err)
	var h [80]byte
	copy(h[:], "RF64")
	le.PutUint32(h[4:], math.MaxUint32)
	copy(h[8:], "WAVEds64")
	le.PutUint32(h[16:], 28)
	le.PutUint64(h[20:], size+72)
	le.PutUint64(h[28:], size)
	le.PutUint64(h[36:], frames)
	copy(h[48:], "fmt ")
	le.PutUint32(h[52:], 16)
	le.PutUint16(h[56:], 1)
	le.PutUint16(h[58:], 2)
	le.PutUint32(h[60:], rate)
	le.PutUint32(h[64:], rate*6)
	le.PutUint16(h[68:], 6)
	le.PutUint16(h[70:], 24)
	copy(h[72:], "data")
	le.PutUint32(h[76:], math.MaxUint32)
	_, err = f.Write(h[:])
	must(t, err)
	raw := make([]byte, 6*rate)
	for i := range rate {
		for c, hz := range []int{214, 337} {
			n := int(math.Sin(2*math.Pi*float64(i*hz)/rate) * 4194304)
			off := i*6 + 3*c
			raw[off], raw[off+1], raw[off+2] = byte(n), byte(n>>8), byte(n>>16)
		}
	}
	for i := 0; i < 6*3600; i++ {
		_, err = f.Write(raw)
		must(t, err)
	}
	must(t, f.Close())
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	p, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	t.Log("open and index all three modes", time.Since(start))
	defer p.Source.audio.close()
	if p.n() != frames || len(p.Source.audio.Data) != 0 || p.Source.audio.disk == nil {
		t.Fatal("not streaming")
	}
	s := surface{width: 1920, height: 480, dpi: 96, pixels: make([]uint32, 1920*480)}
	var v waveView
	for _, count := range []int{frames, rate * 6, 3087, 50} {
		p.Zoom = float64(frames) / float64(count)
		p.Offset = frames - count
		p.clamp()
		start = time.Now()
		for i := range 90 {
			p.setMode(channelModes[i%3])
			offset := min(p.Offset, frames-p.visible()) - i%13
			if offset < 0 {
				offset = 0
			}
			must(t, v.prepare(p.Source, offset, p.visible(), s.width))
			v.draw(&s, 0, 240, 220, blue, 0x9bdcff)
		}
		t.Logf("%d visible frames, %s per 1920px track (including channel switch)", p.visible(), time.Since(start)/90)
	}
	p.setMode("L")
	must(t, v.prepare(p.Source, frames-50, 50, s.width))
	if len(v.points) != 50 {
		t.Fatal(len(v.points))
	}
	for i, x := range v.points {
		want := .5 * math.Sin(2*math.Pi*float64((rate-50+i)*214)/rate)
		if math.Abs(float64(x)-want) > 1e-6 {
			t.Fatal("bad sample near end", i, x, want)
		}
	}
	clip := filepath.Join(dir, "tail.wav")
	must(t, writeWAV(clip, p.Source.audio, frames-50, frames, "L", false))
	a, err := readWAV(clip)
	must(t, err)
	if a.frames() != 50 || math.Abs(float64(a.Data[12]-v.points[12])) > .00002 {
		t.Fatal("clip mismatch")
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(p)
	runtime.KeepAlive(v)
	runtime.KeepAlive(s)
	t.Logf("Go heap increase %.1f MiB (index, viewport and test surface)", float64(after.HeapAlloc-before.HeapAlloc)/(1<<20))
	if after.HeapAlloc > before.HeapAlloc+175<<20 {
		t.Fatal("excessive heap")
	}
	clipStart := frames - rate*2
	tail, err := p.Source.audio.rangeAudio(clipStart, frames, &audioBuffer{})
	must(t, err)
	must(t, p.add(clipStart, frames, tail, Version{Mode: "F"}, Settings{}, true))
	must(t, p.commit(true))
	mix := p.Result.audio
	if mix.mix == nil || !mix.mix.empty(0, clipStart-pageFrames) {
		t.Fatal("allocated silent result")
	}
	var result waveView
	must(t, result.prepare(p.Result, frames-50, 50, s.width))
	for i, x := range result.points {
		want := tail.sample(tail.frames()-50+i, "F")
		if math.Abs(float64(x-want)) > .00002 {
			t.Fatal("result at end", i, x, want)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(p)
	runtime.KeepAlive(v)
	runtime.KeepAlive(s)
	t.Logf("Go heap increase with a 2s part at the end %.1f MiB", float64(after.HeapAlloc-before.HeapAlloc)/(1<<20))
	if after.HeapAlloc > before.HeapAlloc+175<<20 {
		t.Fatal("long result allocation")
	}
}

func TestMixPages(t *testing.T) {
	// Compare the same edits on a contiguous track and a long track with gaps.
	const n = pageFrames*4 + 237
	const baseTime = pageFrames * 300
	small, large := newMix(48000, n), newMix(48000, baseTime+n)
	if large.mix == nil {
		t.Fatal("expected paged track")
	}
	for _, test := range []struct {
		l, r            int
		file            string
		db, fade, curve int
	}{
		{pageFrames - 301, pageFrames*2 + 3, "clip.wav", 0, 0, 0},
		{pageFrames - 42, pageFrames*2 + 190, "clip.wav", 2, 30, 1},
		{pageFrames*2 - 2400, pageFrames*2 + 8, base, -2, 15, 0},
		{pageFrames - 60, pageFrames + 90, silent, 0, 15, 0},
		{pageFrames * 4, n, "clip.wav", 1, 15, 0},
	} {
		var wav Audio
		if test.file == "clip.wav" {
			wav = tone(test.r - test.l)
			wav.Rate = 48000
		}
		for _, a := range []Audio{small, large} {
			shift := a.frames() - n
			g := &Part{Start: test.l + shift, End: test.r + shift, Files: []string{test.file}, Versions: []*Version{{Start: test.l + shift, End: test.r + shift}}, DB: test.db, Blend: test.fade, Curve: test.curve}
			must(t, a.applyPart(g, wav))
		}
		got, err := large.rangeAudio(baseTime, baseTime+n, &audioBuffer{})
		must(t, err)
		if !slices.Equal(got.Data, small.Data) {
			t.Fatal("page boundary changed mix", test)
		}
	}
	if !large.mix.empty(0, baseTime) || !large.hasSignal(baseTime, baseTime+n, 0) {
		t.Fatal("unexpected empty pages")
	}
	idx := peaks(large)
	var v waveView
	must(t, v.prepare(idx, large.frames()-50, 50, 1000))
	if !slices.Equal(v.points, small.Data[n-50:]) {
		t.Fatal("samples in final page")
	}
	path := filepath.Join(t.TempDir(), "result.wav")
	must(t, writeWAV(path, large, 0, large.frames(), "F", false))
	restored, err := openWAV(path, true)
	must(t, err)
	defer restored.close()
	part, err := restored.rangeAudio(baseTime-20, large.frames(), &audioBuffer{})
	must(t, err)
	for i, x := range part.Data {
		var want float32
		if i >= 20 {
			want = small.Data[i-20]
		}
		if math.Abs(float64(x-want)) > .00002 {
			t.Fatal("saved sample mismatch", i)
		}
	}
}
func TestClickAtSampleZoom(t *testing.T) {
	u := window{width: 1140, p: &Project{}}
	u.p.Source.audio = Audio{Channels: 2, Rate: 48000, disk: &pcmFile{frames: 6 * 3600 * 48000}}
	u.p.Zoom = float64(u.p.n()) / 50
	u.p.Offset = u.p.n() - 50
	for i := u.p.Offset; i < u.p.n(); i++ {
		if u.sample(u.x(i)) != i {
			t.Fatal("click did not pick the displayed sample", i)
		}
	}
}
