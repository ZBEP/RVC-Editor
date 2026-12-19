package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Params struct {
	Model    string  `json:"model"`
	Index    string  `json:"index"`
	Pitch    int     `json:"pitch"`
	Method   string  `json:"f0_method"`
	Rate     float64 `json:"index_rate"`
	Filter   int     `json:"filter_radius"`
	Resample int     `json:"resample_sr"`
	RMS      float64 `json:"rms_mix_rate"`
	Protect  float64 `json:"protect"`
	Hop      int     `json:"crepe_hop_length"`
	Format   string  `json:"output_format"`
}
type Settings struct {
	Params
	RecentModels []string `json:"recent_models,omitempty"`
	Input        string   `json:"input_dir"`
	Output       string   `json:"output_dir"`
	File         string   `json:"editor_file"`
	LoadModel    bool     `json:"preset_load_model"`
	LoadPitch    bool     `json:"preset_load_pitch"`
	LoadF0       bool     `json:"preset_load_f0"`
	Blend        int      `json:"blend_mode"`
	Curve        int      `json:"crossfade_type"`
	Geometry     string   `json:"window_geometry"`
	State        string   `json:"window_state"`
	Log          bool     `json:"log_visible"`
	DeviceID     string   `json:"output_device_id,omitempty"`
	BatchMode    string   `json:"batch_channel,omitempty"`
	Device       string   `json:"output_device,omitempty"`
}

var methods = []string{"rmvpe", "mangio-crepe", "mangio-crepe-tiny", "crepe", "crepe-tiny", "pm", "harvest"}
var formats = []string{"wav", "flac", "mp3", "m4a"}
var blends = []int{0, 15, 30, 60, 120}

func defaults() Params {
	return Params{Rate: .9, Filter: 3, Method: "rmvpe", Hop: 120, Protect: .33, RMS: .25, Format: "wav"}
}
func (p Params) validate() error {
	if !slices.Contains(methods, p.Method) || !slices.Contains(formats, p.Format) || p.Pitch < -24 || p.Pitch > 24 || p.Filter < 0 || p.Filter > 7 || p.Rate < 0 || p.Rate > 1 || p.Protect < 0 || p.Protect > .5 || p.RMS < 0 || p.RMS > 1 || p.Hop < 16 || p.Hop > 512 || p.Resample != 0 && (p.Resample < 16000 || p.Resample > 192000) {
		return errors.New("Pitch ±24, Filter 0–7, Index/RMS 0–1, Protect 0–0.5, Hop 16–512, Hz 0 / 16000–192000")
	}
	return nil
}
func (s Settings) preset(p Params) Params {
	if !s.LoadModel || p.Model == "" {
		p.Model = s.Model
		p.Index = s.Index
	}
	if !s.LoadPitch {
		p.Pitch = s.Pitch
	}
	if !s.LoadF0 {
		p.Method = s.Method
		p.Hop = s.Hop
	}
	return p
}
func defaultPresets() map[string]Params {
	m := map[string]Params{}
	for i, v := range [][2]float64{{.9, .33}, {.9, .5}, {.9, 0}, {.5, .5}, {.01, .01}, {.2, 0}, {.2, .01}, {.9, .33}, {.01, .01}, {.9, .33}, {.01, .01}} {
		p := defaults()
		p.Rate, p.Protect = v[0], v[1]
		if i >= 7 {
			p.Method = "mangio-crepe"
		}
		if i >= 9 {
			p.Hop = 512
		}
		m[fmt.Sprintf("F%d", i+1)] = p
	}
	return m
}
func stem(file string) string {
	b := filepath.Base(file)
	return strings.TrimSuffix(b, filepath.Ext(b))
}
func models(root string) (names, indices []string) {
	entries, _ := os.ReadDir(filepath.Join(root, "assets", "weights"))
	for _, f := range entries {
		if !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ".pth") {
			names = append(names, f.Name())
		}
	}
	filepath.WalkDir(filepath.Join(root, "logs"), func(path string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".index") && !strings.Contains(strings.ToLower(d.Name()), "trained") {
			rel, _ := filepath.Rel(root, path)
			indices = append(indices, rel)
		}
		return nil
	})
	return
}
func bestIndex(model string, indices []string) string {
	best := ""
	for _, f := range indices {
		if strings.Contains(strings.ToLower(f), strings.ToLower(stem(model))) {
			if strings.Contains(strings.ToLower(f), "added") {
				return f
			}
			if best == "" {
				best = f
			}
		}
	}
	return best
}
func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Publish only completed writes. The temporary file stays on the same volume.
func atomicWrite(path string, write func(io.Writer) error) error {
	return atomicWriteContext(context.Background(), path, write)
}
func atomicWriteContext(ctx context.Context, path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".rvc-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func saveJSON(path string, v any) error {
	return atomicWrite(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) })
}
