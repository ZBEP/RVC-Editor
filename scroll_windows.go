package main

import (
	"math"
	"time"

	w "github.com/lxn/win"
)

const (
	horizontalWheel = 0x020e // WM_MOUSEHWHEEL
	wheelUnit       = 120
	motionTimer     = 2 // playback owns timer 1
	motionDuration  = 90 * time.Millisecond
	fastDuration    = 45 * time.Millisecond
	frameInterval   = 15 * time.Millisecond
	scrollStep      = .03
	zoomStep        = 1.20
)

type viewMotion struct {
	started, lastFrame time.Time
	duration           time.Duration
	direction          int
	from, target       float64
	zoom               bool
	x, anchor          int
}

func (u *window) wheel(x, y, delta int, horizontal bool) {
	p := u.p
	if u.cancel != nil || u.batchPage || p == nil || y < top || y >= u.bottom() || u.drag.kind != "" || u.pressed != "" {
		return
	}
	zoom := !horizontal && key(w.VK_CONTROL)
	if horizontal || zoom || key(w.VK_SHIFT) || y >= u.middle() {
		u.versionWheel = 0
		if horizontal {
			delta = -delta
		}
		u.moveView(x, delta, zoom, time.Now())
		return
	}
	// A precision wheel can send many partial deltas per detent. Versions
	// are discrete edits, so wait for a whole step before applying one.
	u.stopMotion()
	pos := u.sample(x)
	g := u.barAt(x, y)
	if g == nil {
		g = p.at(pos)
	}
	if g == nil {
		u.versionWheel = 0
		return
	}
	u.versionWheel += delta
	steps := u.versionWheel / wheelUnit
	u.versionWheel %= wheelUnit
	if steps != 0 {
		n := len(g.Files)
		if n > 1 && steps%n != 0 {
			u.version(g, (g.Active-steps%n+n)%n, true)
		}
	}
}

// Keep wheel cadence independent of rendering. A slow notch is always 3%.
// Only sustained, same-direction detents accelerate. Precision devices
// already supply small deltas and often send their own momentum.
type wheelHistory struct {
	last      time.Time
	direction int
	zoom      bool
	run       int
	remainder float64
}

func (h *wheelHistory) response(delta int, zoom bool, now time.Time) (float64, time.Duration) {
	units := float64(delta) / wheelUnit
	direction := 1
	if delta < 0 {
		direction = -1
	}
	gap := now.Sub(h.last)
	if direction != h.direction || zoom != h.zoom || gap < 0 || gap >= 120*time.Millisecond {
		h.run = 0
		h.remainder = 0
	}
	if delta%wheelUnit != 0 {
		h.last, h.direction, h.zoom, h.run = now, direction, zoom, 0
		return units, frameInterval
	}
	speed := 0.0
	if h.run > 0 {
		speed = min(1., float64(120*time.Millisecond-gap)/float64(90*time.Millisecond))
	}
	steps := abs(delta / wheelUnit)
	if !zoom {
		// Ramp up over four detents. Coalesced wheel messages carry more
		// than one detent, so account for each instead of counting events.
		gain := 0.
		for i := range steps {
			gain += 1 + min(2., float64(h.run+i)*.5)*speed
		}
		units = float64(direction) * gain
	}
	h.last, h.direction, h.zoom, h.run = now, direction, zoom, min(4, h.run+steps)
	return units, motionDuration - time.Duration(float64(motionDuration-fastDuration)*speed)
}

func (u *window) moveView(x, delta int, zoom bool, now time.Time) {
	if delta == 0 {
		return
	}
	p := u.p
	x = max(gutter, min(x, u.width-14))
	units, duration := u.wheelHistory.response(delta, zoom, now)
	direction := u.wheelHistory.direction
	m := viewMotion{started: now, lastFrame: now, duration: duration, zoom: zoom, x: x, direction: direction}
	old := u.motion
	active := !old.started.IsZero()
	// Discard any outstanding travel on reversal. Otherwise a backward
	// notch can still move the view forward for several frames.
	continuing := active && old.zoom == zoom && old.direction == direction
	if continuing {
		m.started = old.lastFrame
		m.lastFrame = old.lastFrame
	}
	if zoom {
		m.anchor = u.sample(x)
		m.from = p.Zoom
		base := m.from
		if continuing {
			base = old.target
			if x == old.x {
				m.anchor = old.anchor
			}
		}
		m.target = max(1, min(float64(p.n())/50, base*math.Pow(zoomStep, units)))
	} else {
		m.from = float64(p.Offset)
		base := m.from + u.wheelHistory.remainder
		if continuing {
			base = old.target
		}
		u.wheelHistory.remainder = 0
		visible := p.visible()
		m.target = max(0, min(float64(p.n()-visible), base-units*float64(visible)*scrollStep))
	}
	if m.target == m.from {
		u.stopMotion()
		return
	}
	u.motion = m
	if !active && u.h != 0 && w.SetTimer(u.h, motionTimer, uint32(frameInterval/time.Millisecond), 0) == 0 {
		u.advanceMotion(now.Add(duration))
	}
}

func (u *window) advanceMotion(now time.Time) {
	m, p := u.motion, u.p
	if m.started.IsZero() {
		return
	}
	if p == nil || u.batchPage || u.cancel != nil || u.drag.kind != "" {
		u.stopMotion()
		return
	}
	u.motion.lastFrame = now
	t := max(0., min(1., float64(now.Sub(m.started))/float64(m.duration)))
	fraction := t * (2 - t)
	oldOffset, oldVisible := p.Offset, p.visible()
	if m.zoom {
		p.Zoom = m.from * math.Pow(m.target/m.from, fraction)
		if t >= 1 {
			p.Zoom = m.target
		}
		p.Offset = m.anchor - u.frameOffset(m.x)
	} else {
		p.Offset = int(math.Round(m.from + (m.target-m.from)*fraction))
	}
	p.clamp()
	if t >= 1 {
		if !m.zoom {
			u.wheelHistory.remainder = m.target - float64(p.Offset)
		}
		u.finishMotion()
	}
	if m.zoom {
		if p.Offset != oldOffset || p.visible() != oldVisible || t >= 1 {
			u.invalidate()
		}
	} else if p.Offset != oldOffset {
		u.invalidateTracks()
	}
}

func (u *window) stopMotion() {
	u.wheelHistory = wheelHistory{}
	u.finishMotion()
}

func (u *window) finishMotion() {
	if u.motion.started.IsZero() {
		return
	}
	if u.h != 0 {
		w.KillTimer(u.h, motionTimer)
	}
	u.motion = viewMotion{}
}
