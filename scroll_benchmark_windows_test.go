package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Time the same burst at 60 Hz. Eight wheel detents arrive 30 ms apart.
func TestWheelBurst(t *testing.T) {
	u := scrollWindow()
	p := u.p
	start := p.Offset
	now := time.Unix(1, 0)
	for i := 0; i <= 24; i++ {
		tick := now.Add(time.Duration(i) * 15 * time.Millisecond)
		u.advanceMotion(tick)
		if i < 16 && i%2 == 0 {
			u.moveView(400, -120, false, tick)
		}
		if i == 17 && (!u.motion.started.IsZero() || p.Offset-start < p.visible()/2 || p.Offset-start > p.visible()*72/100) {
			t.Fatal("fast burst too slow, too far or still moving")
		}
		if i == 14 || i == 17 || i == 24 {
			t.Logf("%d ms: %.2f%% of viewport, idle %t", i*15, float64(p.Offset-start)*100/float64(p.visible()), u.motion.started.IsZero())
		}
	}
}

// Exercise disk-backed stereo PCM near the transition to the peak overview.
// The working set fits in the Windows file cache, as after loading a track.
func BenchmarkPan(b *testing.B) {
	f, err := os.Create(filepath.Join(b.TempDir(), "scroll.pcm"))
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	const n = 1 << 22
	raw := make([]byte, n*6)
	for i := range raw {
		raw[i] = byte(i * 13)
	}
	if _, err = f.Write(raw); err != nil {
		b.Fatal(err)
	}
	a := Audio{Rate: 48000, Channels: 2, disk: &pcmFile{file: f, frames: n, step: 3}}
	e := envelope{audio: a, index: &peakIndex{}, mode: "F"}
	const count = 480000
	var view waveView
	s := surface{width: 1920, height: 480, dpi: 96, pixels: make([]uint32, 1920*480)}
	if err = view.prepare(e, 0, count, s.width); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err = view.prepare(e, (i%256)*9600, count, s.width); err != nil {
			b.Fatal(err)
		}
		view.draw(&s, 0, 240, 220, blue, 0x9bdcff)
	}
}
