package player

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// The OSD is drawn on a 1920×1080 canvas; mpv scales it to the screen.
const (
	canvasW = 1920
	canvasH = 1080
	safeX   = 96
)

const (
	colorText   = "#f2f4f8"
	colorDim    = "#aab1bf"
	colorAccent = "#f5a524"
	colorInk    = "#11141a"
	colorGlass  = "#161a22"
	colorLive   = "#e5484d"
	fontUI      = "Inter"
	fontMono    = "JetBrains Mono"
)

// view is everything the OSD shows at one moment.
type view struct {
	Title        string // episode or movie title
	Accent       string // the profile's theme colour (#rrggbb); amber if empty
	Context      string // e.g. "Futurama · S3 · E1" or "2019 · 2h 12m"
	Pos, Dur     float64
	Paused       bool
	Loading      bool
	ShowBar      bool    // the controls are up (they may still be fading in)
	Bar          float64 // how visible the bar is, 0–1, while it fades in and out
	Scrub        *float64
	Thumb        bool // a trickplay thumbnail is shown above the scrub position
	Now          time.Time
	Controls     []string // the control row under the bar
	Control      int      // focused control; -1 when the bar has focus
	Skip         string   // label of the skip button, if one is showing
	SkipFocused  bool     // OK presses the skip button
	UpNext       *upNextView
	Panel        *panelView
	Message      string
	MessageAlpha float64
	Pulse        *pulseView
	Live         *liveView // a Live TV channel: the bar shows the programme instead
	animating    bool      // another frame is due
}

type liveView struct {
	Start, End time.Time // the programme on now; zero when the guide doesn't know
	Next       string    // what's on after it, e.g. "8:00 PM  The National"
}

type upNextView struct {
	Title    string
	Context  string
	Seconds  int
	Progress float64 // how much of the countdown has passed, 0–1
	Image    bool
	Focus    int     // upNextPlay or upNextCredits; -1 when OK goes elsewhere
	In       float64 // how far the card has slid in, 0–1
}

type panelView struct {
	Path  string // the panels it was opened from, e.g. "Subtitles"
	Title string
	Items []item
	Row   int // focused item; -1 for none
	Hint  string
	Slide float64 // how far the panel has slid in, 0–1
	Shift float64 // the contents' slide after opening or leaving a submenu, -1–1
}

type rect struct{ X, Y, W, H float64 }

// layout is where image overlays go, in canvas coordinates.
type layout struct {
	Thumb  *rect
	UpNext *rect
}

const (
	barY             = 872
	rowY             = 952 // top of the control row
	buttonH          = 54.0
	thumbW, thumbH   = 320.0, 180.0
	upNextImgW       = 240.0
	upNextImgH       = 135.0
	upNextCardWidth  = 640.0
	upNextCardHeight = 20 + upNextImgH + 20 + buttonH + 24
	panelX           = 1184.0 // left edge of the side panel
	panelPad         = 56.0
	panelTop         = 180.0 // first item
	panelBottom      = 990.0
	panelRowH        = 64.0
	panelInfoH       = 84.0
	panelGap         = 24.0
)

