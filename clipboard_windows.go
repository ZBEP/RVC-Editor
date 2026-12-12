package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// Snapshot the result independently of undo, subsequent pastes and project
// switches. Empty pages in a long selection remain unallocated.
func (a Audio) copyMix(start, end int) Audio {
	out := newMix(a.Rate, end-start)
	for i := start; i < end; {
		src, next := a.page(i, end, false)
		if src != nil {
			dst, limit := out.page(i-start, next-start, true)
			copy(dst, src)
			next = start + limit
		}
		i = next
	}
	return out
}

func (u *window) copyResult() {
	p := u.p
	l, r := p.selection()
	if p.Result.audio.frames() == 0 {
		u.status(tr("No result to copy", "Нет результата для копирования", "没有可复制的结果"))
		return
	}
	if l >= r {
		u.status(tr("Select a region first", "Сначала выделите фрагмент", "请先选择片段"))
		return
	}
	u.clip = p.Result.audio.copyMix(l, r)
	u.status(tr("Copied", "Скопировано", "已复制") + "   " + clock(r-l, p.rate()))
}

func (u *window) pasteResult() {
	p, clip := u.p, u.clip
	if clip.frames() == 0 {
		u.status(tr("Nothing to paste", "Буфер обмена пуст", "剪贴板为空"))
		return
	}
	start := p.Cursor
	if start < 0 || start >= p.n() {
		u.status(tr("Place the cursor before the end", "Установите курсор до конца дорожки", "请将光标放在音轨末尾之前"))
		return
	}
	keep := preserve()
	if clip.Rate == p.rate() {
		u.fail(u.insertClip(start, clip, keep))
		return
	}
	// Changing projects keeps the clipboard. Convert a temporary copy only
	// when the destination sample rate differs, leaving the original reusable.
	rate, root := p.rate(), u.engine.root()
	var converted Audio
	u.work(func(ctx context.Context) (func() error, error) {
		var err error
		converted, err = resampleClip(ctx, root, clip, rate)
		return func() error {
			defer converted.close()
			return u.insertClip(start, converted, keep)
		}, err
	}, func() { converted.close() })
}

func resampleClip(ctx context.Context, root string, clip Audio, rate int) (Audio, error) {
	dir, err := os.MkdirTemp("", "rvc-clipboard-")
	if err != nil {
		return Audio{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "clip.wav")
	if err = writeWAV(path, clip, 0, clip.frames(), "M", false); err != nil {
		return Audio{}, err
	}
	return decodeAudio(ctx, root, path, rate, true)
}

func (u *window) insertClip(start int, clip Audio, keep bool) error {
	p := u.p
	end := min(p.n(), start+clip.frames())
	if clip.Rate != p.rate() || start < 0 || end <= start {
		return fmt.Errorf("invalid paste range or rate")
	}
	if err := p.add(start, end, clip, Version{Pasted: true}, u.s, keep); err != nil {
		return err
	}
	if err := p.commit(true); err != nil {
		return err
	}
	u.restartPlayback()
	u.status(tr("Pasted", "Вставлено", "已粘贴") + "   " + clock(start, p.rate()) + " – " + clock(end, p.rate()))
	return nil
}
