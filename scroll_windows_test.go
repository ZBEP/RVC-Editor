package main

import (
	"math"
	"slices"
	"testing"
	"time"
)

func scrollWindow() *window {
	p := &Project{}
	p.Source.audio = Audio{Rate: 48000, Channels: 2, disk: &pcmFile{frames: 6 * 3600 * 48000}}
	p.Zoom = 10
	p.Offset = 2 * p.visible()
	return &window{width: 1140, height: 720, p: p}
}

func TestSmoothScrolling(t *testing.T) {
	u := scrollWindow()
	p := u.p
	now := time.Unix(1, 0)
	start := p.Offset
	step := p.visible() * 3 / 100
	u.moveView(400, -120, false, now)
	if p.Offset != start {
		t.Fatal("wheel jumped")
	}
	last := start
	for i := 1; i <= int(motionDuration/frameInterval); i++ {
		u.advanceMotion(now.Add(time.Duration(i) * frameInterval))
		if p.Offset <= last || p.Offset > start+step {
			t.Fatal("non-monotonic", i, p.Offset)
		}
		last = p.Offset
	}
	if last != start+step || !u.motion.started.IsZero() {
		t.Fatal("incorrect distance or active timer", last)
	}
	// Two notches sent as fractional precision input, even during animation.
	now = now.Add(time.Second)
	for i := 0; i < 24; i++ {
		tick := now.Add(time.Duration(i) * time.Millisecond)
		u.moveView(400, 10, false, tick)
		if i == 15 {
			u.advanceMotion(tick)
			if p.Offset >= last {
				t.Fatal("precision input stalled")
			}
		}
	}
	u.advanceMotion(now.Add(time.Second))
	if p.Offset != start-step {
		t.Fatal("lost partial wheel input", p.Offset)
	}
	for _, dir := range []int{1, -1} {
		p.Offset = 2
		want := 0
		if dir < 0 {
			want = p.n() - p.visible()
			p.Offset = want - 2
		}
		u.moveView(400, dir*120, false, now)
		u.advanceMotion(now.Add(motionDuration))
		if p.Offset != want {
			t.Fatal("past boundary", p.Offset)
		}
	}
}

func TestZoomAnchorAndInterrupt(t *testing.T) {
	u := scrollWindow()
	now := time.Unix(1, 0)
	const x = 832
	anchor := u.sample(x)
	u.moveView(x, 120, true, now)
	for i := 1; i <= int(motionDuration/frameInterval); i++ {
		tick := now.Add(time.Duration(i) * frameInterval)
		u.advanceMotion(tick)
		if u.sample(x) != anchor {
			t.Fatal("moved anchor", i)
		}
	}
	if math.Abs(u.p.Zoom-12) > 1e-10 {
		t.Fatal(u.p.Zoom)
	}
	u.moveView(x, 120, true, now)
	u.advanceMotion(now.Add(30 * time.Millisecond))
	u.stopMotion()
	zoom, offset := u.p.Zoom, u.p.Offset
	u.advanceMotion(now.Add(time.Second))
	if zoom != u.p.Zoom || offset != u.p.Offset {
		t.Fatal("continued after interrupt")
	}
	u.p.Zoom = float64(u.p.n()) / 50
	u.moveView(x, 120, true, now)
	if !u.motion.started.IsZero() {
		t.Fatal("animation at zoom limit")
	}
}

func TestPanReversal(t *testing.T) {
	u := scrollWindow()
	now := time.Unix(1, 0)
	for i := range 6 {
		tick := now.Add(time.Duration(i) * 30 * time.Millisecond)
		u.moveView(400, -120, false, tick)
		u.advanceMotion(tick.Add(frameInterval))
	}
	reverse := now.Add(170 * time.Millisecond)
	here := u.p.Offset
	u.moveView(400, 120, false, reverse)
	u.advanceMotion(reverse.Add(frameInterval))
	if u.p.Offset >= here {
		t.Fatal("continued forward after reversing")
	}
	u.advanceMotion(reverse.Add(motionDuration))
	if here-u.p.Offset != u.p.visible()*3/100 {
		t.Fatal("reversal should start at fine speed")
	}
	u.moveView(400, 120, false, reverse.Add(time.Second))
	if u.motion.from-u.motion.target != float64(u.p.visible()*3/100) {
		t.Fatal("retained acceleration across pause")
	}
	u.stopMotion()
	u.p.Zoom = float64(u.p.n()) / 50
	start := u.p.Offset
	for i := range 24 {
		tick := now.Add(time.Duration(i) * 20 * time.Millisecond)
		u.moveView(400, 10, false, tick)
		u.advanceMotion(tick.Add(frameInterval))
	}
	if start-u.p.Offset != 3 {
		t.Fatalf("lost fractional input at sample zoom: %d", start-u.p.Offset)
	}
}

func TestOverlappingAudioWindows(t *testing.T) {
	a := stereoFixture()
	indexes, err := buildPeaks(t.Context(), a)
	must(t, err)
	var cached waveView
	for i, mode := range channelModes {
		e := envelope{audio: a, index: indexes[i], mode: mode}
		for _, q := range [][2]int{{0, 40000}, {397, 40000}, {95, 40000}, {25, 50000}, {1000, 100}, {1070, 100}, {1020, 150}, {300, 50}, {a.frames() - 50, 50}, {a.frames() - 59, 50}, {50000, 8020}, {50005, 7450}} {
			var fresh waveView
			must(t, cached.prepare(e, q[0], q[1], 1080))
			must(t, fresh.prepare(e, q[0], q[1], 1080))
			if !slices.Equal(cached.points, fresh.points) || !slices.Equal(cached.bins, fresh.bins) || !slices.Equal(cached.samples, fresh.samples) {
				t.Fatal("stale samples", mode, q)
			}
		}
	}
}
