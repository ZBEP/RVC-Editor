# RVC Editor for Windows

The desktop editor now runs as a native Go application. The original Python/Tk editor remains available through `run_legacy.bat`. Keep the `app` folder immediately below the RVC installation.

**Запуск** — откройте `run_app.bat` или `RVCEditor.exe`. Выберите модель и индекс на вкладке «Конвертация». В редакторе откройте аудио, выделите фрагмент на нижней дорожке и нажмите **R**. Результат появится на верхней дорожке. Вне обработанных фрагментов результат содержит тишину.

**Ctrl+S** экспортирует WAV в выбранную папку. После сохранения внизу окна появится путь к файлу. Нажмите **Показать**, чтобы выделить его в Проводнике. В папке проекта редактор отдельно хранит фрагменты, историю правок и служебный `result.wav`.

## Installation and build

1. Place the repository in `RVC/app`. The built Windows x64 executable runs directly. To build from source, install Go 1.24 or newer and run `build.bat`. The launcher builds on first use if the executable is missing. Rebuild after changing Go code. The build copies the speaker icon from the local Windows volume mixer (`System32/SndVol.exe`) into the executable.
2. Keep the existing RVC v2 environment in the parent directory, including `runtime/python.exe`, `configs`, `infer`, HuBERT, RMVPE, `assets/weights/*.pth` and `logs/**/*.index`. Select a model and an optional index on the Conversion tab.
3. Keep `ffmpeg.exe` in the RVC root, its `bin` or `runtime` folder, or on PATH for compressed inputs, resampling, RVC and compressed exports.
4. Launch `run_app.bat` or `RVCEditor.exe [audio-file]`. The editor reads existing settings and presets, and reopens the last source if it is still available. Avoid editing the same project in two app instances.

The Go application handles the window, waveform rendering, WAV I/O, playback, segment mixing, undo, presets, exports and job scheduling. Opening PCM WAVs and editing existing parts works without loading Python or CUDA. Inference for existing PyTorch checkpoints still uses the external RVC runtime. The Go process starts `bridge.py` on demand, reuses one model and FAISS index across requests and unloads the worker after two idle minutes. **Unload RVC** frees it immediately. Only load models from trusted sources.

The bundled Mangio-Crepe modules are imported privately. Neither launcher needs to overwrite the parent WebUI installation.

## Interface

The following previews use synthetic audio rendered by the Go interface.

![Editor](assets/editor-go.png)

Scroll over the source track or use **Shift + mouse wheel** over either track to pan along the timeline. A single wheel notch moves 3% of the visible range. Fast turns in one direction ramp up to 9% per notch. Reversing direction cancels any remaining movement. Fine wheel deltas move proportionally. **Ctrl + mouse wheel** zooms around the pointer. Clicking the waveform stops scrolling immediately. The overview keeps both positive and negative peaks. As you zoom in, the editor connects actual sample values and marks each sample when there is enough space.

![Sample view](assets/samples-go.png)

For long recordings the editor scans the source once per open to build a multi-resolution overview for all available channels. Large PCM WAV and RF64 files stay on disk. Compressed sources need temporary disk space for a decoded WAV until the project closes. The detail view reuses overlapping samples as you pan and reads only the newly visible edge, including one sample for the final line segment. Silent gaps between result parts use no sample buffers. Memory for the mix still grows with the duration of the populated parts. Model inference has its own memory requirements.

![Output selection](assets/device-go.png)

![Conversion](assets/conversion-go.png)

![Multi-convert](assets/multi-go.png)

## Tabs Overview

### Editor Tab

Interactive waveform editor for precise vocal conversion:

| Element | Description |
|---------|-------------|
| **Source Track (S)** | Lower track with the original waveform and markers |
| **Result Track (R)** | Upper track with converted audio and part groups |
| **Markers** | Orange lines — segment boundaries (drag to move) |
| **Part Groups** | Purple/gray bars — converted segments with version history |
| **Green Line** | Playback position |
| **Yellow Line** | Cursor position |
| **Blue Area** | Current selection |

The output list refreshes from Windows each time you open it. Connect headphones, open the list and choose them. If a selected endpoint disappears, the editor falls back to the system default.

Click the channel button below the source waveform to cycle through F → L → R → F. This selects the audio sent to RVC. The waveform and preview follow the same setting, which is saved in the project.
- `F` — Mix of left and right at equal levels (default)
- `L` — Left channel only
- `R` — Right channel only
- `M` — Mono (for mono files)

The editor supplies up to 128 ms of source audio beyond the right edge to RVC and fills any missing context with silence. It trims the extra audio after resampling. The first converted sample is placed at the selection start, and the sample at the exclusive end is left untouched. Blending with an existing result takes place inside the selection.

**Blend Buttons** (right of timeline):
- `0` — No crossfade (hard cut)
- `15` / `30` / `60` / `120` — Crossfade duration in milliseconds

**Workflow**:
1. Load a WAV file
2. Set markers to define segments (double-click selects between markers)
3. Press `R` to convert selection
4. Use mouse wheel on Result track to compare versions
5. Use number keys `0`-`9` for instant version switch + playback
6. Save final result

