package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type Audio struct {
	Rate, Channels int
	Data           []float32 // interleaved in-memory samples
	disk           *pcmFile  // large source tracks stay on disk
	mix            *pagedMix // empty regions of long results have no sample storage
}

func (a Audio) frames() int {
	if a.disk != nil {
		return a.disk.frames
	}
	if a.mix != nil {
		return a.mix.frames
	}
	return len(a.Data) / max(1, a.Channels)
}
func (a Audio) sample(i int, mode string) float32 {
	if a.Channels == 1 {
		return a.Data[i]
	}
	if mode == "L" {
		return a.Data[2*i]
	}
	if mode == "R" {
		return a.Data[2*i+1]
	}
	return (a.Data[2*i] + a.Data[2*i+1]) * .5
}

var le = binary.LittleEndian
var unsupported = errors.New("unsupported WAV encoding")

// Render mono or dual-mono PCM directly in bounded chunks.
func writeWAV(path string, a Audio, start, end int, mode string, stereo bool) error {
	return writeWAVContext(context.Background(), path, a, start, end, mode, stereo)
}

func writeWAVContext(ctx context.Context, path string, a Audio, start, end int, mode string, stereo bool) error {
	if a.Channels != 1 && a.Channels != 2 || mode != "L" && mode != "R" && mode != "F" && !(mode == "M" && a.Channels == 1) {
		return fmt.Errorf("invalid channel %q (%d channels)", mode, a.Channels)
	}
	channels, step := 1, 2
	if stereo {
		channels, step = 2, 3
	}
	if start < 0 || end > a.frames() || end <= start {
		return fmt.Errorf("invalid WAV range %d..%d", start, end)
	}
	return atomicWriteContext(ctx, path, func(w io.Writer) error {
		header := pcmHeader(a.Rate, channels, step, end-start)
		if _, err := w.Write(header); err != nil {
			return err
		}
		buf := make([]byte, 8192*step*channels)
		scale := 1 << (step*8 - 1)
		var scratch audioBuffer
		for start < end {
			if err := ctx.Err(); err != nil {
				return err
			}
			count := min(8192, end-start)
			if a.mix != nil && start+count < end && a.mix.empty(start, start+count) {
				if seeker, ok := w.(io.Seeker); ok {
					if _, err := seeker.Seek(int64(count*channels*step), io.SeekCurrent); err != nil {
						return err
					}
					start += count
					continue
				}
			}
			part, err := a.rangeAudio(start, start+count, &scratch)
			if err != nil {
				return err
			}
			k := 0
			for i := range count {
				v := int(math.Round(float64(part.sample(i, mode)) * float64(scale)))
				v = max(-scale, min(scale-1, v))
				for range channels {
					buf[k] = byte(v)
					buf[k+1] = byte(v >> 8)
					if step == 3 {
						buf[k+2] = byte(v >> 16)
					}
					k += step
				}
			}
			if _, err := w.Write(buf[:k]); err != nil {
				return err
			}
			start += count
		}
		return nil
	})
}
func ffmpegPath(root string) string {
	for _, dir := range []string{"", "bin", "runtime"} {
		p := filepath.Join(root, dir, "ffmpeg.exe")
		if _, e := os.Stat(p); e == nil {
			return p
		}
	}
	return "ffmpeg"
}
func transcode(ctx context.Context, root, in, out string, options ...string) error {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-i", in, "-vn"}
	args = append(args, options...)
	args = append(args, out)
	cmd := exec.CommandContext(ctx, ffmpegPath(root), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if msg, e := cmd.CombinedOutput(); e != nil {
		return fmt.Errorf("ffmpeg: %w %s", e, msg)
	}
	return nil
}
func decode(ctx context.Context, root, path string, rate int) (Audio, error) {
	return decodeAudio(ctx, root, path, rate, false)
}

func decodeAudio(ctx context.Context, root, path string, rate int, stream bool) (Audio, error) {
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		a, e := openWAV(path, stream)
		if e == nil && (rate == 0 || rate == a.Rate) {
			return a, nil
		}
		a.close()
		if e != nil && !errors.Is(e, unsupported) {
			return Audio{}, e
		}
	}
	d, e := os.MkdirTemp("", "rvc-decode-")
	if e != nil {
		return Audio{}, e
	}
	defer func() {
		if d != "" {
			os.RemoveAll(d)
		}
	}()
	file := filepath.Join(d, "decode.wav")
	args := []string{"-c:a", "pcm_f32le", "-rf64", "auto"}
	if rate > 0 {
		args = append(args, "-ac", "1", "-ar", fmt.Sprint(rate))
	}
	if e = transcode(ctx, root, path, file, args...); e != nil {
		return Audio{}, e
	}
	a, err := openWAV(file, stream)
	if a.disk != nil {
		a.disk.temp = d
		d = ""
	}
	return a, err
}
