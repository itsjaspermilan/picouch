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
	barY    = 968
)

const (
	colorText   = "#f2f4f8"
	colorDim    = "#aab1bf"
	colorAccent = "#f5a524"
	colorInk    = "#11141a"
	colorGlass  = "#161a22"
	fontUI      = "Inter"
	fontMono    = "JetBrains Mono"
)

// view is everything the OSD shows at one moment.
type view struct {
	Title    string // episode or movie title
	Accent   string // the profile's theme colour (#rrggbb); amber if empty
	Context  string // e.g. "Futurama · S3 · E1" or "2019 · 2h 12m"
	Pos, Dur float64
	Paused   bool
	Loading  bool
	ShowBar  bool
	Scrub    *float64
	Thumb    bool // a trickplay thumbnail is shown above the scrub position
	Now      time.Time
	Skip     string // label of the skip button, if one is showing
	UpNext   *upNextView
	Menu     *menuView
	Message  string
}

type upNextView struct {
	Title   string
	Context string
	Seconds int
	Image   bool
}

type menuView struct {
	Columns []menuColumn
	Col     int
}

type menuColumn struct {
	Title    string
	Items    []string
	Selected int // item currently in use
	Row      int // focused row
}

type rect struct{ X, Y, W, H float64 }

// layout is where image overlays go, in canvas coordinates.
type layout struct {
	Thumb  *rect
	UpNext *rect
}

const (
	thumbW, thumbH   = 320.0, 180.0
	upNextImgW       = 240.0
	upNextImgH       = 135.0
	menuVisibleRows  = 8
	menuRowHeight    = 56.0
	menuColumnWidth  = 560.0
	upNextCardWidth  = 600.0
	upNextCardHeight = 175.0
)

func render(v view) (string, layout) {
	b := assBuilder{accent: v.Accent}
	if b.accent == "" {
		b.accent = colorAccent
	}
	var lay layout

	if v.ShowBar || v.Scrub != nil {
		b.scrim(820, canvasH, false)
		b.scrim(0, 110, true)
		b.text(canvasW-safeX, 64, 9, 30, colorText, 1, fontMono, 0, v.Now.Format("3:04 PM"))
		drawBar(&b, v, &lay)
	}
	if v.Skip != "" && v.Menu == nil {
		y := 920.0
		if v.ShowBar || v.Scrub != nil {
			y = 780
		}
		b.pill(canvasW-safeX, y, 9, 30, v.Skip, true)
	}
	if v.UpNext != nil && v.Menu == nil && v.Scrub == nil {
		lay.UpNext = drawUpNext(&b, v)
	}
	if v.Menu != nil {
		b.scrim(0, 560, true)
		drawMenu(&b, v.Menu)
	} else if v.Message != "" {
		b.pill(canvasW/2, 64, 8, 28, v.Message, false)
	}
	if v.Loading && v.Scrub == nil {
		b.pill(canvasW/2, canvasH/2, 5, 28, "Loading…", false)
	}
	return b.String(), lay
}

