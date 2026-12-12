package main

import "context"

type peak struct{ lo, hi float32 }

func (p *peak) add(v float32) {
	if v < p.lo {
		p.lo = v
	} else if v > p.hi {
		p.hi = v
	}
}
func (p *peak) merge(b peak) {
	if b.lo < p.lo {
		p.lo = b.lo
	}
	if b.hi > p.hi {
		p.hi = b.hi
	}
}

// Levels cover 256, 4096, 65536, ... frames. A bin always starts with
// a real sample, so one-sided signals never acquire a spurious zero.
const peakStep = 256

type peakIndex struct{ levels [][]peak }
type envelope struct {
	audio Audio
	mode  string
	index *peakIndex
}

func (idx *peakIndex) finish() {
	level := idx.levels[0]
	for len(level) > 16 {
		next := make([]peak, (len(level)+15)/16)
		for i := range next {
			p := level[i*16]
			for _, b := range level[i*16+1 : min(len(level), i*16+16)] {
				p.merge(b)
			}
			next[i] = p
		}
		idx.levels = append(idx.levels, next)
		level = next
	}
}

// Read the source once for all channels, including the actual stereo mix.
// Computing the mix from independent L/R extrema would lose phase cancellation.
func buildPeaks(ctx context.Context, a Audio) ([3]*peakIndex, error) {
	var indexes [3]*peakIndex
	count := 1
	if a.Channels == 2 {
		count = 3
	}
	for i := range count {
		indexes[i] = &peakIndex{levels: [][]peak{make([]peak, (a.frames()+peakStep-1)/peakStep)}}
	}
	var buf audioBuffer
	const chunk = 1 << 17
	for start := 0; start < a.frames(); start += chunk {
		if err := ctx.Err(); err != nil {
			return indexes, err
		}
		end := min(a.frames(), start+chunk)
		if a.mix != nil && a.mix.empty(start, end) {
			continue
		}
		part, err := a.rangeAudio(start, end, &buf)
		if err != nil {
			return indexes, err
		}
		data := part.Data
		for i := 0; i < part.frames(); i += peakStep {
			k := (start + i) / peakStep
			if a.Channels == 1 {
				v := data[i]
				p := peak{v, v}
				for _, x := range data[i+1 : min(i+peakStep, len(data))] {
					p.add(x)
				}
				indexes[0].levels[0][k] = p
				continue
			}
			l, r := data[2*i], data[2*i+1]
			m := (l + r) * .5
			left, right, both := peak{l, l}, peak{r, r}, peak{m, m}
			last := min(len(data), 2*(i+peakStep))
			for j := 2*i + 2; j < last; j += 2 {
				l, r = data[j], data[j+1]
				left.add(l)
				right.add(r)
				both.add((l + r) * .5)
			}
			indexes[0].levels[0][k] = both
			indexes[1].levels[0][k] = left
			indexes[2].levels[0][k] = right
		}
	}
	for _, idx := range indexes[:count] {
		idx.finish()
	}
	return indexes, nil
}

func peaks(a Audio) envelope { return channelPeaks(a, "F") }
func channelPeaks(a Audio, mode string) envelope {
	levels, err := buildPeaks(context.Background(), a)
	if err != nil {
		panic(err)
	} // in-memory tracks only
	return envelope{audio: a, mode: mode, index: levels[modeIndex(mode)]}
}

func modeIndex(mode string) int {
	switch mode {
	case "L":
		return 1
	case "R":
		return 2
	}
	return 0
}

func (idx *peakIndex) spanBlocks(i, end int) peak {
	p := idx.levels[0][i]
	for level := 0; i < end; level++ {
		data := idx.levels[level]
		if end-i < 16 || level == len(idx.levels)-1 {
			for _, v := range data[i:end] {
				p.merge(v)
			}
			break
		}
		for i%16 != 0 && i < end {
			p.merge(data[i])
			i++
		}
		for end%16 != 0 && i < end {
			end--
			p.merge(data[end])
		}
		i /= 16
		end /= 16
	}
	return p
}

// Exact query for resident tracks. Views of a disk-backed track read their
// visible samples in a single range, never one disk read per screen pixel.
func (e envelope) span(i, end int) peak {
	v := e.audio.sample(i, e.mode)
	p := peak{v, v}
	first := min(end, (i+peakStep-1)/peakStep*peakStep)
	for ; i < first; i++ {
		p.add(e.audio.sample(i, e.mode))
	}
	last := end / peakStep * peakStep
	if i < last {
		p.merge(e.index.spanBlocks(i/peakStep, last/peakStep))
		i = last
	}
	for ; i < end; i++ {
		p.add(e.audio.sample(i, e.mode))
	}
	return p
}
