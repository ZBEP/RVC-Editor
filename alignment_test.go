package main

import (
	"math"
	"path/filepath"
	"testing"
)

// Check every frame of the assembled project, including the two samples on
// either side of the selection. Account for the 16-bit part WAV on disk.
func verifyPlacement(t *testing.T, source, clip Audio, start, end int) {
	t.Helper()
	if clip.frames() != end-start || source.Rate != clip.Rate || clip.Channels != 1 {
		t.Fatal("unexpected clip format")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "source.wav")
	must(t, writeWAV(path, source, 0, source.frames(), "F", false))
	project, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	base := tone(source.frames())
	base.Rate = source.Rate
	for i := range base.Data {
		base.Data[i] = 0.125
	}
	must(t, project.add(0, source.frames(), base, Version{}, Settings{}, true))
	must(t, project.commit(true))
	must(t, project.add(start, end, clip, Version{Mode: "M"}, Settings{}, true))
	must(t, project.commit(true))
	must(t, project.flush())
	restored, err := openProject(t.Context(), "", path, dir)
	must(t, err)
	for _, p := range []*Project{project, restored} {
		if p.Result.audio.frames() != source.frames() {
			t.Fatal("track length changed")
		}
		for i, v := range p.Result.audio.Data {
			want := base.Data[i]
			if i >= start && i < end {
				want = float32(max(-32768, min(32767, math.Round(float64(clip.Data[i-start])*32768))) / 32768)
			}
			if v != want {
				t.Fatalf("frame %d: got %f, expected %f", i, v, want)
			}
		}
		// With blending on, both seam samples must still match the old track.
		p.Parts[1].Blend = 30
		for curve := range 2 {
			p.Parts[1].Curve = curve
			mix, err := p.render()
			must(t, err)
			for i, v := range mix.audio.Data {
				if (i <= start || i >= end-1) && v != base.Data[i] {
					t.Fatalf("seam at %d: %f", i, v)
				}
			}
		}
	}
}

func TestPlacement(t *testing.T) {
	for _, rate := range []int{44100, 48000, 96000} {
		source := tone(90000)
		source.Rate = rate
		for _, span := range [][2]int{{0, 44767}, {10451, 67339}, {55443, 90000}} {
			start, end := span[0], span[1]
			clip := Audio{Rate: rate, Channels: 1, Data: make([]float32, end-start)}
			for _, i := range []int{0, 1, 1226, (end - start) / 2, end - start - 2, end - start - 1} {
				clip.Data[i] = float32(i+1) / 100000
			}
			verifyPlacement(t, source, clip, start, end)
		}
	}
}

func checkRVCTiming(t *testing.T, e *Engine, p Params) {
	t.Helper()
	a := tone(44100 * 4)
	start, end := 10337, 146209
	pulses := [][2]int{{8213, 16822}, {42103, 56618}, {94483, 101388}, {111014, 122251}}
	for i := range a.Data {
		on := false
		for _, pulse := range pulses {
			if i-start >= pulse[0] && i-start < pulse[1] {
				on = true
			}
		}
		if !on {
			a.Data[i] = 0
		}
	}
	p.Resample = 48000
	clip, _, err := e.segment(t.Context(), p, a, start, end, "M")
	must(t, err)
	verifyPlacement(t, a, clip, start, end)
	// Neural synthesis changes phase. Locate bursts by energy, not by comparing
	// individual waveform samples with the unconverted tone.
	sums := make([]float64, clip.frames()+1)
	for i, v := range clip.Data {
		sums[i+1] = sums[i] + float64(v*v)
	}
	best, lag := 0.0, 0
	for shift := -4410; shift <= 4410; shift++ {
		score := 0.0
		for _, pulse := range pulses {
			score += sums[pulse[1]+shift] - sums[pulse[0]+shift]
		}
		if score > best {
			best, lag = score, shift
		}
	}
	t.Logf("RVC burst energy overlap %.1f%%, best envelope offset %.2f ms", 100*best/sums[len(sums)-1], float64(lag)/44.1)
	if best == 0 || math.Abs(float64(lag)) > 1764 || best < sums[len(sums)-1]*.70 {
		t.Error("RVC bursts misaligned")
	}
}