### Conversion Tab

Recent models appear above the model list on both conversion tabs. Click a name to select it with the same index matching as the list. The most recent model is on the right. The editor keeps up to 16 unique models and drops older names when space runs out.

For folder conversion, follow these steps.

- Choose the channel for folder processing. Conversion and Multi-convert share this setting independently of the editor. Mono files use their only channel.
- Select model and index file
- Configure all RVC parameters
- Convert all audio files from input folder

### Multi-Convert Tab

Select the saved presets to apply to every input. Each output gets a slot suffix, for example `song_F2.wav`. Click a preset button on Conversion to save a slot. Press its function key to load it.

- Uses current model, pitch, and format settings
- Applies different Index Rate / Protect / F0 combinations
- Includes mangio-crepe presets with different hop_length values

## Hotkeys

### Global

Ctrl+O opens a source. Escape cancels an active conversion. A cancelled batch keeps completed outputs.


| Key | Action |
|-----|--------|
| `Alt+Down` | Open the output list in the editor or the model list on either conversion tab |
| `Up` / `Down`, `Enter`, `Esc` | Navigate, confirm or dismiss a list. Type to find a matching item |
| `F1` - `F12` | Load a preset. In the editor this also starts conversion |
| `Ctrl+F1` | Toggle "load model" on preset load |
| `Ctrl+F2` | Toggle "load pitch" on preset load |
| `Ctrl+F3` | Toggle "load F0 method" on preset load |

### Editor Tab — Playback & Navigation

The yellow cursor marks the paste position. The green playhead and the time counter follow playback. Space and the toolbar button play the selection from its left edge or start at the yellow cursor if nothing is selected. Stopping playback leaves the cursor and selection in place. Pressing Play again repeats the same range. Right-click previews from the pointer without moving the paste position.

| Key | Action |
|-----|--------|
| `Space` | Play / Pause |
| `Left/Right` | Move cursor (during playback: seek ±1s) |
| `Shift + Left/Right` | Extend selection |
| `Ctrl + Wheel` | Zoom in/out |
| `Shift + Wheel` | Scroll horizontally |

### Editor Tab — Editing

| Key | Action |
|-----|--------|
| `R` | Run conversion on selection (or entire file) |
| `I` | Add a marker or mark selection bounds. Inside a result part, duplicate the selected range |
| `L` | Add a silent version over a selection |
| `Ctrl+C` / `Ctrl+V` | Copy the selected result audio / paste at the yellow cursor |
| `+` / `-` | Adjust gain by 1 dB |
| `Ctrl+S` | Export WAV |
| `Home` / `End` | Jump to the selection or part boundary, then the track boundary |
| `Delete` | Delete current version (switch to previous) |
| `Ctrl+Z` | Undo |
| `Ctrl+Y` / `Ctrl+Shift+Z` | Redo |

Copy works while playing and keeps the selected result audio available across project switches. Paste creates a version without shifting later audio. Only the portion that fits before the end of the destination is written. The clipboard retains the full selection. A different destination sample rate is handled by FFmpeg.

### Editor Tab — Version Switching

| Key | Action |
|-----|--------|
| `0` | Switch to underlying mix (base) in part under cursor |
| `1` - `9` | Switch to version N and start playback |
| `Wheel` (on Result) | Switch between versions |
| `Caps Lock ON` | Replace mode — overwrite nested parts when switching |
| `Caps Lock OFF` | Preserve mode — keep nested parts intact |

### Editor Tab — Mouse

| Action | Result |
|--------|--------|
| Click | Set cursor / start selection |
| Shift + Click | Extend selection to click position |
| Double-click (Source) | Select region between markers |
| Double-click (Result) | Select part group boundaries |
| Right-click | Switch to track and play from position |
| Drag marker handle | Move marker (snaps to parts/selection) |
| Drag part edge | Resize part (snaps to markers/selection) |

### Preset Buttons (Conversion Tab)

| Action | Result |
|--------|--------|
| Click preset button | **Save** current settings to that slot |
| Press F1-F12 | **Load** preset (respects toggle options) |

## Quick Workflow

The Editor is optimized for rapid A/B comparison:

1. Load audio, select a region
2. Press `F1` → preset loads, conversion runs automatically
3. Press `1` to hear result, `0` for the underlying mix when available
4. Press `F2` → different preset, new version added
5. Use `0`-`9` to compare: `0` = underlying mix if present, `1` = first, `2` = second...
6. Press `Delete` to remove bad versions
7. Save final result

**Version hotkeys (`0`-`9`)**:
- Switch to that version in the part under cursor
- Immediately start playback from cursor position
- Combines perfectly with Blend for smooth transitions

> **Tip**: Set up different models or pitches in F1-F12 presets. Workflow becomes: `F1` → `1` → `F2` → `2` → `1` → `2` → decide.

## Blend Mode

Blend creates crossfade on part boundaries to avoid clicks:

