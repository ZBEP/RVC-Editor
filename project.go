package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const base = "__COMPUTED_BASE__"
const silent = "__SILENT__"

type Version struct {
	Params
	Mode     string `json:"source_mode,omitempty"`
	Start    int    `json:"original_start"`
	End      int    `json:"original_end"`
	WavStart int    `json:"wav_start"`
	WavEnd   int    `json:"wav_end"`
	Pasted   bool   `json:"pasted,omitempty"`
	Silent   bool   `json:"silent,omitempty"`
}
type Part struct {
	ID       string     `json:"id"`
	Start    int        `json:"start"`
	End      int        `json:"end"`
	Active   int        `json:"active_idx"`
	HasBase  bool       `json:"has_base"`
	Files    []string   `json:"versions"`
	Versions []*Version `json:"version_params"`
	Blend    int        `json:"last_blend"`
	Curve    int        `json:"last_crossfade_type"`
	Preserve bool       `json:"last_preserve"`
	Order    int        `json:"apply_order"`
	DB       int        `json:"volume_db"`
}

func id() string          { var b [8]byte; rand.Read(b[:]); return fmt.Sprintf("%x", b) }
func (p *Part) size() int { return p.End - p.Start }
func (p *Part) contains(q *Part) bool {
	return q.Start >= p.Start && q.End <= p.End && q.size() < p.size()
}
func (p *Part) move(delta int) {
	p.Start += delta
	p.End += delta
	for _, v := range p.Versions {
		if v != nil {
			v.Start += delta
			v.End += delta
			v.WavStart += delta
			v.WavEnd += delta
		}
	}
}

type Snapshot struct {
	Parts   []*Part `json:"parts"`
	Markers []int   `json:"markers"`
	Time    float64 `json:"ts,omitempty"`
}
type view struct {
	Snapshot
	A      *int    `json:"sel_start"`
	B      *int    `json:"sel_end"`
	Cursor int     `json:"cursor_pos"`
	Zoom   float64 `json:"zoom"`
	Offset int     `json:"offset"`
	Track  string  `json:"active_track"`
	Mode   string  `json:"source_mode"`
	Path   string  `json:"source_path,omitempty"`
}
type history struct {
	Entries  []json.RawMessage `json:"snapshots"`
	Position int               `json:"position"`
}
type Project struct {
	mixDirty bool
	view
	Dir            string
	Source, Result envelope
	sourcePeaks    [3]*peakIndex
	history        history
}