func render(v view) (string, layout) {
	b := assBuilder{accent: v.Accent, alpha: 1}
	if b.accent == "" {
		b.accent = colorAccent
	}
	var lay layout

	bar := v.Bar
	if v.Scrub != nil {
		bar = 1
	}
	if bar > 0 {
		b.alpha = bar
		b.scrim(700, canvasH, false)
		b.scrim(0, 110, true)
		b.dy = -math.Round((1 - bar) * 16)
		b.text(canvasW-safeX, 64, 9, 30, colorText, 1, fontMono, 0, v.Now.Format("3:04 PM"))
		// The bar rises into place as it fades in, and sinks as it goes.
		b.dy = math.Round((1 - bar) * 28)
		drawBar(&b, v, &lay)
		if v.Scrub == nil {
			drawControls(&b, v)
		}
		b.alpha, b.dy = 1, 0
	}
	if v.Skip != "" && v.Panel == nil {
		b.pill(canvasW-safeX, lerp(1000, 700, bar), 3, 30, v.Skip, v.SkipFocused)
	}
	if v.UpNext != nil && v.Panel == nil && v.Scrub == nil {
		lay.UpNext = drawUpNext(&b, v, bar)
	}
	if v.Panel != nil {
		drawPanel(&b, v.Panel)
	}
	if v.Pulse != nil {
		drawPulse(&b, v.Pulse)
	}
	if v.Message != "" {
		x := float64(canvasW / 2)
		if v.Panel != nil {
			x = panelX / 2
		}
		b.alpha = v.MessageAlpha
		b.dy = -math.Round((1 - v.MessageAlpha) * 12)
		b.pill(x, 64, 8, 28, v.Message, false)
		b.alpha, b.dy = 1, 0
	}
	if v.Loading && v.Scrub == nil {
		b.pill(canvasW/2, canvasH/2, 5, 28, "Loading…", false)
	}
	return b.String(), lay
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

// drawPulse draws the badge that confirms play or pause in the middle of the
// screen: it pops in, holds for a moment, then grows a little as it fades.
func drawPulse(b *assBuilder, p *pulseView) {
	alpha, scale := 1.0, 1.0
	switch {
	case p.T < pulseAppearEnd:
		e := easeOut(p.T / pulseAppearEnd)
		alpha, scale = e, 0.8+0.2*e
	case p.T > pulseFadeStart:
		t := (p.T - pulseFadeStart) / (1 - pulseFadeStart)
		alpha, scale = 1-t, 1+0.15*easeOut(t)
	}
	if alpha <= 0 {
		return
	}
	b.alpha = alpha
	defer func() { b.alpha = 1 }()
	cx, cy := float64(canvasW/2), float64(canvasH/2)
	b.circle(cx, cy, 84*scale, colorGlass, 0.72)
	if p.Paused {
		w, h, gap := 18*scale, 58*scale, 16*scale
		b.roundRect(cx-gap/2-w, cy-h/2, w, h, 5*scale, colorText, 1)
		b.roundRect(cx+gap/2, cy-h/2, w, h, 5*scale, colorText, 1)
		return
	}
	// A play triangle, nudged right so it looks centred.
	s, ox := 32*scale, 7*scale
	b.shape(colorText, 1, fmt.Sprintf("m %.1f %.1f l %.1f %.1f %.1f %.1f",
		cx-s*0.8+ox, cy-s, cx+s+ox, cy, cx-s*0.8+ox, cy+s))
}

func drawBar(b *assBuilder, v view, lay *layout) {
	const x0, x1 = float64(safeX), float64(canvasW - safeX)
	if v.Live != nil {
		drawLiveBar(b, v)
		return
	}
	frac := func(t float64) float64 {
		if v.Dur <= 0 {
			return 0
		}
		return math.Max(0, math.Min(1, t/v.Dur))
	}
	px := x0 + (x1-x0)*frac(v.Pos)

	if v.Scrub == nil {
		if v.Context != "" {
			b.text(x0, barY-74, 1, 28, colorDim, 1, fontUI, 500, v.Context)
		}
		b.text(x0, barY-26, 1, 48, colorText, 1, fontUI, 700, truncate(v.Title, 60))
	}

	b.roundRect(x0, barY, x1-x0, 6, 3, colorText, 0.3)
	b.roundRect(x0, barY, px-x0, 6, 3, b.accent, 1)

	b.text(x0, barY+28, 7, 28, colorText, 1, fontMono, 0, clock(v.Pos))
	if v.Dur > 0 {
		remaining := math.Max(0, v.Dur-v.Pos)
		ends := v.Now.Add(time.Duration(remaining * float64(time.Second))).Format("3:04 PM")
		b.text(x1, barY+28, 9, 28, colorDim, 1, fontMono, 0, "-"+clock(remaining)+"  ·  ends "+ends)
	}

	if v.Scrub == nil {
		// The playhead shows while the bar has focus, so it's clear what ◀▶ will do.
		if v.Control < 0 {
			b.circle(px, barY+3, 11, colorText, 1)
		}
		return
	}
	sx := x0 + (x1-x0)*frac(*v.Scrub)
	b.circle(sx, barY+3, 12, colorText, 1)
	label := clock(*v.Scrub)
	if v.Thumb {
		tx := math.Max(x0, math.Min(x1-thumbW, sx-thumbW/2))
		ty := float64(barY) - 32 - thumbH
		b.roundRect(tx-3, ty-3, thumbW+6, thumbH+6, 13, colorText, 1)
		lay.Thumb = &rect{tx, ty, thumbW, thumbH}
		b.text(tx+thumbW/2, ty-14, 2, 34, colorText, 1, fontMono, 700, label)
	} else {
		b.pill(math.Max(x0+70, math.Min(x1-70, sx)), barY-22, 2, 30, label, false)
	}
}

// drawLiveBar shows the channel, what's on, how far into it we are and what's next.
func drawLiveBar(b *assBuilder, v view) {
	const x0, x1 = float64(safeX), float64(canvasW - safeX)
	lv := v.Live
	if v.Context != "" {
		b.text(x0, barY-74, 1, 28, colorDim, 1, fontUI, 500, v.Context)
	}
	b.text(x0, barY-26, 1, 48, colorText, 1, fontUI, 700, truncate(v.Title, 60))

	b.roundRect(x0, barY, x1-x0, 6, 3, colorText, 0.3)
	b.roundRect(x0, barY+28, 76, 34, 8, colorLive, 1)
	b.text(x0+38, barY+45, 5, 22, colorText, 1, fontUI, 800, "LIVE")
	if !lv.Start.IsZero() {
		span := lv.End.Sub(lv.Start).Seconds()
		frac := math.Max(0, math.Min(1, v.Now.Sub(lv.Start).Seconds()/span))
		b.roundRect(x0, barY, (x1-x0)*frac, 6, 3, b.accent, 1)
		b.text(x0+96, barY+28, 7, 28, colorText, 1, fontMono, 0,
			lv.Start.Local().Format("3:04")+" – "+lv.End.Local().Format("3:04 PM"))
	}
	if lv.Next != "" {
		b.text(x1, barY+28, 9, 28, colorDim, 1, fontUI, 500, truncate("Next  "+lv.Next, 70))
	}
}

func drawControls(b *assBuilder, v view) {
	x := float64(safeX)
	for i, label := range v.Controls {
		w := textWidth(label, 26) + 26*1.8
		b.button(x, rowY, w, buttonH, 26, label, i == v.Control)
		x += w + 20
	}
}

func drawUpNext(b *assBuilder, v view, bar float64) *rect {
	u := v.UpNext
	x := float64(canvasW-safeX) - upNextCardWidth
	// The card moves up out of the bar's way, and slides in from the right.
	y := math.Round(lerp(1032-upNextCardHeight, barY-120-upNextCardHeight, bar))
	b.alpha, b.dx = u.In, math.Round((1-u.In)*90)
	defer func() { b.alpha, b.dx = 1, 0 }()
	b.roundRect(x, y, upNextCardWidth, upNextCardHeight, 24, colorGlass, 0.94)
	img := &rect{x + 20, y + 20, upNextImgW, upNextImgH}
	tx := x + 20
	if u.Image {
		b.roundRect(img.X, img.Y, img.W, img.H, 12, "#000000", 0.6)
		tx += upNextImgW + 24
	} else {
		img = nil
	}
	head := "UP NEXT"
	if u.Seconds > 0 {
		head = fmt.Sprintf("UP NEXT IN %d", u.Seconds)
	}
	b.text(tx, y+22, 7, 20, b.accent, 1, fontUI, 700, head)
	b.text(tx, y+50, 7, 28, colorText, 1, fontUI, 700, truncate(u.Title, 22))
	b.text(tx, y+88, 7, 22, colorDim, 1, fontUI, 500, truncate(u.Context, 28))
	// The countdown, as a bar that fills up.
	cw := x + upNextCardWidth - 20 - tx
	b.roundRect(tx, y+138, cw, 5, 2.5, colorText, 0.2)
	b.roundRect(tx, y+138, cw*u.Progress, 5, 2.5, b.accent, 1)

	by := y + 20 + upNextImgH + 20
	bw := (upNextCardWidth - 40 - 16) / 2
	b.button(x+20, by, bw, buttonH, 24, "Watch credits", u.Focus == upNextCredits)
	b.button(x+20+bw+16, by, bw, buttonH, 24, "Play now", u.Focus == upNextPlay)
	// The thumbnail is a separate bitmap that can't fade, so it waits until the card has settled.
	if img == nil || u.In < 1 || bar != 0 && bar != 1 {
		return nil
	}
	return img
}

// panelRows returns the top of each item, starting from item first.
func panelRows(items []item, first int) []float64 {
	ys := make([]float64, len(items))
	y := panelTop
	for i := first; i < len(items); i++ {
		if items[i].gap && i > first {
			y += panelGap
		}
		ys[i] = y
		if items[i].kind == itemInfo {
			y += panelInfoH
		} else {
			y += panelRowH
		}
	}
	return ys
}

func drawPanel(b *assBuilder, pv *panelView) {
	b.alpha, b.dx = pv.Slide, math.Round((1-pv.Slide)*160)
	defer func() { b.alpha, b.dx = 1, 0 }()
	b.roundRect(panelX, -40, canvasW-panelX+40, canvasH+80, 36, colorGlass, 0.96)
	// After opening or leaving a submenu, the contents slide in from that side.
	b.dx += math.Round(pv.Shift * 56)
	b.alpha *= 1 - math.Abs(pv.Shift)*0.8
	left, right := panelX+panelPad, float64(canvasW-safeX)
	if pv.Path != "" {
		b.text(left, 96, 1, 24, colorDim, 1, fontUI, 600, pv.Path+" ›")
	}
	b.text(left, 146, 1, 44, colorText, 1, fontUI, 700, pv.Title)

	bottom := panelBottom
	if pv.Hint != "" {
		bottom -= 50
	}
	// Scroll just far enough to keep the focused item in view.
	first := 0
	for pv.Row >= 0 && first < pv.Row {
		ys := panelRows(pv.Items, first)
		if ys[pv.Row]+panelRowH <= bottom {
			break
		}
		first++
	}
	ys := panelRows(pv.Items, first)
	for i := first; i < len(pv.Items); i++ {
		it := pv.Items[i]
		y := ys[i]
		h := panelRowH
		if it.kind == itemInfo {
			h = panelInfoH
		}
		if y+h > bottom+8 {
			break
		}
		if it.kind == itemInfo {
			b.text(left, y+6, 7, 22, colorDim, 1, fontUI, 600, it.label)
			b.text(left, y+36, 7, 28, colorText, 1, fontMono, 0, truncate(it.value, 38))
			continue
		}
		focused := i == pv.Row
		fg, sub := colorText, colorDim
		if focused {
			b.roundRect(left-20, y, right-left+40, panelRowH-8, 16, colorText, 1)
			fg, sub = colorInk, colorInk
		}
		mid := y + (panelRowH-8)/2
		if it.kind == itemChoice && it.on {
			check := b.accent
			if focused {
				check = colorInk
			}
			b.text(left, mid, 4, 28, check, 1, fontUI, 700, "✓")
		}
		weight := 500
		if focused {
			weight = 600
		}
		b.text(left+44, mid, 4, 28, fg, 1, fontUI, weight, truncate(it.label, 26))
		switch it.kind {
		case itemMenu:
			b.text(right, mid, 6, 26, sub, 1, fontUI, 500, it.value+"  ›")
		case itemStep:
			b.text(right, mid, 6, 26, sub, 1, fontMono, 0, "‹ "+it.value+" ›")
		case itemToggle:
			track, knob := colorText, colorText
			opacity := 0.25
			if it.on {
				track, opacity = b.accent, 1
			}
			if focused && !it.on {
				track, knob = colorInk, colorText
			}
			b.roundRect(right-64, mid-17, 64, 34, 17, track, opacity)
			kx := right - 47
			if it.on {
				kx = right - 17
			}
			b.circle(kx, mid, 13, knob, 1)
		}
	}
	if pv.Hint != "" {
		b.text(left, panelBottom, 1, 22, colorDim, 1, fontUI, 500, pv.Hint)
	}
}

// clock formats seconds as m:ss or h:mm:ss.
func clock(sec float64) string {
	s := int(math.Max(0, sec))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// assBuilder writes ASS events. Every event is absolutely positioned on the canvas.
type assBuilder struct {
	strings.Builder
	accent string
	alpha  float64 // multiplies every opacity; for fading groups in and out
	dx, dy float64 // moves everything drawn; for sliding groups
}

func assColor(hex string) string {
	hex = strings.TrimPrefix(hex, "#")
	return "&H" + strings.ToUpper(hex[4:6]+hex[2:4]+hex[0:2]) + "&"
}

func assAlpha(opacity float64) string {
	return fmt.Sprintf("&H%02X&", int(math.Round(255*(1-math.Max(0, math.Min(1, opacity))))))
}

func (b *assBuilder) event(s string) {
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(s)
}

func (b *assBuilder) shape(color string, opacity float64, path string) {
	b.event(`{\an7\pos(0,0)\bord0\shad0\1c` + assColor(color) + `\1a` + assAlpha(opacity*b.alpha) + `\p1}` + path + `{\p0}`)
}

// text draws s anchored at (x, y) using ASS numpad alignment (7 = top left, 5 = centre…).
func (b *assBuilder) text(x, y float64, align, size int, color string, opacity float64, font string, weight int, s string) {
	w := ""
	if weight > 0 {
		w = fmt.Sprintf(`\b%d`, weight)
	}
	b.event(fmt.Sprintf(`{\an%d\pos(%.0f,%.0f)\fn%s\fs%d%s\bord0\shad0\1c%s\1a%s}%s`,
		align, x+b.dx, y+b.dy, font, size, w, assColor(color), assAlpha(opacity*b.alpha), escapeASS(s)))
}

func (b *assBuilder) roundRect(x, y, w, h, r float64, color string, opacity float64) {
	if w <= 0 || h <= 0 {
		return
	}
	r = math.Min(r, math.Min(w, h)/2)
	x, y = x+b.dx, y+b.dy
	k := r * 0.4477 // distance of bezier control points from the corner
	p := fmt.Sprintf("m %.1f %.1f l %.1f %.1f b %.1f %.1f %.1f %.1f %.1f %.1f l %.1f %.1f b %.1f %.1f %.1f %.1f %.1f %.1f l %.1f %.1f b %.1f %.1f %.1f %.1f %.1f %.1f l %.1f %.1f b %.1f %.1f %.1f %.1f %.1f %.1f",
		x+r, y, x+w-r, y, x+w-k, y, x+w, y+k, x+w, y+r,
		x+w, y+h-r, x+w, y+h-k, x+w-k, y+h, x+w-r, y+h,
		x+r, y+h, x+k, y+h, x, y+h-k, x, y+h-r,
		x, y+r, x, y+k, x+k, y, x+r, y)
	b.shape(color, opacity, p)
}

func (b *assBuilder) circle(cx, cy, r float64, color string, opacity float64) {
	b.roundRect(cx-r, cy-r, 2*r, 2*r, r, color, opacity)
}

// scrim darkens a horizontal band with one heavily blurred rectangle, which
// fades smoothly towards the middle of the screen.
func (b *assBuilder) scrim(y0, y1 float64, top bool) {
	const blur = 90
	if top {
		y0 -= 2 * blur
	} else {
		y1 += 2 * blur
	}
	b.event(fmt.Sprintf(`{\an7\pos(0,0)\bord0\shad0\blur%d\1c&H000000&\1a%s\p1}m %d %.0f l %d %.0f %d %.0f %d %.0f{\p0}`,
		blur, assAlpha(0.6*b.alpha), -blur, y0, canvasW+blur, y0, canvasW+blur, y1, -blur, y1))
}

// pill draws a rounded label; align picks which point of the pill (x, y) is.
func (b *assBuilder) pill(x, y float64, align, size int, label string, focused bool) {
	w := textWidth(label, size) + float64(size)*1.6
	h := float64(size) * 1.9
	// Convert the anchor to the pill's top-left corner.
	switch align % 3 {
	case 0:
		x -= w
	case 2:
		x -= w / 2
	}
	switch {
	case align <= 3:
		y -= h
	case align <= 6:
		y -= h / 2
	}
	b.pillAt(x, y+h, 1, size, label, focused)
}

func (b *assBuilder) pillAt(x, y float64, _ int, size int, label string, focused bool) {
	w := textWidth(label, size) + float64(size)*1.6
	h := float64(size) * 1.9
	if focused {
		b.button(x, y-h, w, h, size, label, true)
		return
	}
	b.roundRect(x, y-h, w, h, h/2, colorGlass, 0.9)
	b.text(x+w/2, y-h/2, 5, size, colorText, 1, fontUI, 600, label)
}

// button draws a rounded button. The focused one is white with an accent ring,
// so it's obvious which one OK presses.
func (b *assBuilder) button(x, y, w, h float64, size int, label string, focused bool) {
	if focused {
		const ring = 4
		b.roundRect(x-ring-2, y-ring-2, w+2*ring+4, h+2*ring+4, (h+2*ring+4)/2, b.accent, 1)
		b.roundRect(x-2, y-2, w+4, h+4, (h+4)/2, colorGlass, 1)
		b.roundRect(x, y, w, h, h/2, colorText, 1)
		b.text(x+w/2, y+h/2, 5, size, colorInk, 1, fontUI, 700, label)
		return
	}
	b.roundRect(x, y, w, h, h/2, colorText, 0.16)
	b.text(x+w/2, y+h/2, 5, size, colorText, 0.92, fontUI, 600, label)
}

// textWidth estimates rendered width; Inter averages about 0.56em per character.
func textWidth(s string, size int) float64 {
	return float64(len([]rune(s))) * float64(size) * 0.56
}

func escapeASS(s string) string {
	s = strings.ReplaceAll(s, `\`, "\\\u200b")
	s = strings.ReplaceAll(s, "{", `\{`)
	s = strings.ReplaceAll(s, "}", `\}`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
