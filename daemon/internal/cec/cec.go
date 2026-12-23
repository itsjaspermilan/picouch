// Package cec talks HDMI-CEC through the Linux CEC API: the TV remote drives
// PiCouch, playing something turns the TV on and switches to PiCouch, and
// turning the TV off pauses playback.
package cec

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

// CEC opcodes used here (HDMI-CEC 1.4).
const (
	opFeatureAbort       = 0x00
	opImageViewOn        = 0x04
	opTextViewOn         = 0x0d
	opStandby            = 0x36
	opUserControlPressed = 0x44
	opUserControlRelease = 0x45
	opActiveSource       = 0x82
	opRoutingChange      = 0x80
	opRoutingInformation = 0x81
	opRequestActive      = 0x85
	opSetStreamPath      = 0x86
	opMenuRequest        = 0x8d
	opMenuStatus         = 0x8e
	opGivePowerStatus    = 0x8f
	opReportPowerStatus  = 0x90
	opInactiveSource     = 0x9d
	opGiveAudioStatus    = 0x71
	opReportAudioStatus  = 0x7a
	opGiveDeckStatus     = 0x1a
	opDeckStatus         = 0x1b

	deckStop = 0x1a

	addrTV        = 0x0
	addrAudio     = 0x5
	addrBroadcast = 0xf

	abortUnrecognized = 0x00
)

// Messages that are answers or announcements; never Feature Abort them.
var noAbort = map[byte]bool{
	opFeatureAbort: true, opImageViewOn: true, opTextViewOn: true, opStandby: true,
	opUserControlRelease: true, opActiveSource: true, opRoutingChange: true,
	opRoutingInformation: true, opInactiveSource: true, opReportPowerStatus: true,
	opMenuStatus: true,
	0x84:         true, 0x87: true, 0x47: true, 0x9e: true, 0x1b: true, 0x7a: true,
	0x7e: true, 0x72: true, 0xa6: true, 0xa5: true,
}

// Remote buttons (UI command codes) and the PiCouch keys they become.
var uiCommands = map[byte]string{
	0x00: "select", 0x01: "up", 0x02: "down", 0x03: "left", 0x04: "right",
	0x09: "home",      // Root Menu
	0x0a: "menu",      // Setup Menu
	0x0b: "menu",      // Contents Menu
	0x0d: "back",      // Exit
	0x40: "power",     // Power
	0x10: "home",      // Media Top Menu
	0x11: "menu",      // Media Context-sensitive Menu
	0x35: "menu",      // Display Information
	0x44: "playpause", // Play
	0x45: "stop",
	0x46: "playpause", // Pause
	0x48: "left",      // Rewind
	0x49: "right",     // Fast Forward
	0x4b: "next",      // Forward
	0x4c: "previous",  // Backward
	0x30: "next",      // Channel Up
	0x31: "previous",  // Channel Down
	0x61: "playpause", // Pause-Play Function
	0x6b: "power",     // Power Toggle Function
	0x6c: "power",     // Power Off Function
	0x91: "back",      // Return (Samsung and others)
}

// Held arrows repeat on TVs that send one press and a release, rather than repeating presses.
var repeats = map[string]bool{"up": true, "down": true, "left": true, "right": true}

const (
	repeatDelay = 600 * time.Millisecond
	repeatEvery = 180 * time.Millisecond
	repeatMax   = 8 * time.Second

	// Holding Back this long means Home.
	longPress = 700 * time.Millisecond
	// Presses closer together than this are the TV repeating a held button.
	repeatGap = 600 * time.Millisecond

	pollEvery = time.Minute
	// While the TV sleeps, ask often: it says nothing when it wakes, and the
	// remote only reaches us once we claim its input again.
	standbyPollEvery = 2 * time.Second
	// Once something stirs (the soundbar coming on), ask faster and keep claiming
	// the input, so the TV forwards the remote the moment it can.
	stirredPollEvery = 500 * time.Millisecond
	stirredFor       = 15 * time.Second
	// After the TV comes on it rescans PiCouch before it sends the remote's
	// buttons. Its last question is Give Deck Status: ready remoteSettle after
	// that, or remoteWaitMax after the TV came on if it doesn't ask.
	remoteSettle  = 300 * time.Millisecond
	remoteWaitMax = 2 * time.Second
	wakeRetries   = 2
	retryEvery    = 30 * time.Second
)