func drawBar(b *assBuilder, v view, lay *layout) {
	const x0, x1 = float64(safeX), float64(canvasW - safeX)
	frac := func(t float64) float64 {
		if v.Dur <= 0 {
			return 0
		}
		return math.Max(0, math.Min(1, t/v.Dur))
	}
	px := x0 + (x1-x0)*frac(v.Pos)

	if v.Scrub == nil {
		if v.Context != "" {
			b.text(x0, 880, 1, 28, colorDim, 1, fontUI, 500, v.Context)
		}
		b.text(x0, 940, 1, 48, colorText, 1, fontUI, 700, truncate(v.Title, 60))
	}

	b.roundRect(x0, barY, x1-x0, 6, 3, colorText, 0.3)
	b.roundRect(x0, barY, px-x0, 6, 3, b.accent, 1)

	left := clock(v.Pos)
	if v.Paused {
		b.roundRect(x0, 1000, 7, 24, 2, colorText, 1)
		b.roundRect(x0+13, 1000, 7, 24, 2, colorText, 1)
		left = "     " + left
	}
	b.text(x0, 996, 7, 28, colorText, 1, fontMono, 0, left)
	if v.Dur > 0 {
		remaining := math.Max(0, v.Dur-v.Pos)
		ends := v.Now.Add(time.Duration(remaining * float64(time.Second))).Format("3:04 PM")
		b.text(x1, 996, 9, 28, colorDim, 1, fontMono, 0, "-"+clock(remaining)+"  ·  ends "+ends)
	}

	if v.Scrub == nil {
		if v.Paused {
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

func drawUpNext(b *assBuilder, v view) *rect {
	u := v.UpNext
	x := float64(canvasW-safeX) - upNextCardWidth
	y := 760.0
	if v.ShowBar {
		y = 640
	}
	b.roundRect(x, y, upNextCardWidth, upNextCardHeight, 22, colorGlass, 0.92)
	var img *rect
	tx := x + 20
	if u.Image {
		img = &rect{x + 20, y + 20, upNextImgW, upNextImgH}
		b.roundRect(img.X, img.Y, img.W, img.H, 12, "#000000", 0.6)
		tx = x + 20 + upNextImgW + 24
	}
	b.text(tx, y+22, 7, 20, b.accent, 1, fontUI, 700, "UP NEXT")
	b.text(tx, y+48, 7, 28, colorText, 1, fontUI, 700, truncate(u.Title, 22))
	b.text(tx, y+84, 7, 22, colorDim, 1, fontUI, 500, truncate(u.Context, 28))
	label := "Play now"
	if u.Seconds > 0 {
		label = fmt.Sprintf("Playing in %d", u.Seconds)
	}
	b.pillAt(tx, y+upNextCardHeight-20, 1, 24, label, true)
	return img
}

func drawMenu(b *assBuilder, m *menuView) {
	n := len(m.Columns)
	total := float64(n) * menuColumnWidth
	x := (canvasW - total) / 2
	rows := 0
	for _, c := range m.Columns {
		rows = max(rows, min(len(c.Items), menuVisibleRows))
	}
	h := 96 + float64(rows)*menuRowHeight + 20
	b.roundRect(x-20, 48, total+40, h, 28, colorGlass, 0.92)
	for ci, c := range m.Columns {
		cx := x + float64(ci)*menuColumnWidth
		headColor := colorDim
		if ci == m.Col {
			headColor = colorText
		}
		b.text(cx+24, 76, 7, 26, headColor, 1, fontUI, 700, c.Title)
		first := 0
		if c.Row >= menuVisibleRows {
			first = c.Row - menuVisibleRows + 1
		}
		for i := first; i < len(c.Items) && i < first+menuVisibleRows; i++ {
			ry := 124 + float64(i-first)*menuRowHeight
			focused := ci == m.Col && i == c.Row
			fg := colorText
			if focused {
				b.roundRect(cx+8, ry, menuColumnWidth-16, menuRowHeight-6, 14, colorText, 1)
				fg = colorInk
			}
			if i == c.Selected {
				check := b.accent
				if focused {
					check = colorInk
				}
				b.text(cx+28, ry+(menuRowHeight-6)/2, 4, 28, check, 1, fontUI, 700, "✓")
			}
			b.text(cx+64, ry+(menuRowHeight-6)/2, 4, 28, fg, 1, fontUI, 500, truncate(c.Items[i], 30))
		}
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
	b.event(`{\an7\pos(0,0)\bord0\shad0\1c` + assColor(color) + `\1a` + assAlpha(opacity) + `\p1}` + path + `{\p0}`)
}

// text draws s anchored at (x, y) using ASS numpad alignment (7 = top left, 5 = centre…).
func (b *assBuilder) text(x, y float64, align, size int, color string, opacity float64, font string, weight int, s string) {
	w := ""
	if weight > 0 {
		w = fmt.Sprintf(`\b%d`, weight)
	}
	b.event(fmt.Sprintf(`{\an%d\pos(%.0f,%.0f)\fn%s\fs%d%s\bord0\shad0\1c%s\1a%s}%s`,
		align, x, y, font, size, w, assColor(color), assAlpha(opacity), escapeASS(s)))
}

func (b *assBuilder) roundRect(x, y, w, h, r float64, color string, opacity float64) {
	if w <= 0 || h <= 0 {
		return
	}
	r = math.Min(r, math.Min(w, h)/2)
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
		blur, assAlpha(0.6), -blur, y0, canvasW+blur, y0, canvasW+blur, y1, -blur, y1))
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
	bg, fg, opacity := colorGlass, colorText, 0.9
	if focused {
		bg, fg, opacity = colorText, colorInk, 1
	}
	b.roundRect(x, y-h, w, h, h/2, bg, opacity)
	b.text(x+w/2, y-h/2, 5, size, fg, 1, fontUI, 600, label)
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
