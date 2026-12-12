// Command appicon copies the local Windows volume mixer's icon group verbatim
// into the staged editor binary. No external icon files or SDK are needed.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	w "github.com/lxn/win"
	"golang.org/x/sys/windows"
)

const (
	icon  = 3
	group = 14
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var begin = kernel.NewProc("BeginUpdateResourceW")
var update = kernel.NewProc("UpdateResourceW")
var end = kernel.NewProc("EndUpdateResourceW")

func resource(module w.HMODULE, kind uintptr, name *uint16) ([]byte, error) {
	r := w.FindResource(module, name, w.MAKEINTRESOURCE(kind))
	size := w.SizeofResource(module, r)
	ptr := w.LockResource(w.LoadResource(module, r))
	if size == 0 || ptr == 0 {
		return nil, fmt.Errorf("missing system icon resource %d", kind)
	}
	data := make([]byte, size)
	kernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&data[0])), ptr, uintptr(size))
	return data, nil
}
func copyGroup(module w.HMODULE, path string) error {
	var data []byte
	var lookup error
	first := syscall.NewCallback(func(_ uintptr, _ uintptr, name *uint16, _ uintptr) uintptr {
		data, lookup = resource(module, group, name)
		return 0
	})
	kernel.NewProc("EnumResourceNamesW").Call(uintptr(module), group, first, 0)
	if lookup != nil {
		return lookup
	}
	if len(data) < 6 {
		return errors.New("missing icon group")
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	if n == 0 || len(data) < 6+n*14 {
		return errors.New("invalid icon group")
	}
	filename, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	handle, _, err := begin.Call(uintptr(unsafe.Pointer(filename)), 0)
	if handle == 0 {
		return err
	}
	defer func() {
		if handle != 0 {
			end.Call(handle, 1)
		}
	}()
	put := func(kind, id uintptr, bytes []byte) error {
		ok, _, err := update.Call(handle, kind, id, 0, uintptr(unsafe.Pointer(&bytes[0])), uintptr(len(bytes)))
		if ok == 0 {
			return err
		}
		return nil
	}
	for i := range n {
		id := uintptr(binary.LittleEndian.Uint16(data[6+i*14+12:]))
		raw, err := resource(module, icon, w.MAKEINTRESOURCE(id))
		if err != nil {
			return err
		}
		if err = put(icon, id, raw); err != nil {
			return err
		}
	}
	if err = put(group, 1, data); err != nil {
		return err
	}
	ok, _, err := end.Call(handle, 0)
	handle = 0
	if ok == 0 {
		return err
	}
	fmt.Printf("Embedded %d system icon sizes\n", n)
	return nil
}
func run() error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	m, err := windows.LoadLibraryEx(filepath.Join(dir, "SndVol.exe"), 0, 2) // LOAD_LIBRARY_AS_DATAFILE
	if err != nil {
		return err
	}
	defer windows.FreeLibrary(m)
	const staged = "temp/RVCEditor-build.exe"
	if err = copyGroup(w.HMODULE(m), staged); err != nil {
		return err
	}
	return os.Rename(staged, "RVCEditor.exe")
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
