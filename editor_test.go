package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func tone(n int) Audio {
	a := Audio{Rate: 44100, Channels: 1, Data: make([]float32, n)}
	for i := range a.Data {
		a.Data[i] = float32(.25 * math.Sin(float64(i)*2*math.Pi*214/44100))
	}
	return a
}
func TestWave(t *testing.T) {
	a := Audio{Rate:44100,Channels:2,Data:[]float32{.25, -.25, .5, 0, -1, .75}}
	for mode, want := range map[string][]float32{"F": {0, .25, -.125}, "L": {.25, .5, -1}, "R": {-.25, 0, .75}} {
		for _, stereo := range []bool{false, true} {
			path := filepath.Join(t.TempDir(), "проверка.wav")
			must(t, writeWAV(path, a, 0, a.frames(), mode, stereo))
			got, e := readWAV(path)
			must(t, e)
			if (got.Channels == 2) != stereo || got.frames() != 3 {
				t.Fatal(got)
			}
			for i, v := range want {
				if got.sample(i, "F") != v {
					t.Fatal(mode, got)
				}
			}
		}
	}
}
func TestPeaks(t *testing.T) {
	a := tone(31999)
	e := peaks(a)
	for i := 0; i < a.frames()-2000; i += 37 {
		v := e.span(i, i+2000)
		b := a.Data[i : i+2000]
		if v.lo != slices.Min(b) || v.hi != slices.Max(b) {
			t.Fatal(i, v)
		}
	}
}
func TestAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test")
	must(t, os.WriteFile(path, []byte("before"), 0644))
	err := atomicWrite(path, func(w io.Writer) error { w.Write([]byte("after")); return io.ErrUnexpectedEOF })
	b, e := os.ReadFile(path)
	must(t, e)
	if err == nil || string(b) != "before" {
		t.Fatal(err, string(b))
	}
}
func TestProject(t *testing.T) {
	dir := t.TempDir()
	a := tone(44100)
	src := filepath.Join(dir, "тест.wav")
	must(t, writeWAV(src, a, 0, a.frames(), "F", false))
	load := func() *Project { p, err := openProject(context.Background(), "", src, dir); must(t, err); return p }
	p := load()
	s := Settings{Params: defaults(), Blend: 15, Curve: 1}
	must(t, p.add(0, p.n(), a, Version{Params: s.Params}, s, true))
	must(t, p.commit(true))
	orig := p.Result.audio.Data[8000]
	must(t, p.add(6000, 10000, Audio{}, Version{Silent: true}, s, true))
	must(t, p.commit(true))
	if p.Result.audio.Data[8000] != 0 || p.Result.audio.Data[6000] != p.Source.audio.Data[6000] {
		t.Fatal("crossfade")
	}
	must(t, p.add(0, p.n(), a, Version{}, s, true))
	must(t, p.commit(true))
	if p.Result.audio.Data[8000] != 0 {
		t.Fatal("nested part lost")
	}
	p.activate(p.Parts[0], s, false)
	must(t, p.commit(true))
	if p.Result.audio.Data[8000] != orig {
		t.Fatal("overwrite")
	}
	p = load()
	must(t, p.undo(-1))
	if p.Result.audio.Data[8000] != 0 {
		t.Fatal("undo")
	}
	p = load()
	must(t, p.undo(1))
	if p.Result.audio.Data[8000] != orig {
		t.Fatal("redo")
	}
	must(t, p.undo(-1))
	p.deleteVersion(p.Parts[1])
	must(t, p.commit(true))
	p = load()
	if len(p.Parts) != 1 || p.Result.audio.Data[8000] != orig {
		t.Fatal("delete")
	}
	p.deleteVersion(p.Parts[0])
	must(t, p.commit(true))
	must(t, p.undo(-1))
	if len(p.Parts[0].Files) != 2 {
		t.Fatal("restore")
	}
	p.Parts[0].Files[0] = "../test.wav"
	if _, e := p.render(); e == nil {
		t.Fatal("unsafe version path")
	}
}
func TestBatch(t *testing.T) {
	dir := t.TempDir()
	s := Settings{Params: defaults(), Input: dir, Output: dir, BatchMode: "R"}
	for _, name := range []string{"a.WAV", "b.mp3", "z.txt"} {
		must(t, os.WriteFile(filepath.Join(dir, name), nil, 0644))
	}
	list, e := jobs(s, nil)
	must(t, e)
	if len(list) != 2 || list[0].mode != "R" || filepath.Base(list[0].out) != "a_converted.wav" {
		t.Fatal(list)
	}
	list, e = jobs(s, defaultPresets())
	must(t, e)
	if len(list) != 22 || list[10].mode != "R" || filepath.Base(list[10].out) != "a_F11.wav" {
		t.Fatal(list)
	}
	must(t, os.WriteFile(filepath.Join(dir, "a.flac"), nil, 0644))
	if _, e = jobs(s, nil); e == nil {
		t.Fatal("duplicate output")
	}
}
func TestRVC(t *testing.T) {
	if os.Getenv("RVC_TEST") != "1" {
		t.Skip("set RVC_TEST=1 to run the installed RVC runtime")
	}
	dir, err := os.Getwd()
	must(t, err)
	e := Engine{Dir: dir}
	defer e.Close()
	p := defaults()
	must(t, readJSON(filepath.Join(dir, "settings.json"), &p))
	if p.Model == "" {
		t.Fatal("select a model first")
	}
	p.Method = "rmvpe"
	a := tone(3 * 44100)
	ctx := t.Context()
	for i := range 2 {
		start := time.Now()
		data, info, err := e.segment(ctx, p, a, 100, 88300, "F")
		must(t, err)
		t.Log(i, time.Since(start), data.frames(), info)
		if data.frames() != 88200 || data.Rate != a.Rate {
			t.Fatal("resample/trim")
		}
	}
	for _, method := range methods[1:] {
		v := p
		v.Method = method
		data, info, err := e.segment(ctx, v, a, 100, 88300, "F")
		must(t, err)
		t.Log(method, data.frames(), info)
		if data.frames() != 88200 {
			t.Fatal(method, "trim")
		}
	}
	checkRVCTiming(t, &e, p)
	stereo := stereoFixture()
	for _, mode := range channelModes {
		converted, _, err := e.segment(ctx, p, stereo, stereo.frames()-44100, stereo.frames(), mode)
		must(t, err)
		t.Log(mode, "end-of-file frames", converted.frames())
		if converted.frames() != 44100 {
			t.Errorf("%s: expected exactly 44100 frames", mode)
		}
	}
	temp := t.TempDir()
	in := filepath.Join(temp, "проверка.wav")
	must(t, writeWAV(in, a, 0, a.frames(), "F", false))
	var queue []job
	for _, f := range formats {
		p.Format = f
		queue = append(queue, job{p, in, filepath.Join(temp, "out."+f), "F"})
	}
	must(t, e.batch(ctx, queue, func(line string) { t.Log(line) }))
	for _, j := range queue {
		st, err := os.Stat(j.out)
		must(t, err)
		if j.Format == "wav" {
			result, err := readWAV(j.out)
			must(t, err)
			if result.frames() != 3*result.Rate {
				t.Fatal("wrong batch duration", result.frames(), result.Rate)
			}
		}
		if st.Size() <= 44 {
			t.Fatal(j.out)
		}
	}
	// Check actual channel isolation through RVC, including a non-integral
	// duration, explicit resampling and a completely silent channel.
	p.Format, p.Method, p.Resample = "wav", "mangio-crepe", 48000
	for i := range stereo.frames() {
		stereo.Data[2*i] = 0
	}
	const length = 44137
	for _, mode := range channelModes {
		clip, _, err := e.segment(ctx, p, stereo, stereo.frames()-length, stereo.frames(), mode)
		must(t, err)
		peak := outPeak(clip.Data)
		if clip.frames() != length || clip.Rate != stereo.Rate || (peak == 0) != (mode == "L") {
			t.Errorf("editor %s: %d frames at %d Hz, peak %f", mode, clip.frames(), clip.Rate, peak)
		}
	}
	source := filepath.Join(temp, "separate.wav")
	must(t, writeWAV(source, stereo, 0, stereo.frames(), "F", true))
	writeStereoSamples(t, source, stereo)
	queue = nil
	for _, mode := range channelModes {
		queue = append(queue, job{p, source, filepath.Join(temp, mode+".wav"), mode})
	}
	must(t, e.batch(ctx, queue, func(line string) { t.Log(line) }))
	for _, j := range queue {
		clip, err := readWAV(j.out)
		must(t, err)
		peak := outPeak(clip.Data)
		if clip.frames() != 96000 || clip.Rate != 48000 || (peak == 0) != (j.mode == "L") {
			t.Errorf("batch %s: %d frames at %d Hz, peak %f", j.mode, clip.frames(), clip.Rate, peak)
		}
	}
	timed, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	_, err = e.infer(timed, p, in, filepath.Join(temp, "timeout.wav"), 0)
	if !errors.Is(err, context.DeadlineExceeded) || e.cmd != nil {
		t.Fatal("cancel", err)
	}
}
func BenchmarkWaveform(b *testing.B) {
	a := peaks(tone(180 * 44100))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for x := range 1920 {
			v := a.span(x*a.audio.frames()/1920, (x+1)*a.audio.frames()/1920)
			if v.hi > 1 {
				b.Fatal(fmt.Sprint(v))
			}
		}
	}
}