// probeWait is how long PiCouch waits for an answer to its start-up "who is on
// screen?" before assuming it is itself. A variable so tests can shorten it.
var probeWait = 3 * time.Second

// stirredQuiet: right after standby the soundbar says it is going off too,
// which is not a wake. A variable so tests can shorten it.
var stirredQuiet = 5 * time.Second

// bus is a CEC adapter; tests replace it.
type bus interface {
	Adapter() string
	PhysAddr() uint16
	LogAddr() uint8
	Transmit(m []byte) error
	Receive(timeoutMS uint32) ([]byte, error)
	Close() error
}

type Options struct {
	// Device is a /dev/cecN path, "" to pick one automatically, or "off".
	Device string
	// Name is shown in the TV's input list (up to 14 characters).
	Name string
	Hub  *events.Hub
	// Key receives remote buttons as PiCouch keys.
	Key func(key string)
	// TVOff is called when the TV goes to standby.
	TVOff func()
	Log   *slog.Logger

	open func(device, name string) (bus, error)
}

// State is published as the "cec" event and served by the API.
type State struct {
	Available bool   `json:"available"`
	Adapter   string `json:"adapter,omitempty"`
	PhysAddr  string `json:"physicalAddress,omitempty"`
	// TV is "on", "standby" or "unknown".
	TV string `json:"tv"`
	// Active is true while the TV shows PiCouch's input.
	Active bool `json:"active"`
	// Remote is "waking" from the TV coming on until it forwards its remote to
	// PiCouch, then "ready"; empty otherwise.
	Remote string `json:"remote,omitempty"`
	// Volume (0-100) and Muted, as the soundbar reports them; Volume is
	// absent until it has said.
	Volume *int `json:"volume,omitempty"`
	Muted  bool `json:"muted,omitempty"`
}

// Volume keys: User Control codes, sent to the soundbar if there is one.
var volumeCodes = map[string]byte{"volumeup": 0x41, "volumedown": 0x42, "mute": 0x43}

type Controller struct {
	opts Options

	mu     sync.Mutex
	b      bus
	pa     uint16
	tv     string
	active bool

	// Auto-repeat for a held arrow.
	held     string
	heldAt   time.Time
	repeater *time.Timer

	// A Back press in progress (see pressBack).
	back backPress
	// Whether this TV sends User Control Released; until it does, Back can't wait for one.
	sawRelease bool

	// After PowerOn, check the TV really came on: TVs ignore Image View On while
	// they are still going into standby. waking counts the retries left.
	waking    int
	wakeCheck time.Time

	// resume: PiCouch was on screen when the TV went to standby, so it takes the
	// input back when the TV wakes. pollSoon asks the TV's power right away.
	resume   bool
	pollSoon bool
	stirred  time.Time // until when the bus is busy with the TV waking
	asleepAt time.Time // when the TV went to standby

	remote string // see State.Remote

	// audio: a soundbar (Audio System) is on the bus. volume is -1 until it reports.
	audio       bool
	volume      int
	muted       bool
	remoteTimer *time.Timer
	// probing: at start-up PiCouch asked who is on screen; if nobody answers
	// by probeUntil while the TV is on, the answer is probably PiCouch itself.
	probing    bool
	probeUntil time.Time
}

var ErrUnavailable = errors.New("cec: no HDMI-CEC adapter")

func New(opts Options) *Controller {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.Name == "" {
		opts.Name = "PiCouch"
	}
	if opts.open == nil {
		opts.open = func(device, name string) (bus, error) {
			if device == "" {
				var err error
				if device, err = findDevice(); err != nil {
					return nil, err
				}
			}
			return openDevice(device, name)
		}
	}
	if opts.Key == nil {
		opts.Key = func(string) {}
	}
	if opts.TVOff == nil {
		opts.TVOff = func() {}
	}
	return &Controller{opts: opts, pa: 0xffff, tv: "unknown", volume: -1}
}

