package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	w "github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// IFileSaveDialog inherits IFileDialog. Keep the native method order through
// SetDefaultExtension. The UI thread owns the COM apartment.
type fileDialogVtbl struct {
	w.IUnknownVtbl
	show, setFileTypes, setFileTypeIndex, getFileTypeIndex                 uintptr
	advise, unadvise, setOptions, getOptions                               uintptr
	setDefaultFolder, setFolder, getFolder, getCurrentSelection            uintptr
	setFileName, getFileName, setTitle, setOKButtonLabel, setFileNameLabel uintptr
	getResult, addPlace, setDefaultExtension                               uintptr
}

type shellItemVtbl struct {
	w.IUnknownVtbl
	bindToHandler, getParent, getDisplayName uintptr
}

func dialogError(method string, hr uintptr) error {
	return fmt.Errorf("%s (0x%08X)", method, uint32(hr))
}

func saveWAVDialog(owner w.HWND, name string) (string, error) {
	clsid := w.CLSID{Data1: 0xc0b4e2f3, Data2: 0xba21, Data3: 0x4773, Data4: [8]byte{0x8d, 0xba, 0x33, 0x5e, 0xc9, 0x46, 0xeb, 0x8b}}
	iid := w.IID{Data1: 0x84bccd23, Data2: 0x5fde, Data3: 0x4cdb, Data4: [8]byte{0xae, 0xa4, 0xaf, 0x64, 0xb8, 0x3d, 0x78, 0xab}}
	var dialog unsafe.Pointer
	if hr := w.CoCreateInstance(&clsid, nil, w.CLSCTX_INPROC_SERVER, &iid, &dialog); hr < 0 {
		return "", dialogError("IFileSaveDialog", uintptr(hr))
	}
	v := *(**fileDialogVtbl)(dialog)
	defer syscall.SyscallN(v.Release, uintptr(dialog))
	const (
		overwritePrompt  = 0x2
		strictFileTypes  = 0x4
		noChangeDir      = 0x8
		forceFileSystem  = 0x40
		pathMustExist    = 0x800
		noTestFileCreate = 0x10000
		cancelled        = 0x800704c7
	)
	// Windows remembers the last export folder. Pass only a suggested name,
	// never a project path that could override the folder chosen in the dialog.
	flags := overwritePrompt | strictFileTypes | noChangeDir | forceFileSystem | pathMustExist | noTestFileCreate
	if hr, _, _ := syscall.SyscallN(v.setOptions, uintptr(dialog), uintptr(flags)); int32(hr) < 0 {
		return "", dialogError("SetOptions", hr)
	}
	filter := struct{ name, pattern *uint16 }{str("WAV • PCM 24-bit"), str("*.wav")}
	hr, _, _ := syscall.SyscallN(v.setFileTypes, uintptr(dialog), 1, uintptr(unsafe.Pointer(&filter)))
	runtime.KeepAlive(filter)
	if int32(hr) < 0 {
		return "", dialogError("SetFileTypes", hr)
	}
	if hr, _, _ := syscall.SyscallN(v.setDefaultExtension, uintptr(dialog), uintptr(unsafe.Pointer(str("wav")))); int32(hr) < 0 {
		return "", dialogError("SetDefaultExtension", hr)
	}
	if hr, _, _ := syscall.SyscallN(v.setFileName, uintptr(dialog), uintptr(unsafe.Pointer(str(name)))); int32(hr) < 0 {
		return "", dialogError("SetFileName", hr)
	}
	hr, _, _ = syscall.SyscallN(v.show, uintptr(dialog), uintptr(owner))
	if uint32(hr) == cancelled {
		return "", nil
	}
	if int32(hr) < 0 {
		return "", dialogError("Show", hr)
	}
	var item unsafe.Pointer
	if hr, _, _ := syscall.SyscallN(v.getResult, uintptr(dialog), uintptr(unsafe.Pointer(&item))); int32(hr) < 0 {
		return "", dialogError("GetResult", hr)
	}
	shell := *(**shellItemVtbl)(item)
	defer syscall.SyscallN(shell.Release, uintptr(item))
	const sigdnFileSysPath = 0x80058000
	var path *uint16
	if hr, _, _ := syscall.SyscallN(shell.getDisplayName, uintptr(item), sigdnFileSysPath, uintptr(unsafe.Pointer(&path))); int32(hr) < 0 {
		return "", dialogError("GetDisplayName", hr)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}
