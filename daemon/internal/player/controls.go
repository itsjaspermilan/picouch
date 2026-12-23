package player

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// The player has two layers of controls, like most TV apps:
//
//   - the scrub bar, shown with OK or Up: ◀▶ scrub, OK pauses;
//   - the control row under it (Down): Subtitles · Audio · Speed · Info · Next
//     episode. OK opens a panel on the right, where ▲▼ move, OK picks, ▶ opens a
//     submenu, ◀▶ adjust a value and Back goes up one level.

// focusArea is where the arrow keys go while the controls are showing.
type focusArea int

const (
	focusBar focusArea = iota
	focusRow
)

// The Up Next card's buttons.
const (
	upNextPlay = iota
	upNextCredits
)

// The control row stays up longer than the bar, as people read it.
const rowTimeout = 8 * time.Second

type control struct{ id, label string }

func (s *session) controls() []control {
	if s.live {
		// Live streams can't change speed, and their tracks aren't known up front.
		cs := []control{{"audio", "Audio"}, {"info", "Info"}}
		if len(tracksOf(s.src, "Subtitle")) > 0 {
			cs = append([]control{{"subtitles", "Subtitles"}}, cs...)
		}
		return cs
	}
	cs := []control{{"subtitles", "Subtitles"}}
	if len(tracksOf(s.src, "Audio")) > 0 {
		cs = append(cs, control{"audio", "Audio"})
	}
	speed := "Speed"
	if s.speed != 1 {
		speed += " " + speedLabel(s.speed)
	}
	cs = append(cs, control{"speed", speed}, control{"info", "Info"})
	if s.next != nil {
		cs = append(cs, control{"next", "Next episode"})
	}
	return cs
}

// --- keys ------------------------------------------------------------------

func (p *Player) key(k string) {
	s := p.s
	if (s == nil || !s.loaded) && p.liveKey(k) {
		return
	}
	if s == nil || !s.loaded {
		switch k {
		case "back", "stop":
			p.stop()
		case "home":
			p.stop()
			p.publishHome()
		}
		return
	}
	p.autoplays = 0
	now := p.opts.now()
	switch k {
	case "home":
		p.stop()
		p.publishHome()
		return
	case "stop":
		p.stop()
		return
	case "playpause":
		p.togglePause()
	case "next", "previous":
		if s.live {
			p.zap(zapKeys[k])
			return
		}
		if k == "previous" {
			p.seek(0)
			break
		}
		if s.next != nil {
			p.playNext(false)
			return
		}
	case "menu":
		switch {
		case len(s.panels) > 0:
			p.closePanels(false)
		case s.controlsShown(now) && s.focus == focusRow:
			p.hideControls()
		default:
			p.showRow()
		}
	default:
		if p.navKey(s, k, now) {
			return
		}
	}
	p.redraw()
}

// controlsShown reports whether the scrub bar (and the row under it) is on screen.
func (s *session) controlsShown(now time.Time) bool {
	return len(s.panels) == 0 && (s.paused || now.Before(s.osdUntil))
}

// upNextFocused reports whether the Up Next buttons take the arrows and OK.
func (s *session) upNextFocused(now time.Time) bool {
	skip, _ := s.skipSegment()
	return s.upNextFrom > 0 && skip < 0 && !s.controlsShown(now) && len(s.panels) == 0
}

func (p *Player) showRow() {
	s := p.s
	s.focus = focusRow
	s.osdUntil = p.opts.now().Add(rowTimeout)
}

func (p *Player) hideControls() {
	s := p.s
	s.focus = focusBar
	s.osdUntil = time.Time{}
}

// navKey handles the arrows, select and back. It reports whether playback ended.
func (p *Player) navKey(s *session, k string, now time.Time) bool {
	if len(s.panels) > 0 {
		p.panelKey(s, k)
		return false
	}
	if s.scrub != nil {
		switch k {
		case "left":
			p.scrubBy(-1)
		case "right":
			p.scrubBy(1)
		case "select":
			p.commitScrub()
		case "back", "up", "down":
			s.scrub = nil
			s.osdUntil = now.Add(osdTimeout)
		}
		return false
	}
	shown := s.controlsShown(now)
	if !shown {
		s.focus = focusBar
	}
	if shown && s.focus == focusRow {
		return p.rowKey(s, k, now)
	}
	if s.live {
		return p.liveNavKey(s, k, now, shown)
	}
	skip, _ := s.skipSegment()
	card := s.upNextFocused(now)
	switch k {
	case "select":
		switch {
		case skip >= 0:
			s.skipped[skip] = true
			p.seek(float64(s.segments[skip].EndTicks) / 1e7)
		case card && s.upNextFocus == upNextCredits:
			p.dismissUpNext()
		case card:
			p.playNext(false)
			return true
		default:
			p.togglePause()
		}
	case "left", "right":
		dir := 1.0
		if k == "left" {
			dir = -1
		}
		switch {
		case card && k == "left":
			s.upNextFocus = upNextCredits
		case card:
			s.upNextFocus = upNextPlay
		default:
			p.scrubBy(dir)
		}
	case "up":
		s.focus = focusBar
		s.osdUntil = now.Add(osdTimeout)
	case "down":
		p.showRow()
	case "back":
		switch {
		case shown && !s.paused:
			p.hideControls()
		case s.upNextFrom > 0:
			p.dismissUpNext()
		case skip >= 0 && !shown:
			s.skipped[skip] = true
		default:
			p.stop()
			return true
		}
	}
	return false
}