func (p *Project) n() int    { return p.Source.audio.frames() }
func (p *Project) rate() int { return p.Source.audio.Rate }
func (p *Project) selection() (int, int) {
	if p.A == nil || p.B == nil {
		return 0, 0
	}
	return min(*p.A, *p.B), max(*p.A, *p.B)
}
func (p *Project) at(i int) *Part {
	var best *Part
	for _, g := range p.Parts {
		if g.Start <= i && i < g.End && (best == nil || g.size() < best.size() || g.size() == best.size() && g.Order > best.Order) {
			best = g
		}
	}
	return best
}
func (p *Project) activate(g *Part, s Settings, preserve bool) {
	order := 0
	var nested []*Part
	for _, q := range p.Parts {
		order = max(order, q.Order)
		if preserve && g.contains(q) {
			nested = append(nested, q)
		}
	}
	sort.SliceStable(nested, func(i, j int) bool { return nested[i].Order < nested[j].Order })
	g.Order = order + 1
	g.Preserve = preserve
	g.Blend = s.Blend
	g.Curve = s.Curve
	for i, q := range nested {
		q.Order = g.Order + 1 + i
	}
	p.Track = "result"
}
func (p *Project) add(start, end int, a Audio, v Version, s Settings, preserve bool) error {
	if start < 0 || end > p.n() || start >= end {
		return fmt.Errorf("invalid segment")
	}
	file := silent
	if !v.Silent {
		file = id() + ".wav"
		if err := writeWAV(filepath.Join(p.Dir, "parts", file), a, 0, min(end-start, a.frames()), "F", false); err != nil {
			return err
		}
	}
	var g *Part
	for _, q := range p.Parts {
		if q.Start == start && q.End == end {
			g = q
			break
		}
	}
	if g == nil {
		g = &Part{ID: id(), Start: start, End: end}
		if p.Result.audio.hasSignal(start, end, 0) {
			g.HasBase = true
			g.Files = []string{base}
			g.Versions = []*Version{nil}
		}
		p.Parts = append(p.Parts, g)
	}
	v.Start = start
	v.End = end
	v.WavStart = start
	v.WavEnd = min(end, start+a.frames())
	g.Files = append(g.Files, file)
	g.Versions = append(g.Versions, &v)
	g.Active = len(g.Files) - 1
	p.activate(g, s, preserve)
	return nil
}
func (p *Project) remove(g *Part) {
	p.Parts = slices.DeleteFunc(p.Parts, func(q *Part) bool { return q == g })
}
func (p *Project) deleteVersion(g *Part) {
	if g.HasBase && g.Active == 0 {
		return
	}
	g.Files = slices.Delete(g.Files, g.Active, g.Active+1)
	g.Versions = slices.Delete(g.Versions, g.Active, g.Active+1)
	g.Active = min(g.Active, len(g.Files)-1)
	if len(g.Files) == 0 || len(g.Files) == 1 && g.HasBase {
		p.remove(g)
	}
}
func (p *Project) validate() error {
	for _, g := range p.Parts {
		if g == nil || g.Start < 0 || g.End > p.n() || g.Start >= g.End || g.Active < 0 || g.Active >= len(g.Files) {
			return fmt.Errorf("invalid part in %s", p.Dir)
		}
		for len(g.Versions) < len(g.Files) {
			g.Versions = append(g.Versions, nil)
		}
		for i, f := range g.Files {
			if f == base || f == silent {
				continue
			}
			if !filepath.IsLocal(f) || filepath.Base(f) != f || !strings.EqualFold(filepath.Ext(f), ".wav") {
				return fmt.Errorf("invalid part file %q", f)
			}
			v := g.Versions[i]
			if v == nil {
				v = &Version{}
				g.Versions[i] = v
			}
			if v.End <= v.Start {
				v.Start = g.Start
				v.End = g.End
			}
			if v.Start < -p.n() || v.Start > p.n() {
				return fmt.Errorf("invalid version offset")
			}
		}
	}
	return nil
}

// Layer in application order. Skipping a computed base exposes the underlying mix.
// Only one version per layer is decoded, regardless of undo depth.
func (p *Project) render() (envelope, error) {
	if err := p.validate(); err != nil {
		return envelope{}, err
	}
	if len(p.Parts) == 0 {
		return envelope{}, nil
	}
	audio := newMix(p.rate(), p.n())
	parts := slices.Clone(p.Parts)
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].Order < parts[j].Order })
	for _, g := range parts {
		file := g.Files[g.Active]
		if file == base && (len(g.Files) > 1 || g.DB == 0) {
			continue
		}
		var wav Audio
		if file != base && file != silent {
			var err error
			wav, err = openWAV(filepath.Join(p.Dir, "parts", file), true)
			if err != nil {
				return envelope{}, err
			}
			if wav.Channels != 1 || wav.Rate != audio.Rate {
				wav.close()
				return envelope{}, fmt.Errorf("incompatible part %s", file)
			}
		}
		err := audio.applyPart(g, wav)
		wav.close()
		if err != nil {
			return envelope{}, err
		}
	}
	return peaks(audio), nil
}
func (p *Project) snapshot() json.RawMessage {
	p.Time = float64(time.Now().UnixMilli()) / 1000
	b, _ := json.Marshal(p.Snapshot)
	return b
}
func (p *Project) saveView() error { return saveJSON(filepath.Join(p.Dir, "project.json"), p.view) }