// Run talks to the adapter until ctx is done, reopening it after errors.
func (c *Controller) Run(ctx context.Context) {
	if c.opts.Device == "off" {
		return
	}
	logged := false
	for ctx.Err() == nil {
		b, err := c.opts.open(c.opts.Device, c.opts.Name)
		if err != nil {
			if !logged {
				c.opts.Log.Info("HDMI-CEC not available", "err", err)
				logged = true
			}
			sleep(ctx, retryEvery)
			continue
		}
		logged = false
		c.opts.Log.Info("HDMI-CEC ready", "adapter", b.Adapter(), "physicalAddress", formatPhysAddr(b.PhysAddr()))
		c.serve(ctx, b)
		c.mu.Lock()
		c.b = nil
		c.active = false
		c.tv = "unknown"
		c.stopRepeatLocked()
		c.publishLocked()
		c.mu.Unlock()
		b.Close()
		sleep(ctx, time.Second)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (c *Controller) serve(ctx context.Context, b bus) {
	c.mu.Lock()
	c.b = b
	c.pa = b.PhysAddr()
	c.publishLocked()
	c.probing, c.probeUntil = true, time.Now().Add(probeWait)
	c.mu.Unlock()
	c.queryTV()
	_ = c.send(addrBroadcast, opRequestActive)
	// A soundbar that's already on stays quiet; ask so the volume is known.
	if c.send(addrAudio, opGiveAudioStatus) == nil {
		c.mu.Lock()
		c.audio = true
		c.mu.Unlock()
	}
	nextPoll := time.Now().Add(pollEvery)
	for ctx.Err() == nil {
		c.mu.Lock()
		wait := uint32(1000)
		if time.Now().Before(c.stirred) {
			wait = 100
		}
		c.mu.Unlock()
		m, err := b.Receive(wait)
		switch {
		case errors.Is(err, errTimeout):
		case err != nil:
			c.opts.Log.Warn("HDMI-CEC receive failed", "err", err)
			return
		default:
			c.handle(m)
		}
		c.mu.Lock()
		checkWake := !c.wakeCheck.IsZero() && time.Now().After(c.wakeCheck)
		if checkWake {
			c.wakeCheck = time.Time{}
		}
		c.mu.Unlock()
		if checkWake {
			c.queryTV()
		}
		c.mu.Lock()
		assume := c.probing && time.Now().After(c.probeUntil)
		if assume {
			c.probing = false
			assume = c.tv == "on" && !c.active
		}
		c.mu.Unlock()
		if assume {
			// Nobody else claimed the screen, so after a restart PiCouch is
			// most likely what the TV shows; remember it for the next wake.
			yes := true
			c.setTV("on", &yes)
		}
		c.mu.Lock()
		if pa := b.PhysAddr(); pa != c.pa {
			// Plugged into another input or the TV came back: the address changed.
			c.pa = pa
			c.active = false
			c.publishLocked()
		}
		c.mu.Unlock()
		c.mu.Lock()
		every := pollEvery
		claim := false
		if c.tv == "standby" {
			every = standbyPollEvery
			if time.Now().Before(c.stirred) {
				every, claim = stirredPollEvery, c.resume
			}
		}
		soon := c.pollSoon
		c.pollSoon = false
		c.mu.Unlock()
		if soon || time.Now().After(nextPoll) || time.Until(nextPoll) > every {
			nextPoll = time.Now().Add(every)
			c.queryTV()
			if claim {
				// The TV ignores this until it is up, but then it hears it right away.
				c.announce()
			}
		}
	}
}

func (c *Controller) queryTV() {
	if err := c.send(addrTV, opGivePowerStatus); err != nil {
		// TVs in deep standby often don't answer at all.
		c.mu.Lock()
		if c.tv != "unknown" {
			c.tv = "unknown"
			c.publishLocked()
		}
		c.mu.Unlock()
	}
}

func (c *Controller) handle(m []byte) {
	if len(m) < 2 {
		return
	}
	from, to, op, args := m[0]>>4, m[0]&0xf, m[1], m[2:]
	// Anything on the bus while the TV sleeps (its soundbar coming on, say) may
	// mean it is waking: check now rather than at the next poll.
	if op != opStandby && op != opReportPowerStatus {
		c.mu.Lock()
		if c.tv == "standby" {
			c.pollSoon = true
			// Only other devices count: the TV talking is it answering our claims,
			// which would otherwise keep the claiming going all night.
			if c.resume && from != addrTV && time.Since(c.asleepAt) > stirredQuiet {
				c.stirred = time.Now().Add(stirredFor)
			}
		}
		c.mu.Unlock()
	}
	if from == addrAudio {
		c.mu.Lock()
		first := !c.audio
		c.audio = true
		c.mu.Unlock()
		if first && op != opReportAudioStatus {
			_ = c.send(addrAudio, opGiveAudioStatus)
		}
	}
	switch op {
	case opReportAudioStatus:
		if len(args) > 0 {
			c.mu.Lock()
			c.muted = args[0]&0x80 != 0
			c.volume = int(args[0] & 0x7f)
			if c.volume > 100 {
				c.volume = -1 // 0x7f: unknown
			}
			c.publishLocked()
			c.mu.Unlock()
		}
	case opUserControlPressed:
		c.remoteReady()
		if len(args) > 0 {
			// The TV only sends its remote's buttons to the input it is showing.
			yes := true
			c.setTV("on", &yes)
			c.press(args[0])
		}
	case opUserControlRelease:
		c.release()
	case opGivePowerStatus:
		_ = c.send(from, opReportPowerStatus, 0x00)
	case opGiveDeckStatus:
		c.mu.Lock()
		if c.remote == "waking" {
			c.armRemoteLocked(remoteSettle)
		}
		c.mu.Unlock()
		// Samsung TVs ask right after taking us back; a real answer beats Feature Abort.
		_ = c.send(from, opDeckStatus, deckStop)
	case opMenuRequest:
		// Some TVs only forward remote buttons once the device says its menu is active.
		_ = c.send(from, opMenuStatus, 0x00)
	case opRequestActive:
		c.mu.Lock()
		active := c.active
		c.mu.Unlock()
		if active {
			c.announce()
		}
	case opSetStreamPath:
		if len(args) >= 2 {
			ours := c.isOurs(args)
			c.setTV("on", &ours)
			if ours {
				c.announce()
			}
		}
	case opActiveSource, opRoutingInformation:
		if len(args) >= 2 {
			c.mu.Lock()
			c.probing = false
			c.mu.Unlock()
			ours := c.isOurs(args)
			c.setTV("on", &ours)
		}
	case opRoutingChange:
		if len(args) >= 4 {
			ours := c.isOurs(args[2:])
			c.setTV("on", &ours)
		}
	case opStandby:
		c.mu.Lock()
		c.waking, c.wakeCheck = 0, time.Time{}
		if c.tv != "standby" {
			c.resume = c.active
		}
		c.mu.Unlock()
		no := false
		c.setTV("standby", &no)
		c.opts.TVOff()
	case opReportPowerStatus:
		if from == addrTV && len(args) > 0 {
			switch args[0] {
			case 0x00, 0x02:
				c.mu.Lock()
				c.waking = 0
				c.mu.Unlock()
				c.setTV("on", nil)
			case 0x01, 0x03:
				c.mu.Lock()
				retry := c.waking > 0
				if retry {
					c.waking--
					c.wakeCheck = time.Now().Add(wakeCheckAfter)
				}
				c.mu.Unlock()
				if retry {
					if err := c.sendWake(); err != nil {
						c.opts.Log.Warn("cannot turn the TV on", "err", err)
					}
					return
				}
				no := false
				c.setTV("standby", &no)
			}
		}
	default:
		if to != addrBroadcast && !noAbort[op] {
			_ = c.send(from, opFeatureAbort, op, abortUnrecognized)
		}
	}
}

func (c *Controller) isOurs(pa []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pa != 0xffff && uint16(pa[0])<<8|uint16(pa[1]) == c.pa
}

func (c *Controller) setTV(tv string, active *bool) {
	c.mu.Lock()
	// Waking up on our input: claim it straight away, or the TV keeps the
	// remote to itself until it has rescanned every device (10+ seconds).
	reclaim := tv == "on" && c.tv == "standby" && c.resume && active == nil
	if tv == "on" {
		c.resume = false
	}
	if reclaim {
		yes := true
		active = &yes
	}
	changed := c.tv != tv
	if tv == "standby" && c.tv != "standby" {
		c.asleepAt = time.Now()
		c.stirred = time.Time{}
	}
	c.tv = tv
	if active != nil && *active != c.active {
		c.active = *active
		changed = true
	}
	switch {
	case tv != "on":
		if c.remote != "" {
			c.setRemoteLocked("")
			changed = true
		}
	case reclaim:
		c.setRemoteLocked("waking")
		c.armRemoteLocked(remoteWaitMax)
		changed = true
	}
	if changed {
		c.publishLocked()
	}
	c.mu.Unlock()
	if reclaim {
		c.announce()
	}
}

func (c *Controller) setRemoteLocked(r string) {
	c.remote = r
	if c.remoteTimer != nil {
		c.remoteTimer.Stop()
		c.remoteTimer = nil
	}
}

func (c *Controller) armRemoteLocked(d time.Duration) {
	if c.remoteTimer != nil {
		c.remoteTimer.Stop()
	}
	c.remoteTimer = time.AfterFunc(d, c.remoteReady)
}

// remoteReady: the TV now sends its remote's buttons to PiCouch.
func (c *Controller) remoteReady() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.remote == "waking" {
		c.setRemoteLocked("ready")
		c.publishLocked()
	}
}

type backPress struct {
	down     bool
	deferred bool // "back" waits for the release; otherwise it was sent on press
	fired    bool // "home" was sent
	start    time.Time
	last     time.Time
	timer    *time.Timer
}

func (c *Controller) press(code byte) {
	key, ok := uiCommands[code]
	if ok && key == "back" {
		c.pressBack()
		return
	}
	c.mu.Lock()
	pending := c.endBackLocked()
	c.stopRepeatLocked()
	if ok && repeats[key] {
		c.held = key
		c.heldAt = time.Now()
		c.repeater = time.AfterFunc(repeatDelay, c.repeat)
	}
	c.mu.Unlock()
	if pending {
		c.opts.Key("back")
	}
	if ok {
		c.opts.Key(key)
	}
}

// pressBack makes a short press Back and a long press Home. TVs that send a
// release get Back on release, or Home once held for longPress. TVs that never
// send one get Back straight away, and Home too if their repeats last longPress.
func (c *Controller) pressBack() {
	now := time.Now()
	c.mu.Lock()
	c.stopRepeatLocked()
	b := &c.back
	// Waiting for a release, a press is the TV repeating the held button (unless
	// the release went missing long ago).
	gap := repeatGap
	if b.deferred {
		gap = 2 * repeatGap
	}
	if b.down && now.Sub(b.last) < gap {
		b.last = now
		home := !b.deferred && !b.fired && now.Sub(b.start) >= longPress
		if home {
			b.fired = true
		}
		c.mu.Unlock()
		if home {
			c.opts.Key("home")
		}
		return
	}
	pending := c.endBackLocked()
	*b = backPress{down: true, deferred: c.sawRelease, start: now, last: now}
	if b.deferred {
		b.timer = time.AfterFunc(longPress, c.holdBack)
	}
	deferred := b.deferred
	c.mu.Unlock()
	if pending {
		c.opts.Key("back")
	}
	if !deferred {
		c.opts.Key("back")
	}
}

func (c *Controller) holdBack() {
	c.mu.Lock()
	b := &c.back
	home := b.down && b.deferred && !b.fired
	if home {
		b.fired = true
	}
	c.mu.Unlock()
	if home {
		c.opts.Key("home")
	}
}

func (c *Controller) release() {
	c.mu.Lock()
	c.sawRelease = true
	c.stopRepeatLocked()
	pending := c.endBackLocked()
	c.mu.Unlock()
	if pending {
		c.opts.Key("back")
	}
}

// endBackLocked finishes a Back press, reporting whether "back" still needs sending.
func (c *Controller) endBackLocked() bool {
	b := &c.back
	if b.timer != nil {
		b.timer.Stop()
	}
	pending := b.down && b.deferred && !b.fired
	c.back = backPress{}
	return pending
}

func (c *Controller) repeat() {
	c.mu.Lock()
	key := c.held
	if key == "" || time.Since(c.heldAt) > repeatMax {
		c.stopRepeatLocked()
		c.mu.Unlock()
		return
	}
	c.repeater = time.AfterFunc(repeatEvery, c.repeat)
	c.mu.Unlock()
	c.opts.Key(key)
}

func (c *Controller) stopRepeatLocked() {
	c.held = ""
	if c.repeater != nil {
		c.repeater.Stop()
		c.repeater = nil
	}
}

// announce tells everyone PiCouch is the active source.
func (c *Controller) announce() {
	c.mu.Lock()
	pa := c.pa
	c.mu.Unlock()
	_ = c.send(addrBroadcast, opActiveSource, byte(pa>>8), byte(pa))
}

func (c *Controller) send(to byte, op byte, args ...byte) error {
	c.mu.Lock()
	b := c.b
	c.mu.Unlock()
	if b == nil {
		return ErrUnavailable
	}
	return b.Transmit(append([]byte{to, op}, args...))
}

// Volume presses "volumeup", "volumedown" or "mute" on the soundbar, or on
// the TV when there is no soundbar.
func (c *Controller) Volume(key string) error {
	code, ok := volumeCodes[key]
	if !ok {
		return fmt.Errorf("cec: unknown volume key %q", key)
	}
	// Try the soundbar even if it hasn't spoken yet; nobody acknowledging
	// means there isn't one, so the TV gets the key instead.
	to := byte(addrAudio)
	err := c.send(to, opUserControlPressed, code)
	if err != nil {
		to = addrTV
		err = c.send(to, opUserControlPressed, code)
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.audio = c.audio || to == addrAudio
	c.mu.Unlock()
	_ = c.send(to, opUserControlRelease)
	if to == addrAudio {
		// Most soundbars report on their own; ask in case this one doesn't.
		_ = c.send(addrAudio, opGiveAudioStatus)
	}
	return nil
}

// PowerOn turns the TV on and switches it to PiCouch (One Touch Play).
func (c *Controller) PowerOn() error {
	if err := c.sendWake(); err != nil {
		return err
	}
	c.mu.Lock()
	c.waking = wakeRetries
	c.wakeCheck = time.Now().Add(wakeCheckAfter)
	c.mu.Unlock()
	yes := true
	c.setTV("on", &yes)
	return nil
}

// wakeCheckAfter is how long a TV gets to come on before PiCouch asks again.
var wakeCheckAfter = 3 * time.Second

func (c *Controller) sendWake() error {
	if err := c.send(addrTV, opImageViewOn); err != nil {
		return err
	}
	c.mu.Lock()
	pa := c.pa
	c.mu.Unlock()
	return c.send(addrBroadcast, opActiveSource, byte(pa>>8), byte(pa))
}

// Standby turns the TV off.
func (c *Controller) Standby() error {
	c.mu.Lock()
	c.waking, c.wakeCheck = 0, time.Time{}
	if c.tv != "standby" {
		c.resume = c.active
	}
	c.mu.Unlock()
	if err := c.send(addrTV, opStandby); err != nil {
		return err
	}
	no := false
	c.setTV("standby", &no)
	c.opts.TVOff()
	return nil
}

// Wake makes sure the TV is on and showing PiCouch, e.g. when playback starts from a phone.
func (c *Controller) Wake() {
	c.mu.Lock()
	needed := c.b != nil && (!c.active || c.tv != "on")
	c.mu.Unlock()
	if needed {
		if err := c.PowerOn(); err != nil {
			c.opts.Log.Warn("cannot turn the TV on", "err", err)
		}
	}
}

func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked()
}

func (c *Controller) stateLocked() State {
	st := State{Available: c.b != nil, TV: c.tv, Active: c.active, Remote: c.remote, Muted: c.muted}
	if c.volume >= 0 {
		v := c.volume
		st.Volume = &v
	}
	if c.b != nil {
		st.Adapter = c.b.Adapter()
		if c.pa != 0xffff {
			st.PhysAddr = formatPhysAddr(c.pa)
		}
	}
	return st
}

func (c *Controller) publishLocked() {
	if c.opts.Hub != nil {
		c.opts.Hub.Publish(events.Event{Type: "cec", Data: c.stateLocked()})
	}
}
