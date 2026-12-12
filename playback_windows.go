package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var winmm = syscall.NewLazyDLL("winmm.dll")
var waveOpen = winmm.NewProc("waveOutOpen")
var wavePrepare = winmm.NewProc("waveOutPrepareHeader")
var waveWrite = winmm.NewProc("waveOutWrite")
var waveUnprepare = winmm.NewProc("waveOutUnprepareHeader")
var waveReset = winmm.NewProc("waveOutReset")
var waveClose = winmm.NewProc("waveOutClose")
var wavePosition = winmm.NewProc("waveOutGetPosition")

type outputDevice struct {
	Name, ID string
	// WinMM IDs can change when headphones are connected. Zero means WAVE_MAPPER.
	Number int
}

var waveMessage = winmm.NewProc("waveOutMessage")
var waveCaps = winmm.NewProc("waveOutGetDevCapsW")
var waveCount = winmm.NewProc("waveOutGetNumDevs")

func endpointID(number uintptr) string {
	// mmddk.h, DRV_QUERYFUNCTIONINSTANCEIDSIZE / DRV_QUERYFUNCTIONINSTANCEID
	var size uint32
	if code, _, _ := waveMessage.Call(number, 0x812, uintptr(unsafe.Pointer(&size)), 0); code != 0 || size < 2 || size > 65536 {
		return ""
	}
	id := make([]uint16, (size+1)/2)
	if code, _, _ := waveMessage.Call(number, 0x811, uintptr(unsafe.Pointer(&id[0])), uintptr(size)); code != 0 {
		return ""
	}
	return syscall.UTF16ToString(id)
}
func devices() []outputDevice {
	out := []outputDevice{{Name: tr("Default device", "По умолчанию", "默认设备")}}
	count, _, _ := waveCount.Call()
	for i := uintptr(0); i < count; i++ {
		var caps struct {
			ID, Version                uint32
			Name                       [32]uint16
			Formats, Channels, Support uint32
		}
		code, _, _ := waveCaps.Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps))
		if code != 0 {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(caps.Name[:]))
		if name == "" {
			continue
		}
		out = append(out, outputDevice{name, endpointID(i), int(i) + 1})
	}
	return out
}
func (u *window) refreshDevices() int {
	scan := u.scanDevices
	if scan == nil {
		scan = devices
	}
	u.devices = scan()
	selected := 0
	for i, d := range u.devices {
		if u.s.DeviceID != "" && d.ID == u.s.DeviceID || u.s.DeviceID == "" && u.s.Device == d.Name {
			selected = i
			break
		}
	}
	u.s.Device = u.devices[selected].Name
	u.s.DeviceID = u.devices[selected].ID
	return selected
}

type waveHeader struct {
	data             *int16
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}
type buffer struct {
	header   waveHeader
	pcm      []int16
	prepared bool
}
type player struct {
	h                        uintptr
	pinned                   runtime.Pinner
	audio                    Audio
	mode                     string
	origin, start, end, next int
	lastPos                  int
	blocks                   [4]buffer
	scratch                  audioBuffer
}

func (p *player) stop() {
	if p.h == 0 {
		return
	}
	waveReset.Call(p.h)
	for i := range p.blocks {
		b := &p.blocks[i]
		if b.prepared {
			waveUnprepare.Call(p.h, uintptr(unsafe.Pointer(&b.header)), unsafe.Sizeof(b.header))
		}
	}
	waveClose.Call(p.h)
	p.pinned.Unpin()
	*p = player{}
}
func (p *player) play(audio Audio, start, end, device int, mode string) error {
	p.stop()
	if start < 0 || start >= end || end > audio.frames() {
		return nil
	}
	p.audio = audio
	p.mode = mode
	p.origin, p.start, p.lastPos = start, start, start
	p.next = start
	p.end = end
	format := struct {
		Tag, Channels      uint16
		Rate, Bytes        uint32
		Align, Bits, Extra uint16
	}{1, 1, uint32(audio.Rate), uint32(audio.Rate * 2), 2, 16, 0}
	code, _, _ := waveOpen.Call(uintptr(unsafe.Pointer(&p.h)), uintptr(uint32(device-1)), uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if code != 0 {
		*p = player{}
		return fmt.Errorf("waveOutOpen: %d", code)
	}
	for i := range p.blocks {
		b := &p.blocks[i]
		b.pcm = make([]int16, audio.Rate/20)
		b.header.data = &b.pcm[0]
		p.pinned.Pin(&b.header)
		p.pinned.Pin(b.header.data)
	}
	return p.fill()
}

// Called by the window timer only while playing. No full-size playback copy.
func (p *player) fill() error {
	pending := false
	for i := range p.blocks {
		b := &p.blocks[i]
		h := &b.header
		ptr := uintptr(unsafe.Pointer(h))
		size := unsafe.Sizeof(*h)
		if b.prepared {
			if h.flags&1 == 0 {
				pending = true
				continue
			}
			waveUnprepare.Call(p.h, ptr, size)
			b.prepared = false
		}
		if p.next >= p.end {
			continue
		}
		n := min(len(b.pcm), p.end-p.next)
		part, err := p.audio.rangeAudio(p.next, p.next+n, &p.scratch)
		if err != nil {
			p.stop()
			return err
		}
		for j := range n {
			b.pcm[j] = int16(max(-32768, min(32767, part.sample(j, p.mode)*32768)))
		}
		h.length = uint32(n * 2)
		h.flags = 0
		code, _, _ := wavePrepare.Call(p.h, ptr, size)
		if code == 0 {
			b.prepared = true
			code, _, _ = waveWrite.Call(p.h, ptr, size)
		}
		if code != 0 {
			p.stop()
			return fmt.Errorf("waveOutWrite: %d", code)
		}
		p.next += n
		pending = true
	}
	if !pending {
		p.stop()
	}
	return nil
}
func (p *player) position() int {
	if p.h == 0 {
		return -1
	}
	t := [3]uint32{2}
	code, _, _ := wavePosition.Call(p.h, uintptr(unsafe.Pointer(&t)), unsafe.Sizeof(t))
	if code != 0 {
		return p.lastPos
	}
	return p.reportPosition(t[0], t[1])
}

// A driver may use milliseconds or bytes instead of samples. Never allow
// a late or invalid reading to send the playhead outside submitted audio.
func (p *player) reportPosition(unit, value uint32) int {
	frames := int(value)
	switch unit {
	case 1:
		frames = frames * p.audio.Rate / 1000
	case 2:
	case 4:
		frames /= 2
	default:
		return p.lastPos
	}
	if pos := p.start + frames; pos >= p.lastPos && pos <= p.next {
		p.lastPos = pos
	}
	return p.lastPos
}
