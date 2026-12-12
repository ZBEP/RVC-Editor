package main

import "math"

const maxResidentSamples = 16 << 20
const pageFrames = 1 << 16

// A small edit near the end of a long recording should cost one or two
// pages. Unused pages represent silence. A completed mix is immutable.
type pagedMix struct {
	frames int
	pages  [][]float32
}

func newMix(rate, n int) Audio {
	a := Audio{Rate: rate, Channels: 1}
	if n <= maxResidentSamples {
		a.Data = make([]float32, n)
	} else {
		a.mix = &pagedMix{frames: n, pages: make([][]float32, (n+pageFrames-1)/pageFrames)}
	}
	return a
}

func (m *pagedMix) empty(start, end int) bool {
	for _, page := range m.pages[start/pageFrames : (end+pageFrames-1)/pageFrames] {
		if page != nil {
			return false
		}
	}
	return true
}

// Return as much of the requested interval as fits in the current page.
func (a Audio) page(start, end int, allocate bool) ([]float32, int) {
	if a.mix == nil {
		return a.Data[start:end], end
	}
	i := start / pageFrames
	off := i * pageFrames
	end = min(end, off+pageFrames)
	p := a.mix.pages[i]
	if p == nil {
		if !allocate {
			return nil, end
		}
		p = make([]float32, min(pageFrames, a.mix.frames-off))
		a.mix.pages[i] = p
	}
	return p[start-off : end-off], end
}

func (m *pagedMix) window(start, end int, buf *audioBuffer) []float32 {
	a := Audio{mix: m}
	if p, next := a.page(start, end, false); p != nil && next == end {
		return p
	}
	buf.data = resizeSlice(buf.data, end-start)
	for i := start; i < end; {
		p, next := a.page(i, end, false)
		dst := buf.data[i-start : next-start]
		if p == nil {
			clear(dst)
		} else {
			copy(dst, p)
		}
		i = next
	}
	return buf.data
}

func (a Audio) hasSignal(start, end int, threshold float32) bool {
	end = min(end, a.frames())
	for start < end {
		p, next := a.page(start, end, false)
		for _, v := range p {
			if v > threshold || v < -threshold {
				return true
			}
		}
		start = next
	}
	return false
}

func (a Audio) applyPart(g *Part, wav Audio) error {
	start, end, origin := g.Start, g.End, g.Start
	file := g.Files[g.Active]
	if wav.frames() > 0 {
		v := g.Versions[g.Active]
		origin = v.Start
		start = max(start, origin)
		end = min(end, v.End, origin+wav.frames())
		if start >= end {
			return nil
		}
	}
	gain := float32(math.Pow(10, float64(g.DB)/20))
	fade := min(max(0, g.Blend)*a.Rate/1000, (end-start)/2)
	if fade > 0 && !a.hasSignal(start, end, .0001) {
		fade = 0
	}
	var buf audioBuffer
	for pos := start; pos < end; {
		dst, next := a.page(pos, min(end, pos+pageFrames), wav.frames() > 0)
		if dst != nil {
			var src []float32
			if file == base {
				src = dst
			} else if file != silent {
				part, err := wav.rangeAudio(pos-origin, next-origin, &buf)
				if err != nil {
					return err
				}
				src = part.Data
			}
			if fade == 0 && gain == 1 && src != nil {
				copy(dst, src)
			} else {
				for i, old := range dst {
					var x float32
					if src != nil {
						x = src[i] * gain
					}
					// The blend is relative to the whole part, never to a page.
					if j := min(pos+i-start, end-1-pos-i); j < fade && fade > 1 {
						t := float64(j) / float64(fade-1)
						a, b := t, 1-t
						if g.Curve == 1 {
							a, b = math.Sincos(t * math.Pi / 2)
						}
						x = x*float32(a) + old*float32(b)
					}
					dst[i] = x
				}
			}
		}
		pos = next
	}
	return nil
}