// Keep the legacy result cache current at file switches and shutdown. During
// editing only metadata and newly added versions need to reach disk.
func (p *Project) flush() error {
	if err := p.checkpoint(); err != nil {
		return err
	}
	if p.mixDirty {
		a := p.Result.audio
		if a.frames() == 0 {
			a = newMix(p.rate(), p.n())
		}
		if err := writeWAV(filepath.Join(p.Dir, "result.wav"), a, 0, p.n(), "F", false); err != nil {
			return err
		}
		p.mixDirty = false
	}
	return nil
}
func (p *Project) checkpoint() error {
	if err := p.saveView(); err != nil {
		return err
	}
	return saveJSON(filepath.Join(p.Dir, "history.json"), p.history)
}
func (p *Project) restore(index int) error {
	var s Snapshot
	if err := json.Unmarshal(p.history.Entries[index], &s); err != nil {
		return err
	}
	p.Snapshot = s
	return nil
}
func (p *Project) commit(audioChanged bool) error {
	if audioChanged {
		mix, err := p.render()
		if err != nil {
			p.restore(p.history.Position)
			return err
		}
		p.Result = mix
		p.mixDirty = true
	}
	h := &p.history
	h.Entries = append(h.Entries[:h.Position+1], p.snapshot())
	if len(h.Entries) > 5000 {
		h.Entries[0] = nil
		h.Entries = h.Entries[1:]
	}
	h.Position = len(h.Entries) - 1
	return p.checkpoint()
}
func (p *Project) undo(delta int) error {
	i := p.history.Position + delta
	if i < 0 || i >= len(p.history.Entries) {
		return nil
	}
	if err := p.restore(i); err != nil {
		return err
	}
	mix, err := p.render()
	if err != nil {
		p.restore(p.history.Position)
		return err
	}
	p.Result = mix
	p.mixDirty = true
	p.history.Position = i
	return p.checkpoint()
}
func openProject(ctx context.Context, root, path, out string) (*Project, error) {
	a, err := decodeAudio(ctx, root, path, 0, true)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			a.close()
		}
	}()
	p := &Project{Source: envelope{audio: a}, Dir: filepath.Join(out, "editor", stem(path))}
	p.Zoom = 1
	p.Track = "source"
	p.Mode = "F"
	p.Parts = []*Part{}
	p.Markers = []int{}
	file := filepath.Join(p.Dir, "project.json")
	if err = readJSON(file, &p.view); err != nil {
		return nil, err
	}
	if p.Path != "" && !strings.EqualFold(filepath.Clean(p.Path), filepath.Clean(path)) {
		return nil, fmt.Errorf("project belongs to %s", p.Path)
	}
	isLegacy := p.Path == ""
	p.Path = path
	if p.Parts == nil {
		p.Parts = []*Part{}
	}
	if p.Markers == nil {
		p.Markers = []int{}
	}
	p.sourcePeaks, err = buildPeaks(ctx, a)
	if err != nil {
		return nil, err
	}
	p.setMode(p.Mode)
	p.Cursor = min(p.n(), max(0, p.Cursor))
	p.Zoom = max(1, min(p.Zoom, float64(p.n())))
	if l, r := p.selection(); l < 0 || r > p.n() {
		p.A = nil
		p.B = nil
	}
	if err = readJSON(filepath.Join(p.Dir, "history.json"), &p.history); err != nil {
		return nil, err
	}
	if len(p.Parts) == 0 {
		// Import flattened sessions saved by the Tk editor without a parts list.
		old := filepath.Join(p.Dir, "result.wav")
		if _, e := os.Stat(file); e == nil {
			if _, e = os.Stat(old); e == nil && isLegacy {
				mix, e := readWAV(old)
				if e != nil {
					return nil, e
				}
				if mix.frames() != p.n() || mix.Rate != p.rate() {
					return nil, fmt.Errorf("result.wav: incompatible source")
				}
				if e = p.add(0, p.n(), mix, Version{Pasted: true}, Settings{}, false); e != nil {
					return nil, e
				}
			}
		}
	}
	if p.Result, err = p.render(); err != nil {
		return nil, err
	}
	h := &p.history
	if h.Position < 0 || h.Position >= len(h.Entries) {
		h.Entries = []json.RawMessage{p.snapshot()}
		h.Position = 0
	}
	keep = true
	return p, nil
}

// The source overview, monitor and conversion use the same channel matrix.
func (p *Project) setMode(mode string) {
	if p.Source.audio.Channels == 1 {
		mode = "M"
	} else if mode != "L" && mode != "R" {
		mode = "F"
	}
	if p.sourcePeaks[0] == nil {
		p.sourcePeaks, _ = buildPeaks(context.Background(), p.Source.audio)
	}
	p.Source.mode = mode
	p.Source.index = p.sourcePeaks[modeIndex(mode)]
	p.Mode = mode
}
