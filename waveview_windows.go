package main

import "math"

// Keep the visible signal separate from cursors, selections and other overlays.
// The key identifies a single immutable channel and its horizontal viewport.
type waveView struct {
	index               *peakIndex
	start, count, width int
	scratch             audioBuffer
	points              []float32
	samples             []float32
	bins                []peak
	gradient            []uint32
	err                 error
}

// Keep a mono window for disk-backed and mixed tracks. During a pan
// only the newly exposed edge needs disk I/O, decoding and channel mixing.
func (v *waveView) readWindow(e envelope, start, n int) ([]float32, error) {
	if e.audio.Channels == 1 && e.audio.Data != nil {
		v.samples = v.samples[:0]
		return e.audio.Data[start : start+n], nil
	}
	previous := v.samples
	data := resizeSlice(previous, n)
	lo, hi := 0, n
	if v.index == e.index && v.err == nil && v.count > 0 && len(previous) > 0 {
		shift := start - v.start
		if shift >= 0 && shift < len(previous) {
			lo = copy(data, previous[shift:])
		} else if shift < 0 && -shift < n && n+shift <= len(previous) {
			hi = -shift
			copy(data[hi:], previous)
		}
	}
	if hi > lo {
		part, err := e.audio.rangeAudio(start+lo, start+hi, &v.scratch)
		if err != nil {
			v.samples = nil
			return nil, err
		}
		if part.Channels == 1 {
			copy(data[lo:hi], part.Data)
		} else {
			for i := lo; i < hi; i++ {
				data[i] = part.sample(i-lo, e.mode)
			}
		}
	}
	v.samples = data
	return data, nil
}

func (v *waveView) prepare(e envelope, start, count, width int) error {
	if v.index == e.index && v.start == start && v.count == count && v.width == width {
		return v.err
	}
	v.points, v.bins = nil, v.bins[:0]
	var data []float32
	if count < width*peakStep {
		// One extra sample connects the final visible point to the right edge.
		n := min(e.audio.frames()-start, count+1)
		data, v.err = v.readWindow(e, start, n)
	} else {
		v.samples = v.samples[:0]
		v.err = nil
	}
	v.index, v.start, v.count, v.width = e.index, start, count, width
	if v.err != nil {
		return v.err
	}
	if count >= width*peakStep {
		// Round shared boundaries, so even a one-sample transient is included
		// once. At this scale a complete block occupies at most one pixel.
		v.bins = resizeSlice(v.bins, width)
		i := start / peakStep
		for x := range width {
			j := (start + (x+1)*count/width + peakStep/2) / peakStep
			if x == width-1 {
				j = (start + count + peakStep - 1) / peakStep
			}
			v.bins[x] = e.index.spanBlocks(i, j)
			i = j
		}
		return nil
	}
	if count <= width*4 {
		v.points = data
		return nil
	}
	v.bins = resizeSlice(v.bins, width)
	i := 0
	for x := range width {
		j := (x + 1) * count / width
		a := data[i]
		p := peak{a, a}
		for _, x := range data[i+1 : j] {
			p.add(x)
		}
		v.bins[x] = p
		i = j
	}
	return nil
}

func (v *waveView) draw(s *surface, first, center, amp, col, light int) {
	if len(v.points) > 0 {
		v.drawSamples(s, first, center, amp, uint32(col), uint32(light))
		return
	}
	v.gradient = resizeSlice(v.gradient, amp+1)
	for i := range v.gradient {
		v.gradient[i] = mix(uint32(col), uint32(light), i*232/amp)
	}
	prevLo, prevHi := -amp, amp
	for x, b := range v.bins {
		lo := int(max(-1, min(1, b.lo)) * float32(amp))
		hi := int(max(-1, min(1, b.hi)) * float32(amp))
		// Join disjoint neighbouring intervals without extending either to zero.
		from, to := min(lo, prevHi+1), max(hi, prevLo-1)
		prevLo, prevHi = lo, hi
		for y := from; y <= to; y++ {
			s.pixels[(center-y)*s.width+first+x] = v.gradient[abs(y)]
		}
	}
}

func (v *waveView) drawSamples(s *surface, first, center, amp int, col, light uint32) {
	pitch := float64(v.width) / float64(v.count)
	dots := pitch >= float64(s.px(8))
	size := float64(s.dpi) / 96
	thickness := .75 * size
	if pitch < 2 {
		thickness = .55 * size
	}
	last := first + v.width
	yAt := func(value float32) float64 { return float64(center) - float64(max(-1, min(1, value)))*float64(amp) }
	x0, y0 := float64(first), yAt(v.points[0])
	for i := 1; i < len(v.points); i++ {
		x1, y1 := float64(first)+float64(i)*pitch, yAt(v.points[i])
		s.waveLine(first, last, x0, y0, x1, y1, thickness, col)
		x0, y0 = x1, y1
	}
	if dots {
		r := 2.35 * size
		for i, a := range v.points {
			cx, cy := float64(first)+float64(i)*pitch, yAt(a)
			if cx >= float64(last) {
				break
			}
			for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
				for x := max(first, int(cx-r-1)); x < min(last, int(cx+r+2)); x++ {
					dx, dy := float64(x)-cx, float64(y)-cy
					s.wavePixel(x, y, r+.5-math.Sqrt(dx*dx+dy*dy), light)
				}
			}
		}
	}
}

func (s *surface) wavePixel(x, y int, coverage float64, col uint32) {
	if coverage <= 0 || y < 0 || y >= s.height {
		return
	}
	i := y*s.width + x
	if coverage >= 1 {
		s.pixels[i] = col
	} else {
		s.pixels[i] = mix(s.pixels[i], col, int(coverage*256))
	}
}

// Rasterize along the dominant axis, including steep transients. The work is
// proportional to the line length, not to the area of its bounding rectangle.
func (s *surface) waveLine(first, last int, x0, y0, x1, y1, radius float64, col uint32) {
	steep := math.Abs(y1-y0) > x1-x0
	if steep {
		x0, y0, x1, y1 = y0, x0, y1, x1
	}
	if x0 > x1 {
		x0, x1, y0, y1 = x1, x0, y1, y0
	}
	slope := (y1 - y0) / (x1 - x0)
	inv := 1 / math.Sqrt(1+slope*slope)
	extent := (radius + .5) / inv
	for a := int(math.Round(x0)); a <= int(math.Round(x1)); a++ {
		y := y0 + (float64(a)-x0)*slope
		for b := int(y - extent); b <= int(y+extent); b++ {
			px, py := a, b
			if steep {
				px, py = b, a
			}
			if px >= first && px < last {
				s.wavePixel(px, py, radius+.5-math.Abs(float64(b)-y)*inv, col)
			}
		}
	}
}