// liveNavKey: ▲▼ change channel, OK shows what's on (and then the control
// row), and ◀▶ just show what's on, as a live channel can't be scrubbed.
func (p *Player) liveNavKey(s *session, k string, now time.Time, shown bool) bool {
	switch k {
	case "up", "down":
		p.zap(zapKeys[k])
		return true
	case "select":
		if shown {
			p.showRow()
		} else {
			s.focus = focusBar
			s.osdUntil = now.Add(osdTimeout)
		}
	case "left", "right":
		s.focus = focusBar
		s.osdUntil = now.Add(osdTimeout)
	case "back":
		if shown && !s.paused {
			p.hideControls()
			return false
		}
		p.stop()
		return true
	}
	return false
}

func (p *Player) dismissUpNext() {
	s := p.s
	s.upNextClosed = true
	s.upNextFrom = 0
}

func (p *Player) rowKey(s *session, k string, now time.Time) bool {
	cs := s.controls()
	s.control = max(0, min(s.control, len(cs)-1))
	s.osdUntil = now.Add(rowTimeout)
	switch k {
	case "left":
		s.control = max(0, s.control-1)
	case "right":
		s.control = min(len(cs)-1, s.control+1)
	case "up":
		s.focus = focusBar
		s.osdUntil = now.Add(osdTimeout)
	case "back":
		p.hideControls()
	case "select":
		switch cs[s.control].id {
		case "subtitles":
			p.openPanel(p.subtitlePanel())
		case "audio":
			p.openPanel(p.audioPanel())
		case "speed":
			p.openPanel(p.speedPanel())
		case "info":
			p.refreshInfo()
			p.openPanel(p.infoPanel())
		case "next":
			p.playNext(false)
			return true
		}
	}
	return false
}

// --- panels ----------------------------------------------------------------

type itemKind int

const (
	itemChoice itemKind = iota // one of several options; on marks the one in use
	itemMenu                   // opens another panel
	itemToggle                 // on or off
	itemStep                   // a value changed with ◀▶; OK resets it
	itemInfo                   // read-only
)

type item struct {
	kind         itemKind
	label, value string
	on           bool
	gap          bool // extra space above, to start a new group
	do           func()
	step         func(dir float64) // dir is -1, +1, or 0 to reset
	hint         string
}

func (it item) focusable() bool { return it.kind != itemInfo }

type panel struct {
	title string
	items func() []item // rebuilt on every draw, so values stay current
	row   int
}

func (p *Player) openPanel(pn *panel) {
	s := p.s
	items := pn.items()
	pn.row = -1
	for i, it := range items {
		if it.kind == itemChoice && it.on {
			pn.row = i
			break
		}
	}
	if pn.row < 0 {
		for i, it := range items {
			if it.focusable() {
				pn.row = i
				break
			}
		}
	}
	s.panels = append(s.panels, pn)
	s.scrub = nil
}

// popPanel goes back one level; leaving the last panel returns to the control row.
func (p *Player) popPanel() {
	s := p.s
	s.panels = s.panels[:len(s.panels)-1]
	if len(s.panels) == 0 {
		p.panelsClosed(true)
	}
}

// closePanels closes every panel, back to the row or to the video.
func (p *Player) closePanels(toRow bool) {
	p.s.panels = nil
	p.panelsClosed(toRow)
}

func (p *Player) panelsClosed(toRow bool) {
	s := p.s
	if toRow {
		p.showRow()
	} else {
		p.hideControls()
	}
	// The Up Next countdown waits while a panel is open; give it its full time again.
	if s.upNextFrom > 0 {
		s.upNextFrom = s.pos
	}
}

