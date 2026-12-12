package main

import (
	"slices"
	"testing"

	w "github.com/lxn/win"
)

func TestHandleClickKeepsExactFrames(t *testing.T) {
	const n = 6 * 3600 * 48000
	p := &Project{Dir: t.TempDir(), Source: envelope{audio: newMix(48000, n)}}
	p.Zoom = 1
	u := window{p: p, width: 1140, height: 720}
	start, end := n/4+123, n/2+456
	g := &Part{Start: start, End: end, Files: []string{silent}, Versions: []*Version{{Silent: true}}}
	p.Parts = []*Part{g}
	// Each edge is close enough to a marker to snap during a real drag.
	markers := []int{start + 48000, end - 48000}
	p.Markers = slices.Clone(markers)
	p.history.Entries = append(p.history.Entries, p.snapshot())
	for _, h := range []struct {
		kind string
		x, y int
	}{
		{"left", u.x(start) + 4, trackTop + 10},
		{"right", u.x(end) - 4, trackTop + 10},
		{"move", u.x((start + end) / 2), trackTop + 10},
		{"marker", u.x(markers[0]) + 4, u.middle() + 8},
	} {
		for _, excursion := range []int{0, 30} {
			u.mouse(w.WM_LBUTTONDOWN, h.x, h.y)
			if u.drag.kind != h.kind {
				t.Fatalf("expected %s, got %s", h.kind, u.drag.kind)
			}
			u.mouse(w.WM_MOUSEMOVE, h.x+excursion, h.y+2)
			u.mouse(w.WM_LBUTTONUP, h.x, h.y)
			if g.Start != start || g.End != end || !slices.Equal(p.Markers, markers) || len(p.history.Entries) != 1 || p.mixDirty {
				t.Fatalf("%s, excursion %d: changed range, markers or history", h.kind, excursion)
			}
		}
	}
}

func TestHandleDragKeepsGrabOffset(t *testing.T) {
	u := testEditor(t, tone(44100))
	p := u.p
	const start, end = 12943, 29011
	must(t, p.add(start, end, Audio{}, Version{Silent: true}, Settings{}, false))
	must(t, p.commit(true))
	g := p.Parts[0]
	// One pixel per frame, grabbed four pixels inside the part.
	p.Zoom = float64(p.n()) / float64(u.trackWidth())
	p.Offset = start - 100
	x, y := u.x(start)+4, trackTop+10
	u.mouse(w.WM_LBUTTONDOWN, x, y)
	u.mouse(w.WM_LBUTTONUP, x+1, y)
	if g.Start != start+1 || g.End != end {
		t.Fatalf("one-frame edit moved to %d..%d", g.Start, g.End)
	}
	p.Offset = end - 500
	p.Markers = []int{end + 37}
	x = u.x(end) - 4
	u.mouse(w.WM_LBUTTONDOWN, x, y)
	u.mouse(w.WM_LBUTTONUP, x+34, y)
	if g.End != p.Markers[0] {
		t.Fatal("right edge did not snap to marker")
	}
	x, y = u.x(g.End)+4, u.middle()+8
	u.mouse(w.WM_LBUTTONDOWN, x, y)
	u.mouse(w.WM_LBUTTONUP, x+25, y)
	if p.Markers[0] != g.End+25 || len(p.history.Entries) != 5 {
		t.Fatalf("marker %v, history length %d", p.Markers, len(p.history.Entries))
	}
	must(t, p.undo(-1))
	if p.Markers[0] != g.End {
		t.Fatal("undo did not restore marker")
	}
}