| Value | Use Case |
|-------|----------|
| `0` | Hard cuts, no blending |
| `15` | Minimal blend, preserves transients |
| `30` | Good for most vocals |
| `60` | Smooth transitions |
| `120` | Very smooth, may affect timing |

The selected linear or equal-power curve blends each edge separately where the underlying result has audible signal. The fade at each edge is capped at one quarter of the fragment length. Fragments shorter than 200 samples are not blended, and settings above zero use a minimum of 20 samples when a fade applies. Adjacent clips without a layer beneath the join are not crossfaded.

## Part Groups

Each converted segment becomes a Part Group:

- **Base** — Underlying mix, available when placing a part over non-silent audio
- **Versions** — Each conversion adds a new version
- **Active version** — Currently applied to result

**Visual indicators**:
- Gray bar = showing the underlying mix
- Purple bar = showing converted version
- Numbers show: current/total versions

**Operations** (right-click menu):
- Switch to any version
- Delete current version
- Keep only current (delete others)
- Delete part (reveal the underlying mix)
- Flatten all parts (merge to single result)

## Nested Parts

Parts can overlap or be nested inside each other:

- **Caps Lock OFF** (default): Nested parts are preserved when switching parent version
- **Caps Lock ON**: Nested parts are overwritten

This allows fine-grained control over complex edits with multiple overlapping regions.

## Undo/Redo System

Full operation history with automatic save:

**Undoable operations**:
- Convert (removes version, restores previous state)
- Switch version
- Delete version
- Delete other versions
- Delete part
- Flatten parts
- Add/remove/move markers
- Resize parts

**Storage**

History stores up to 5,000 metadata snapshots. Versions have unique WAV filenames and remain in `parts/` for undo and redo. Unreferenced files are not automatically purged. The project and history are saved after edits. The legacy `result.wav` cache is refreshed when switching files or closing the editor. Ctrl+S exports a 24-bit dual-mono WAV.

## Stereo Processing

For stereo files, choose which channel to convert:

| Mode | Description |
|------|-------------|
| `F` (Full) | Convert stereo mix (default) |
| `L` (Left) | Convert left channel only |
| `R` (Right) | Convert right channel only |

**Use case**: Isolate vocals from one channel, or process channels differently.

The source mode is saved per-version, so you can compare conversions from different channels.

## Parameters

| Parameter | Range | Description |
|-----------|-------|-------------|
| **Pitch** | -24 to +24 | Semitone shift |
| **F0 Method** | rmvpe, mangio-crepe, crepe, etc. | Pitch detection algorithm |
| **Hop Length** | 16-512 | Analysis step for crepe methods (lower = more accurate, slower) |
| **Index Rate** | 0-1 | Voice timbre influence from index |
| **Protect** | 0-0.5 | Consonant protection strength |
| **Filter Radius** | 0-7 | Median filter for pitch smoothing |
| **RMS Mix** | 0-1 | Volume envelope mixing ratio |
| **Resample** | 0 / frequency | Output sample rate (0 = keep original) |

## Development

- `main_windows.go`, `events_windows.go`, `actions_windows.go` handle startup and window events.
- `surface_windows.go`, `studio_windows.go`, `conversion_windows.go`, `waveform_windows.go` render the UI and handle its controls.
- `peaks.go` and `waveview_windows.go` build the overview and draw waveforms.
- `audio.go`, `pcm.go`, `playback_windows.go`, `mix.go` and `project.go` handle PCM, WinMM playback, layering and project history.
- `config.go`, `engine.go`, `bridge.py` handle parameters, scheduling, format conversion and the private RVC worker.
- `settings.json` and `presets.json` live in the app folder. Project data lives under `<output>/editor/<source name>/`. Existing projects keep their directory until the source is reopened.

Run the following from PowerShell in the app directory.

```powershell
go test ./...
go vet ./...
go test -run '^$' -bench 'BenchmarkWaveform|BenchmarkPan' -benchmem

# Optional GPU/runtime integration test with the model selected in settings.json
$env:RVC_TEST = "1"
go test -run TestRVC -count=1 -v
Remove-Item Env:RVC_TEST

# Optional 6-hour, 48 kHz, 24-bit stereo test, needs 6.22 GB of temporary space
$env:RVC_LONG = "1"
go test -run TestSixHours -count=1 -v
Remove-Item Env:RVC_LONG

# Offscreen synthetic previews, without desktop capture
$env:RVC_PREVIEW = "temp/preview"
go test -run TestStudio -count=1
Remove-Item Env:RVC_PREVIEW
```

If conversion fails, open the log at bottom right. Check the model, index, runtime and FFmpeg paths. A missing part WAV or malformed JSON is reported instead of silently discarding the project.

## License

This project is provided as-is for personal use. RVC and its dependencies have their own licenses.

## Acknowledgments

- [RVC Project](https://github.com/RVC-Project/Retrieval-based-Voice-Conversion-WebUI) — Base voice conversion system
- [Mangio-RVC](https://github.com/Mangio621/Mangio-RVC-Fork) — Crepe hop_length implementation reference
