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

func blendSample(next, old float32, i, length, curve int) float32 {
	t := float64(i) / float64(length-1)
	a, b := t, 1-t
	if curve == 1 {
		a, b = math.Sincos(t * math.Pi / 2)
	}
	return next*float32(a) + old*float32(b)
}

func (a Audio) applyPart(g *Part, wav Audio) error {
	start, end, origin := g.Start, g.End, g.Start
	left, right := start, end
	file := g.Files[g.Active]
	if wav.frames() > 0 {
		v := g.Versions[g.Active]
		origin = v.Start
		start = max(start, origin)
		end = min(end, v.End, origin+wav.frames())
		if start >= end {
			return nil
		}
		left, right = start, end
		if v.WavEnd > v.WavStart {
			left = max(left, v.WavStart)
			right = min(right, v.WavEnd)
		}
	}
	gain := float32(math.Pow(10, float64(g.DB)/20))
	// The Python editor sizes the fade against the full fragment, including
	// any area beyond the recorded version. Only edges with a signal below
	// them are blended, independently of each other.
	fade := 0
	fadeIn, fadeOut := false, false
	if g.Blend > 0 && g.size() >= 200 {
		fade = max(20, min(g.Blend*a.Rate/1000, g.size()/4))
		if left <= g.End-fade {
			fadeIn = a.hasSignal(left, left+fade, .0001)
			fadeOut = right > left+fade && a.hasSignal(right-fade, right, .0001)
		}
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
			if !fadeIn && !fadeOut && gain == 1 && src != nil {
				copy(dst, src)
			} else {
				for i, old := range dst {
					var x float32
					if src != nil {
						x = src[i] * gain
					}
					offset := pos + i
					if fadeIn && offset >= left && offset < left+fade {
						x = blendSample(x, old, offset-left, fade, g.Curve)
					}
					// When an expanded fragment contains a short WAV, the two
					// fades can overlap. Apply the right fade after the left.
					if fadeOut && offset >= right-fade && offset < right {
						x = blendSample(x, old, right-1-offset, fade, g.Curve)
					}
					dst[i] = x
				}
			}
		}
		pos = next
	}
	return nil
}
