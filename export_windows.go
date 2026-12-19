package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	w "github.com/lxn/win"
	"golang.org/x/sys/windows"
)

var shell32 = windows.NewLazySystemDLL("shell32.dll")
var changeNotify = shell32.NewProc("SHChangeNotify")
var openFolderAndSelect = shell32.NewProc("SHOpenFolderAndSelectItems")

func exportName(source, model string) string {
	name := strings.ReplaceAll(stem(source), "_(Vocals)_(No Reverb)", "")
	if model != "" {
		return stem(model) + " " + name + ".wav"
	}
	return name + "_converted.wav"
}

func (u *window) exportResult(path string) {
	if u.cancel != nil {
		return
	}
	source, audio := u.p.Path, u.p.Result.audio
	u.saving = path
	u.status(tr("Saving", "Сохранение", "正在保存") + "   " + path)
	u.work(func(ctx context.Context) (func() error, error) {
		return nil, exportWAV(ctx, path, source, audio)
	})
}

func exportWAV(ctx context.Context, path, source string, a Audio) error {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".wav") {
		return fmt.Errorf("%s\n%s", tr("Choose a full WAV path", "Выберите полный путь к WAV", "请选择完整的 WAV 路径"), path)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		return err
	}
	prev, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	same := strings.EqualFold(filepath.Clean(path), filepath.Clean(source))
	if !same && prev != nil {
		if src, err := os.Stat(source); err == nil {
			same = os.SameFile(prev, src)
		}
	}
	if same {
		return errors.New(tr("Choose a different file", "Выберите другое имя файла", "请选择其他文件"))
	}
	if err := writeWAVContext(ctx, path, a, 0, a.frames(), "F", true); err != nil {
		return fmt.Errorf("%s\n%w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	// Dual-mono PCM24, with a RIFF or RF64 header. No second audio read.
	want := int64(len(pcmHeader(a.Rate, 2, 3, a.frames()))) + 6*int64(a.frames())
	if !info.Mode().IsRegular() || info.Size() != want {
		return fmt.Errorf("%s\n%s (%d / %d)", tr("WAV verification failed", "Ошибка проверки WAV", "WAV 校验失败"), path, info.Size(), want)
	}
	// Explorer may only observe the temporary name during an atomic save.
	const shcneCreate, shcneUpdateItem, shcnfPathW = 0x2, 0x2000, 0x5
	event := uintptr(shcneCreate)
	if prev != nil {
		event = shcneUpdateItem
	}
	changeNotify.Call(event, shcnfPathW, uintptr(unsafe.Pointer(str(path))), 0)
	return nil
}

func showExport(path string) error {
	var pidl uintptr
	if hr := w.SHParseDisplayName(str(path), 0, &pidl, 0, nil); hr < 0 {
		return dialogError("SHParseDisplayName", uintptr(hr))
	}
	defer w.CoTaskMemFree(pidl)
	if hr, _, _ := openFolderAndSelect.Call(pidl, 0, 0, 0); int32(hr) < 0 {
		return dialogError("SHOpenFolderAndSelectItems", hr)
	}
	return nil
}
