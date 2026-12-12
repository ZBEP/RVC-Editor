package main

import (
	"io"
	"math"
	"os"
)

// ReaderAt lets a conversion and audio playback use independent windows.
type pcmFile struct {
	file         *os.File
	pos          int64
	step, frames int
	floating     bool
	temp         string
}

func (a Audio) close() {
	if d := a.disk; d != nil {
		d.file.Close()
		if d.temp != "" {
			os.RemoveAll(d.temp)
		}
	}
}

type audioBuffer struct {
	raw  []byte
	data []float32
}

func (a Audio) rangeAudio(start, end int, buf *audioBuffer) (Audio, error) {
	i, n := start*a.Channels, (end-start)*a.Channels
	if a.mix != nil {
		return Audio{Rate: a.Rate, Channels: 1, Data: a.mix.window(start, end, buf)}, nil
	}
	if a.disk == nil {
		a.Data = a.Data[i : i+n]
		return a, nil
	}
	bytes := n * a.disk.step
	if cap(buf.raw) < bytes {
		buf.raw = make([]byte, bytes)
	}
	if cap(buf.data) < n {
		buf.data = make([]float32, n)
	}
	data := buf.data[:n]
	if err := a.disk.read(i, data, buf.raw[:bytes]); err != nil {
		return Audio{}, err
	}
	return Audio{Rate: a.Rate, Channels: a.Channels, Data: data}, nil
}

func (d *pcmFile) read(offset int, dst []float32, raw []byte) error {
	raw = raw[:len(dst)*d.step]
	if _, err := d.file.ReadAt(raw, d.pos+int64(offset)*int64(d.step)); err != nil {
		return err
	}
	switch d.step {
	case 1:
		for i, b := range raw {
			dst[i] = (float32(b) - 128) / 128
		}
	case 2:
		for i := range dst {
			dst[i] = float32(int16(le.Uint16(raw[i*2:]))) / 32768
		}
	case 3:
		for i := range dst {
			b := raw[i*3:]
			dst[i] = float32(int32(b[0])<<8|int32(b[1])<<16|int32(b[2])<<24) / 2147483648
		}
	case 4:
		if d.floating {
			for i := range dst {
				v := math.Float32frombits(le.Uint32(raw[i*4:]))
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					v = 0
				}
				dst[i] = v
			}
		} else {
			for i := range dst {
				dst[i] = float32(int32(le.Uint32(raw[i*4:]))) / 2147483648
			}
		}
	}
	return nil
}

func readWAV(path string) (Audio, error) { return openWAV(path, false) }

func openWAV(path string, stream bool) (Audio, error) {
	f, err := os.Open(path)
	if err != nil {
		return Audio{}, err
	}
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return Audio{}, err
	}
	var h [40]byte
	if _, err = io.ReadFull(f, h[:12]); err != nil || (string(h[:4]) != "RIFF" && string(h[:4]) != "RF64" && string(h[:4]) != "BW64") || string(h[8:12]) != "WAVE" {
		return Audio{}, unsupported
	}
	var a Audio
	var kind, bits int
	var dataBytes uint64
	for {
		if _, err = io.ReadFull(f, h[:8]); err != nil {
			return Audio{}, err
		}
		n := int(le.Uint32(h[4:]))
		switch string(h[:4]) {
		case "ds64":
			if n < 28 {
				return Audio{}, unsupported
			}
			if _, err = io.ReadFull(f, h[:28]); err != nil {
				return Audio{}, err
			}
			dataBytes = le.Uint64(h[8:16])
			n -= 28
		case "fmt ":
			if n < 16 {
				return Audio{}, unsupported
			}
			k := min(n, len(h))
			if _, err = io.ReadFull(f, h[:k]); err != nil {
				return Audio{}, err
			}
			kind = int(le.Uint16(h[:]))
			if kind == 65534 && k >= 40 {
				kind = int(le.Uint16(h[24:]))
			}
			a.Channels = int(le.Uint16(h[2:]))
			a.Rate = int(le.Uint32(h[4:]))
			bits = int(le.Uint16(h[14:]))
			n -= k
		case "data":
			if a.Channels < 1 || a.Channels > 2 || a.Rate < 1000 || a.Rate > 768000 || !(kind == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32) || kind == 3 && bits == 32) {
				return Audio{}, unsupported
			}
			if n == math.MaxUint32 {
				if dataBytes == 0 || dataBytes > uint64(st.Size()) {
					return Audio{}, io.ErrUnexpectedEOF
				}
				n = int(dataBytes)
			}
			step := bits / 8
			pos, err := f.Seek(0, io.SeekCurrent)
			if err != nil || int64(n) > st.Size()-pos || n == 0 || n%(step*a.Channels) != 0 {
				return Audio{}, io.ErrUnexpectedEOF
			}
			pcm := &pcmFile{file: f, pos: pos, frames: n / (step * a.Channels), step: step, floating: kind == 3}
			if stream && n/step > maxResidentSamples {
				a.disk = pcm
				f = nil // lifetime follows the open project
				return a, nil
			}
			a.Data = make([]float32, n/step)
			raw := make([]byte, 32768*step)
			for off := 0; off < len(a.Data); off += 32768 {
				if err = pcm.read(off, a.Data[off:min(len(a.Data), off+32768)], raw); err != nil {
					return Audio{}, err
				}
			}
			return a, nil
		}
		if _, err = f.Seek(int64(n+n%2), io.SeekCurrent); err != nil {
			return Audio{}, err
		}
	}
}

// Keep the conventional 44-byte header for ordinary WAVs. RF64 stores
// lengths in ds64 once the result no longer fits a 32-bit RIFF chunk.
func pcmHeader(rate, channels, step, frames int) []byte {
	size := uint64(frames) * uint64(channels*step)
	var h [80]byte
	offset := 0
	if size+36 > math.MaxUint32 {
		copy(h[:], "RF64")
		le.PutUint32(h[4:], math.MaxUint32)
		copy(h[8:], "WAVEds64")
		le.PutUint32(h[16:], 28)
		le.PutUint64(h[20:], size+72)
		le.PutUint64(h[28:], size)
		le.PutUint64(h[36:], uint64(frames))
		offset = 36
		size = math.MaxUint32
	} else {
		copy(h[:], "RIFF")
		le.PutUint32(h[4:], uint32(size+36))
		copy(h[8:], "WAVE")
	}
	fmt := h[12+offset:]
	copy(fmt, "fmt ")
	le.PutUint32(fmt[4:], 16)
	le.PutUint16(fmt[8:], 1)
	le.PutUint16(fmt[10:], uint16(channels))
	le.PutUint32(fmt[12:], uint32(rate))
	le.PutUint32(fmt[16:], uint32(rate*channels*step))
	le.PutUint16(fmt[20:], uint16(channels*step))
	le.PutUint16(fmt[22:], uint16(step*8))
	copy(fmt[24:], "data")
	le.PutUint32(fmt[28:], uint32(size))
	return h[:44+offset]
}

func resizeSlice[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}