func (p *Player) panelKey(s *session, k string) {
	pn := s.panels[len(s.panels)-1]
	items := pn.items()
	var cur *item
	if pn.row >= 0 && pn.row < len(items) {
		cur = &items[pn.row]
	}
	move := func(dir int) {
		for i := pn.row + dir; i >= 0 && i < len(items); i += dir {
			if items[i].focusable() {
				pn.row = i
				return
			}
		}
	}
	switch k {
	case "up":
		move(-1)
	case "down":
		move(1)
	case "left":
		if cur != nil && cur.kind == itemStep {
			cur.step(-1)
		} else {
			p.popPanel()
		}
	case "right":
		switch {
		case cur == nil:
		case cur.kind == itemStep:
			cur.step(1)
		case cur.kind == itemMenu:
			cur.do()
		}
	case "select":
		switch {
		case cur == nil:
		case cur.kind == itemStep:
			cur.step(0)
		case cur.do != nil:
			cur.do()
		}
	case "back":
		p.popPanel()
	}
}

func (p *Player) subtitlePanel() *panel {
	return &panel{title: "Subtitles", items: func() []item {
		s := p.s
		var out []item
		for _, t := range tracksOf(s.src, "Subtitle") {
			out = append(out, item{label: t.Label, on: t.Index == s.sub, do: func() {
				p.closePanels(false)
				p.setSub(t)
			}})
		}
		out = append(out,
			item{kind: itemMenu, label: "Size", value: subtitleSizeLabel(p.subtitleSize()), gap: true,
				do: func() { p.openPanel(p.subtitleSizePanel()) }},
			item{kind: itemStep, label: "Timing", value: delayLabel(s.subDelay),
				hint: "◀ earlier · later ▶ · OK resets",
				step: func(dir float64) { p.setDelay("sub-delay", &s.subDelay, dir) }},
		)
		return out
	}}
}

func (p *Player) subtitleSizePanel() *panel {
	return &panel{title: "Size", items: func() []item {
		var out []item
		cur := p.subtitleSize()
		for _, sz := range SubtitleSizes {
			out = append(out, item{label: sz.Label, on: sz.Name == cur, do: func() {
				if p.opts.Settings != nil {
					if err := p.opts.Settings.SetSubtitleSize(sz.Name); err != nil {
						p.opts.Log.Warn("cannot save subtitle size", "err", err)
					}
				}
				_, _ = p.command("set_property", "sub-scale", sz.Scale)
				p.popPanel()
			}})
		}
		return out
	}}
}

func (p *Player) audioPanel() *panel {
	return &panel{title: "Audio", items: func() []item {
		s := p.s
		var out []item
		for _, t := range tracksOf(s.src, "Audio") {
			out = append(out, item{label: t.Label, on: t.Index == s.audio, do: func() {
				p.closePanels(false)
				p.setAudio(t)
			}})
		}
		if p.opts.Settings != nil {
			on := p.levelVolume()
			out = append(out, item{kind: itemToggle, label: "Even out volume", on: on, gap: true, do: func() {
				if err := p.opts.Settings.SetLevelVolume(!on); err != nil {
					p.opts.Log.Warn("cannot save volume levelling", "err", err)
				}
				p.applyAudioFilter()
			}})
			night := p.nightMode()
			out = append(out, item{kind: itemToggle, label: "Night mode", on: night, do: func() {
				if err := p.opts.Settings.SetNightMode(!night); err != nil {
					p.opts.Log.Warn("cannot save night mode", "err", err)
				}
				p.applyAudioFilter()
			}})
		}
		out = append(out, item{kind: itemStep, label: "Audio sync", value: delayLabel(s.audioDelay),
			gap: p.opts.Settings == nil, hint: "◀ earlier · later ▶ · OK resets",
			step: func(dir float64) { p.setDelay("audio-delay", &s.audioDelay, dir) }})
		return out
	}}
}

var speeds = []float64{0.5, 0.75, 1, 1.25, 1.5, 2}

func (p *Player) speedPanel() *panel {
	return &panel{title: "Speed", items: func() []item {
		s := p.s
		var out []item
		for _, v := range speeds {
			out = append(out, item{label: speedLabel(v), on: v == s.speed, do: func() {
				p.closePanels(false)
				if v == s.speed {
					return
				}
				s.speed = v
				_, _ = p.command("set_property", "speed", v)
				p.flash("Speed " + speedLabel(v))
			}})
		}
		return out
	}}
}

func (p *Player) infoPanel() *panel {
	return &panel{title: "Info", items: func() []item {
		s := p.s
		if len(s.info) == 0 {
			return []item{{kind: itemInfo, label: "Loading…"}}
		}
		out := make([]item, len(s.info))
		for i, r := range s.info {
			out[i] = item{kind: itemInfo, label: r.label, value: r.value}
		}
		return out
	}}
}

// setDelay moves subtitles or audio by a tenth of a second (dir 0 resets).
func (p *Player) setDelay(prop string, v *float64, dir float64) {
	next := 0.0
	if dir != 0 {
		next = math.Max(-10, math.Min(10, math.Round((*v+dir*0.1)*10)/10))
	}
	*v = next
	_, _ = p.command("set_property", prop, next)
}

