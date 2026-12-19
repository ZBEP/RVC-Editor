package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExportAfterEdit(t *testing.T) {
	launch := t.TempDir()
	t.Chdir(launch)
	u := testEditor(t, tone(44100))
	u.callbacks = make(chan func(), 1)
	p := u.p
	dir := filepath.Join(t.TempDir(), "Рабочий стол")
	must(t, os.Mkdir(dir, 0755))
	name := exportName(p.Path, "Модель  1.pth")
	path := filepath.Join(dir, name)
	if name != "Модель  1 transport.wav" {
		t.Fatal(name)
	}
	for _, silent := range []bool{false, true} {
		a := tone(p.n())
		if silent {
			a = Audio{}
		}
		must(t, p.add(0, p.n(), a, Version{Silent: silent}, u.s, true))
		must(t, p.commit(true))
		u.exportResult(path)
		select {
		case finish := <-u.callbacks:
			if silent {
				u.cancel() // File already published when the UI receives completion.
			}
			finish()
		case <-time.After(5 * time.Second):
			t.Fatal("export timed out")
		}
		if u.savedPath != path || !strings.Contains(u.message, path) || u.cancel != nil {
			t.Fatal(u.savedPath, u.message)
		}
		got, err := readWAV(path)
		must(t, err)
		if got.Channels != 2 || got.frames() != p.n() || got.Rate != 44100 ||
			got.hasSignal(0, got.frames(), 0) == silent {
			t.Fatalf("wrong export for silent=%v", silent)
		}
		for _, other := range []string{launch, p.Dir, filepath.Dir(p.Path)} {
			if _, err := os.Stat(filepath.Join(other, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected export in", other, err)
			}
		}
	}
}

func TestExportRejectsUnsafeTargets(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	source := filepath.Join(dir, "source.wav")
	must(t, os.WriteFile(source, []byte("original"), 0600))
	for _, path := range []string{source, "relative.wav", filepath.Join(dir, "missing", "out.wav"), filepath.Join(dir, "out.mp3")} {
		if err := exportWAV(t.Context(), path, source, tone(100)); err == nil {
			t.Fatal("accepted", path)
		}
	}
}

func TestCancelBeforePublish(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.wav")
	must(t, os.WriteFile(path, []byte("original"), 0600))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := atomicWriteContext(ctx, path, func(w io.Writer) error {
		_, err := io.WriteString(w, "replacement")
		cancel()
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	entries, err := os.ReadDir(dir)
	must(t, err)
	if string(data) != "original" || len(entries) != 1 {
		t.Fatal(string(data), entries)
	}
}
