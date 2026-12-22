package player

import (
	"math"
	"time"
)

// The OSD animates by redrawing: mpv renders overlays at a fixed time, so ASS
// \fad and \t don't run. While something is moving, redraw asks for another
// frame every frameInterval.
const (
	frameInterval = 33 * time.Millisecond

	barIn, barOut  = 200 * time.Millisecond, 260 * time.Millisecond
	panelIn        = 240 * time.Millisecond
	submenuIn      = 180 * time.Millisecond
	upNextIn       = 320 * time.Millisecond
	msgIn, msgOut  = 150 * time.Millisecond, 250 * time.Millisecond
	pulseLength    = 800 * time.Millisecond
	pulseAppearEnd = 0.18 // share of the pulse spent popping in
	pulseFadeStart = 0.55 // share of the pulse after which it fades away
)

// fade eases something on or off screen, and turns around smoothly if it
// changes its mind halfway.
type fade struct {
	on   bool
	at   time.Time
	from float64
	d    time.Duration
}

// set records whether the thing should be visible and returns how visible it
// is now, 0–1, before easing.
func (f *fade) set(on bool, now time.Time, in, out time.Duration) float64 {
	if on != f.on {
		f.from = f.level(now)
		f.on, f.at = on, now
		f.d = out
		if on {
			f.d = in
		}
	}
	return f.level(now)
}

func (f *fade) level(now time.Time) float64 {
	target := 0.0
	if f.on {
		target = 1
	}
	if f.at.IsZero() || f.d <= 0 {
		return target
	}
	t := math.Min(1, math.Max(0, now.Sub(f.at).Seconds()/f.d.Seconds()))
	return f.from + (target-f.from)*t
}

// motion is what the OSD remembers between frames to animate.
type motion struct {
	bar, panel, upNext fade
	depth              int // how many panels were open
	depthAt            time.Time
	depthDir           float64 // +1 went deeper, -1 came back
	msgAt              time.Time
	pulseAt            time.Time
	pulsePaused        bool
}

// easeOut decelerates towards the end, like things settling into place.
func easeOut(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	return 1 - math.Pow(1-t, 3)
}

func progress(now, since time.Time, d time.Duration) float64 {
	if since.IsZero() {
		return 1
	}
	return math.Min(1, math.Max(0, now.Sub(since).Seconds()/d.Seconds()))
}

// pulseView is the play/pause badge that pops up in the middle of the screen.
type pulseView struct {
	Paused bool
	T      float64 // how far through the animation, 0–1
}

// animate fills in the view's animation state and reports whether another
// frame is needed.
func (s *session) animate(v *view, barOn bool, now time.Time) bool {
	m := &s.motion
	moving := false
	step := func(x float64) float64 {
		if x > 0 && x < 1 {
			moving = true
		}
		return x
	}

	v.Bar = easeOut(step(m.bar.set(barOn, now, barIn, barOut)))

	if v.Panel != nil {
		v.Panel.Slide = easeOut(step(m.panel.set(true, now, panelIn, 0)))
		if n := len(s.panels); n != m.depth {
			if m.depth > 0 {
				m.depthAt = now
				m.depthDir = 1
				if n < m.depth {
					m.depthDir = -1
				}
			}
			m.depth = n
		}
		if t := step(progress(now, m.depthAt, submenuIn)); t < 1 {
			v.Panel.Shift = m.depthDir * (1 - easeOut(t))
		}
	} else {
		m.panel, m.depth = fade{}, 0
	}

	if v.UpNext != nil {
		v.UpNext.In = easeOut(step(m.upNext.set(true, now, upNextIn, 0)))
	} else {
		m.upNext = fade{}
	}

	if v.Message != "" {
		in := step(progress(now, m.msgAt, msgIn))
		out := 1.0
		if left := s.msgUntil.Sub(now); left < msgOut {
			out = math.Max(0, left.Seconds()/msgOut.Seconds())
			moving = true
		}
		v.MessageAlpha = math.Min(easeOut(in), out)
	}

	if t := progress(now, m.pulseAt, pulseLength); t < 1 {
		v.Pulse = &pulseView{Paused: m.pulsePaused, T: t}
		moving = true
	}
	return moving
}