func speedLabel(v float64) string {
	if v == 1 {
		return "Normal"
	}
	return strconv.FormatFloat(v, 'f', -1, 64) + "×"
}

// delayLabel describes a sync offset; positive means later.
func delayLabel(v float64) string {
	switch {
	case v == 0:
		return "0.0 s"
	case v > 0:
		return fmt.Sprintf("+%.1f s", v)
	default:
		return fmt.Sprintf("−%.1f s", -v)
	}
}

// SubtitleSizes are the subtitle sizes offered in the player. Normal has an empty name.
var SubtitleSizes = []struct {
	Name, Label string
	Scale       float64
}{
	{"small", "Small", 0.8},
	{"", "Normal", 1},
	{"large", "Large", 1.25},
	{"larger", "Extra large", 1.5},
}

// ValidSubtitleSize reports whether name is one of SubtitleSizes.
func ValidSubtitleSize(name string) bool {
	for _, sz := range SubtitleSizes {
		if sz.Name == name {
			return true
		}
	}
	return false
}

func subtitleScale(name string) float64 {
	for _, sz := range SubtitleSizes {
		if sz.Name == name {
			return sz.Scale
		}
	}
	return 1
}

func subtitleSizeLabel(name string) string {
	for _, sz := range SubtitleSizes {
		if sz.Name == name {
			return sz.Label
		}
	}
	return "Normal"
}

func (p *Player) subtitleSize() string {
	if p.opts.Settings == nil {
		return ""
	}
	return p.opts.Settings.SubtitleSize()
}

// --- info ------------------------------------------------------------------

type infoRow struct{ label, value string }

// refreshInfo reads what mpv is actually playing, for the Info panel.
func (p *Player) refreshInfo() {
	s := p.s
	s.infoAt = p.opts.now()
	get := func(name string, v any) bool {
		res, err := p.command("get_property", name)
		return err == nil && json.Unmarshal(res, v) == nil
	}
	var rows []infoRow
	add := func(label string, parts ...string) {
		var keep []string
		for _, s := range parts {
			if s != "" {
				keep = append(keep, s)
			}
		}
		if len(keep) > 0 {
			rows = append(rows, infoRow{label, strings.Join(keep, " · ")})
		}
	}

	var vp struct {
		W     int    `json:"w"`
		H     int    `json:"h"`
		Pixel string `json:"pixelformat"`
	}
	var format, hwdec string
	var fps float64
	get("video-params", &vp)
	get("video-format", &format)
	get("container-fps", &fps)
	size, depth, fpsText, hdr := "", "", "", ""
	if vp.W > 0 {
		size = fmt.Sprintf("%d×%d", vp.W, vp.H)
	}
	if strings.Contains(vp.Pixel, "10") {
		depth = "10-bit"
	}
	if fps > 0 {
		fpsText = strconv.FormatFloat(math.Round(fps*1000)/1000, 'f', -1, 64) + " fps"
	}
	for _, st := range s.src.MediaStreams {
		if st.Type == "Video" && st.VideoRange != "" && st.VideoRange != "SDR" {
			hdr = st.VideoRange
			break
		}
	}
	add("Video", size, strings.ToUpper(format), depth, hdr, fpsText)
	if format != "" {
		get("hwdec-current", &hwdec)
		if hwdec == "" || hwdec == "no" {
			add("Decoding", "Software")
		} else {
			add("Decoding", "Hardware ("+hwdec+")")
		}
	}

	var codec string
	var ap struct {
		Channels int `json:"channel-count"`
		Rate     int `json:"samplerate"`
	}
	get("audio-codec-name", &codec)
	get("audio-params", &ap)
	rate := ""
	if ap.Rate > 0 {
		rate = strconv.FormatFloat(float64(ap.Rate)/1000, 'f', -1, 64) + " kHz"
	}
	add("Audio", strings.ToUpper(codec), channelsLabel(ap.Channels), rate)

	method := "Direct play"
	if s.method != "DirectPlay" {
		method = "Transcoding"
	}
	add("Playback", method, strings.ToUpper(s.src.Container))

	var vbr, abr float64
	get("video-bitrate", &vbr)
	get("audio-bitrate", &abr)
	if vbr+abr > 0 {
		add("Bitrate", fmt.Sprintf("%.1f Mb/s", (vbr+abr)/1e6))
	}
	var dropped, decDropped int
	gotDropped := get("frame-drop-count", &dropped)
	if get("decoder-frame-drop-count", &decDropped) || gotDropped {
		add("Dropped frames", strconv.Itoa(dropped+decDropped))
	}
	s.info = rows
}

func channelsLabel(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Mono"
	case 2:
		return "Stereo"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	}
	return strconv.Itoa(n) + " channels"
}
