package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A single serialized process owns the CUDA context and model cache.
type Engine struct {
	Dir    string
	mu     sync.Mutex
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *json.Decoder
	idle   *time.Timer
	log    tail
}
type tail []byte

func (t *tail) Write(b []byte) (int, error) {
	*t = append(*t, b...)
	if len(*t) > 4096 {
		*t = (*t)[len(*t)-4096:]
	}
	return len(b), nil
}
func (e *Engine) root() string { return filepath.Dir(e.Dir) }
func (e *Engine) start() error {
	root := e.root()
	cmd := exec.Command(filepath.Join(root, "runtime", "python.exe"), "-u", filepath.Join(e.Dir, "bridge.py"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "RVC_ROOT="+root, "PYTHONIOENCODING=utf-8", "PATH="+root+";"+filepath.Dir(ffmpegPath(root))+";"+os.Getenv("PATH"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	e.log = nil
	cmd.Stderr = &e.log
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return err
	}
	e.cmd = cmd
	e.input = in
	e.output = json.NewDecoder(out)
	return nil
}
func (e *Engine) stop() {
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	if e.cmd != nil {
		e.input.Close()
		e.cmd.Process.Kill()
		e.cmd.Wait()
		e.cmd = nil
		e.output = nil
	}
}
func (e *Engine) Close() { e.mu.Lock(); defer e.mu.Unlock(); e.stop() }
func (e *Engine) infer(ctx context.Context, p Params, in, out string, segmentFrames16k int) (string, error) {
	if err := p.validate(); err != nil {
		return "", err
	}
	if filepath.Base(p.Model) != p.Model || !strings.EqualFold(filepath.Ext(p.Model), ".pth") {
		return "", errors.New("Select a .pth model")
	}
	if p.Index == "(no index)" || p.Rate == 0 {
		p.Index = ""
	}
	if p.Index != "" {
		if !filepath.IsAbs(p.Index) {
			p.Index = filepath.Join(e.root(), p.Index)
		}
		if _, err := os.Stat(p.Index); err != nil {
			return "", err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	if e.cmd == nil {
		if err := e.start(); err != nil {
			return "", err
		}
	}
	proc := e.cmd.Process
	done := make(chan struct{})
	cancel := context.AfterFunc(ctx, func() { proc.Kill(); close(done) })
	request := struct {
		Params
		Input         string `json:"input"`
		Output        string `json:"output"`
		SegmentFrames int    `json:"segment_frames_16k"`
	}{p, in, out, segmentFrames16k}
	var reply struct{ Info, Device, Error string }
	err := json.NewEncoder(e.input).Encode(request)
	if err == nil {
		err = e.output.Decode(&reply)
	}
	if !cancel() {
		<-done
		err = ctx.Err()
	}
	if err != nil {
		e.stop()
		return "", fmt.Errorf("RVC: %w\n%s", err, e.log)
	}
	var timer *time.Timer
	timer = time.AfterFunc(2*time.Minute, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.idle == timer {
			e.stop()
		}
	})
	e.idle = timer
	if reply.Error != "" {
		return "", errors.New(reply.Error)
	}
	return reply.Device + " " + reply.Info, nil
}

func (e *Engine) segment(ctx context.Context, p Params, a Audio, start, end int, mode string) (Audio, string, error) {
	if start < 0 || end > a.frames() || end <= start {
		return Audio{}, "", fmt.Errorf("invalid conversion range %d..%d", start, end)
	}
	if end-start < 1000 {
		return Audio{}, "", errors.New("Selection < 1000 samples")
	}
	d, err := os.MkdirTemp("", "rvc-segment-")
	if err != nil {
		return Audio{}, "", err
	}
	defer os.RemoveAll(d)
	in, out := filepath.Join(d, "in.wav"), filepath.Join(d, "out.wav")
	if err = writeWAV(in, a, start, min(end+a.Rate*128/1000, a.frames()), mode, false); err != nil {
		return Audio{}, "", err
	}
	frames16k := int((int64(end-start)*16000 + int64(a.Rate) - 1) / int64(a.Rate))
	info, err := e.infer(ctx, p, in, out, frames16k)
	if err != nil {
		return Audio{}, "", err
	}
	audio, err := decode(ctx, e.root(), out, a.Rate)
	if err == nil {
		if audio.Channels != 1 || audio.frames() < end-start {
			return Audio{}, "", fmt.Errorf("invalid RVC output: %d channels, %d of %d frames", audio.Channels, audio.frames(), end-start)
		}
		audio.Data = audio.Data[:end-start]
	}
	return audio, info, err
}

type job struct {
	Params
	in, out string
	mode    string
}

func jobs(s Settings, variants map[string]Params) ([]job, error) {
	entries, err := os.ReadDir(s.Input)
	if err != nil {
		return nil, err
	}
	var list []job
	seen := map[string]bool{}
	inputs := map[string]bool{}
	for _, f := range entries {
		inputs[strings.ToLower(filepath.Join(s.Input, f.Name()))] = true
	}
	for _, f := range entries {
		if f.IsDir() {
			continue
		}
		if !isAudio(f.Name()) {
			continue
		}
		for i := 0; i <= 12; i++ {
			key := fmt.Sprintf("F%d", i)
			p, ok := variants[key]
			if i == 0 && variants == nil {
				p = s.Params
				ok = true
				key = "converted"
			}
			if !ok {
				continue
			}
			if err = p.validate(); err != nil {
				return nil, err
			}
			out := filepath.Join(s.Output, stem(f.Name())+"_"+key+"."+p.Format)
			if inputs[strings.ToLower(out)] {
				return nil, fmt.Errorf("output would replace an input: %s", out)
			}
			if seen[strings.ToLower(out)] {
				return nil, fmt.Errorf("duplicate output: %s", out)
			}
			seen[strings.ToLower(out)] = true
			list = append(list, job{p, filepath.Join(s.Input, f.Name()), out, s.BatchMode})
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("%s: no audio / presets", s.Input)
	}
	return list, nil
}

// Consecutive presets for one input share the same channel extraction.
func (e *Engine) batch(ctx context.Context, list []job, progress func(string)) error {
	var failures []error
	for i := 0; i < len(list); {
		if err := ctx.Err(); err != nil {
			return err
		}
		first := list[i]
		end := i + 1
		for end < len(list) && list[end].in == first.in && list[end].mode == first.mode {
			end++
		}
		err := e.convertInput(ctx, list[i:end], i, len(list), progress)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", first.in, err))
		}
		i = end
	}
	return errors.Join(failures...)
}
func (e *Engine) convertInput(ctx context.Context, variants []job, offset, total int, progress func(string)) error {
	first := variants[0]
	input := first.in
	if first.mode == "L" || first.mode == "R" {
		dir, err := os.MkdirTemp("", "rvc-channel-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		input = filepath.Join(dir, "channel.wav")
		if err = prepareChannel(ctx, e.root(), first.in, input, first.mode); err != nil {
			return err
		}
	}
	var failures []error
	for i, j := range variants {
		if err := ctx.Err(); err != nil {
			return err
		}
		progress(fmt.Sprintf("%d / %d    %s", offset+i+1, total, filepath.Base(j.out)))
		j.in = input
		if err := e.convert(ctx, j); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", filepath.Base(j.out), err))
		}
	}
	return errors.Join(failures...)
}
func prepareChannel(ctx context.Context, root, in, out, mode string) error {
	a, err := decodeAudio(ctx, root, in, 0, true)
	if err != nil {
		return err
	}
	defer a.close()
	if a.Channels == 1 {
		mode = "M"
	}
	return writeWAV(out, a, 0, a.frames(), mode, false)
}
func (e *Engine) convert(ctx context.Context, j job) error {
	dir := filepath.Dir(j.out)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	d, err := os.MkdirTemp(dir, ".rvc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	out := filepath.Join(d, "result.wav")
	if _, err = e.infer(ctx, j.Params, j.in, out, 0); err != nil {
		return err
	}
	if j.Format != "wav" {
		args := map[string][]string{"mp3": {"-b:a", "320k"}, "m4a": {"-c:a", "aac", "-b:a", "256k"}}
		dest := filepath.Join(d, "result."+j.Format)
		if err = transcode(ctx, e.root(), out, dest, args[j.Format]...); err != nil {
			return err
		}
		out = dest
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(out, j.out)
}

func isAudio(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".wav", ".mp3", ".ogg", ".aac", ".m4a", ".flac", ".wma":
		return true
	}
	return false
}
