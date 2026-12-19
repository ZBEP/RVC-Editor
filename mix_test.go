package main

import (
	"fmt"
	"math"
	"testing"
)

func flatBlendAudio(rate, frames int, value float32) Audio {
	a := newMix(rate, frames)
	for i := range a.Data {
		a.Data[i] = value
	}
	return a
}

func checkBlendSample(t *testing.T, mix Audio, i int, want float32) {
	t.Helper()
	got := mix.Data[i]
	if math.IsNaN(float64(got)) || math.Abs(float64(got-want)) > 2e-7 {
		t.Fatalf("sample %d: got %.9f, Python %.9f", i, got, want)
	}
}

func TestBlendPythonDurations(t *testing.T) {
	// Golden values from editor.py's _apply_version_data (original
	// _write_audio and _get_fade_curves, NumPy at 48 kHz), sampled
	// at offsets 0, 600, 1850 and the midpoint on a .25/.75 overlap.
	tests := []struct {
		frames, ms, curve int
		samples           [4]float32
	}{
		{4800, 0, 0, [4]float32{.75, .75, .75, .75}},
		{4800, 15, 0, [4]float32{.25, .667246222, .75, .75}},
		{4800, 30, 0, [4]float32{.25, .500208497, .75, .75}},
		{4800, 60, 0, [4]float32{.25, .500208497, .75, .75}},
		{4800, 120, 0, [4]float32{.25, .500208497, .75, .75}},
		{4800, 0, 1, [4]float32{.75, .75, .75, .75}},
		{4800, 15, 1, [4]float32{.25, .789061606, .75, .75}},
		{4800, 30, 1, [4]float32{.25, .707338214, .75, .75}},
		{4800, 60, 1, [4]float32{.25, .707338214, .75, .75}},
		{4800, 120, 1, [4]float32{.25, .707338214, .75, .75}},
		{24000, 0, 0, [4]float32{.75, .75, .75, .75}},
		{24000, 15, 0, [4]float32{.25, .667246222, .75, .75}},
		{24000, 30, 0, [4]float32{.25, .458478123, .75, .75}},
		{24000, 60, 0, [4]float32{.25, .354202837, .571292102, .75}},
		{24000, 120, 0, [4]float32{.25, .302092373, .410618156, .75}},
		{24000, 0, 1, [4]float32{.75, .75, .75, .75}},
		{24000, 15, 1, [4]float32{.25, .789061606, .75, .75}},
		{24000, 30, 1, [4]float32{.25, .655110717, .75, .75}},
		{24000, 60, 1, [4]float32{.25, .477883726, .767970800, .75}},
		{24000, 120, 1, [4]float32{.25, .368852317, .581433296, .75}},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%d_%dms_curve%d", tc.frames, tc.ms, tc.curve), func(t *testing.T) {
			mix := flatBlendAudio(48000, tc.frames, .25)
			wav := flatBlendAudio(mix.Rate, tc.frames, .75)
			p := &Part{End: tc.frames, Files: []string{"clip.wav"}, Versions: []*Version{{End: tc.frames}}, Blend: tc.ms, Curve: tc.curve}
			must(t, mix.applyPart(p, wav))
			for j, i := range []int{0, 600, 1850, tc.frames / 2} {
				checkBlendSample(t, mix, i, tc.samples[j])
				checkBlendSample(t, mix, tc.frames-1-i, tc.samples[j])
			}
		})
	}
}

func TestBlendChecksEachEdge(t *testing.T) {
	for _, tc := range []struct {
		name        string
		lo, hi      int
		signal      float32
		first, last float32
	}{
		{"left", 0, 100, -.25, -.25, .75},
		{"right", 300, 400, .25, .75, .25},
		{"middle", 100, 300, .25, .75, .75},
		{"threshold", 0, 400, .0001, .75, .75},
		{"no_overlap", 0, 0, 0, .75, .75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mix := newMix(48000, 402)
			mix.Data[0] = -.5 // a clip touching the new clip without overlap
			mix.Data[401] = .5
			for i := 1 + tc.lo; i < 1+tc.hi; i++ {
				mix.Data[i] = tc.signal
			}
			p := &Part{Start: 1, End: 401, Files: []string{"clip.wav"}, Versions: []*Version{{Start: 1, End: 401}}, Blend: 60}
			must(t, mix.applyPart(p, flatBlendAudio(mix.Rate, p.size(), .75)))
			checkBlendSample(t, mix, 0, -.5)
			checkBlendSample(t, mix, 1, tc.first)
			checkBlendSample(t, mix, 400, tc.last)
			checkBlendSample(t, mix, 401, .5)
		})
	}
}

func TestBlendMinimumLengths(t *testing.T) {
	for _, tc := range []struct {
		frames      int
		first, next float32
	}{
		{199, .75, .75},       // a hard cut below 200 samples
		{200, .25, .72368425}, // 15ms at 800 Hz is 12 samples, raised to 20
	} {
		mix := flatBlendAudio(800, tc.frames, .25)
		p := &Part{End: tc.frames, Files: []string{"clip.wav"}, Versions: []*Version{{End: tc.frames}}, Blend: 15}
		must(t, mix.applyPart(p, flatBlendAudio(mix.Rate, p.size(), .75)))
		checkBlendSample(t, mix, 0, tc.first)
		checkBlendSample(t, mix, 18, tc.next)
		checkBlendSample(t, mix, 19, .75)
		checkBlendSample(t, mix, tc.frames-1, tc.first)
	}
}

func TestBlendExpandedFragment(t *testing.T) {
	// The recorded WAV covers only samples [60,220) of the expanded
	// fragment. Its L/R fades have overlapping windows of 100 samples.
	for curve, samples := range [2][9]float32{
		{.25, .25, .5479798, .5530303, .572416, .5530303, .5479798, .25, .25},
		{.25, .25, .75217974, .7559462, .8291392, .75594616, .7521797, .25, .25},
	} {
		mix := flatBlendAudio(48000, 400, .25)
		v := &Version{Start: 60, End: 220, WavStart: 60, WavEnd: 220}
		p := &Part{End: 400, Files: []string{"clip.wav"}, Versions: []*Version{v}, Blend: 60, Curve: curve}
		must(t, mix.applyPart(p, flatBlendAudio(mix.Rate, 160, .75)))
		for j, i := range []int{59, 60, 119, 120, 139, 159, 160, 219, 220} {
			checkBlendSample(t, mix, i, samples[j])
		}
	}
}
