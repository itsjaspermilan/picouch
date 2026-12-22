package cec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeBus struct {
	in chan []byte

	mu     sync.Mutex
	sent   [][]byte
	absent map[byte]bool // logical addresses that don't acknowledge
}

func (b *fakeBus) Adapter() string  { return "fake" }
func (b *fakeBus) PhysAddr() uint16 { return 0x1100 }
func (b *fakeBus) LogAddr() uint8   { return 4 }
func (b *fakeBus) Close() error     { return nil }

func (b *fakeBus) Transmit(m []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sent = append(b.sent, append([]byte{4<<4 | m[0]&0xf}, m[1:]...))
	if b.absent[m[0]&0xf] {
		return errors.New("nack")
	}
	return nil
}

func (b *fakeBus) Receive(timeoutMS uint32) ([]byte, error) {
	select {
	case m := <-b.in:
		return m, nil
	case <-time.After(time.Duration(timeoutMS) * time.Millisecond):
		return nil, errTimeout
	}
}

func (b *fakeBus) sentHex() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, m := range b.sent {
		out = append(out, fmt.Sprintf("%x", m))
	}
	return out
}

type rig struct {
	c    *Controller
	bus  *fakeBus
	mu   sync.Mutex
	keys []string
	offs int
}

func newRig(t *testing.T) *rig {
	r := &rig{bus: &fakeBus{in: make(chan []byte)}}
	r.c = New(Options{
		Key: func(k string) {
			r.mu.Lock()
			r.keys = append(r.keys, k)
			r.mu.Unlock()
		},
		TVOff: func() {
			r.mu.Lock()
			r.offs++
			r.mu.Unlock()
		},
		open: func(string, string) (bus, error) { return r.bus, nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		r.c.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	r.eventually(t, "startup power query", func() bool { return slices.Contains(r.bus.sentHex(), "408f") })
	return r
}

// recv delivers a message from the bus and waits until it has been handled.
func (r *rig) recv(m ...byte) {
	r.bus.in <- m
	r.bus.in <- []byte{0x0f} // a poll; Receive returning it means m was handled
}

func (r *rig) eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (sent %v)", what, r.bus.sentHex())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) gotKeys() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.keys)
}

func TestRemoteButtonsBecomeKeys(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, 0x44, 0x01) // up
	r.recv(0x04, 0x45)
	r.recv(0x04, 0x44, 0x00) // select
	r.recv(0x04, 0x45)
	r.recv(0x04, 0x44, 0x91) // Samsung "return"
	r.recv(0x04, 0x45)
	r.recv(0x04, 0x44, 0x7f) // unknown button
	r.recv(0x04, 0x45)
	if got := r.gotKeys(); !slices.Equal(got, []string{"up", "select", "back"}) {
		t.Errorf("keys = %v", got)
	}
}

func TestHeldArrowRepeatsUntilReleased(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, 0x44, 0x02)
	r.eventually(t, "repeats", func() bool { return len(r.gotKeys()) >= 3 })
	r.recv(0x04, 0x45)
	n := len(r.gotKeys())
	time.Sleep(2 * repeatEvery)
	if got := r.gotKeys(); len(got) != n || got[0] != "down" {
		t.Errorf("kept repeating after release: %v", got)
	}
}

func TestAnswersTheTV(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, opGivePowerStatus)
	r.recv(0x04, opMenuRequest, 0x02)
	r.recv(0x04, 0x1a, 0x01)    // Give Deck Status
	r.recv(0x04, 0x99)          // unknown: not supported
	r.recv(0x0f, 0x99)          // broadcasts are never aborted
	sent := r.bus.sentHex()[3:] // after the start-up power, active source and audio status queries
	want := []string{"409000", "408e00", "401b1a", "40009900"}
	if !slices.Equal(sent, want) {
		t.Errorf("sent %v, want %v", sent, want)
	}
}

func TestFollowsTheTVsInputAndPower(t *testing.T) {
	r := newRig(t)
	r.recv(0x0f, opSetStreamPath, 0x11, 0x00) // TV switched to us
	if st := r.c.State(); !st.Active || st.TV != "on" || st.PhysAddr != "1.1.0.0" {
		t.Errorf("after set stream path: %+v", st)
	}
	if !slices.Contains(r.bus.sentHex(), "4f821100") {
		t.Errorf("did not announce active source: %v", r.bus.sentHex())
	}
	r.recv(0x0f, opRoutingChange, 0x11, 0x00, 0x20, 0x00) // switched to another input
	if r.c.State().Active {
		t.Error("still active after routing change")
	}
	r.recv(0x0f, opStandby)
	if st := r.c.State(); st.TV != "standby" || st.Active {
		t.Errorf("after standby: %+v", st)
	}
	r.mu.Lock()
	offs := r.offs
	r.mu.Unlock()
	if offs != 1 {
		t.Errorf("TVOff called %d times", offs)
	}
}

func TestWakeTurnsTheTVOnOnce(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, opReportPowerStatus, 0x01) // TV in standby
	r.c.Wake()
	r.c.Wake()
	var on [][]byte
	for _, h := range r.bus.sentHex() {
		if h == "4004" || h == "4f821100" {
			on = append(on, []byte(h))
		}
	}
	if len(on) != 2 || !bytes.Equal(on[0], []byte("4004")) {
		t.Errorf("sent %v", r.bus.sentHex())
	}
	if st := r.c.State(); st.TV != "on" || !st.Active {
		t.Errorf("state %+v", st)
	}
}

func TestPowerOnRetriesWhenTheTVStaysInStandby(t *testing.T) {
	defer func(d time.Duration) { wakeCheckAfter = d }(wakeCheckAfter)
	wakeCheckAfter = 20 * time.Millisecond
	r := newRig(t)
	count := func(hex string) int {
		n := 0
		for _, h := range r.bus.sentHex() {
			if h == hex {
				n++
			}
		}
		return n
	}
	if err := r.c.PowerOn(); err != nil {
		t.Fatal(err)
	}
	// The TV was still switching off and ignored Image View On.
	r.recv(0x04, opReportPowerStatus, 0x03)
	if count("4004") != 2 {
		t.Fatalf("want a second Image View On, sent %v", r.bus.sentHex())
	}
	if st := r.c.State(); st.TV != "on" {
		t.Errorf("state while retrying %+v", st)
	}
	r.eventually(t, "a follow-up power query", func() bool { return count("408f") >= 2 })
	r.recv(0x04, opReportPowerStatus, 0x00)
	r.recv(0x04, opReportPowerStatus, 0x01) // later the TV really is off: no more retries
	if count("4004") != 2 {
		t.Errorf("retried after the TV came on: %v", r.bus.sentHex())
	}
	if st := r.c.State(); st.TV != "standby" {
		t.Errorf("state %+v", st)
	}
}

func TestHoldingBackMeansHome(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, 0x44, 0x91) // tap Back
	r.recv(0x04, 0x45)
	r.recv(0x04, 0x44, 0x91) // hold Back
	r.eventually(t, "home", func() bool { return len(r.gotKeys()) == 2 })
	r.recv(0x04, 0x44, 0x91) // the TV repeating the held button
	r.recv(0x04, 0x45)
	time.Sleep(50 * time.Millisecond)
	if got := r.gotKeys(); !slices.Equal(got, []string{"back", "home"}) {
		t.Errorf("keys = %v", got)
	}
}

func TestBackWithoutReleases(t *testing.T) {
	r := newRig(t)
	// This TV never sends User Control Released: Back can't wait for one.
	r.recv(0x04, 0x44, 0x0d)
	if got := r.gotKeys(); !slices.Equal(got, []string{"back"}) {
		t.Fatalf("keys = %v", got)
	}
	// Held: it repeats the press until long enough for Home.
	for start := time.Now(); time.Since(start) < longPress+100*time.Millisecond; {
		time.Sleep(200 * time.Millisecond)
		r.recv(0x04, 0x44, 0x0d)
	}
	if got := r.gotKeys(); !slices.Equal(got, []string{"back", "home"}) {
		t.Errorf("keys = %v", got)
	}
}

func TestPowerButtonAndStandbyLogOff(t *testing.T) {
	r := newRig(t)
	r.recv(0x04, 0x44, 0x6c)
	r.recv(0x04, 0x45)
	if got := r.gotKeys(); !slices.Equal(got, []string{"power"}) {
		t.Errorf("keys = %v", got)
	}
	_ = r.c.Standby()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offs != 1 {
		t.Errorf("TVOff called %d times after Standby", r.offs)
	}
}

func count(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

func TestTakesItsInputBackWhenTheTVWakes(t *testing.T) {
	defer func(d time.Duration) { stirredQuiet = d }(stirredQuiet)
	stirredQuiet = 200 * time.Millisecond
	r := newRig(t)
	r.recv(0x0f, opSetStreamPath, 0x11, 0x00) // watching PiCouch
	r.recv(0x0f, opStandby)
	// The soundbar going off with the TV, and the TV itself, are not a wake.
	r.recv(0x5f, 0x72, 0x00)
	r.recv(0x04, 0x1a, 0x01)
	time.Sleep(3 * stirredPollEvery)
	if n := count(r.bus.sentHex(), "4f821100"); n != 1 {
		t.Fatalf("claimed the input while the TV went off: %v", r.bus.sentHex())
	}
	time.Sleep(stirredQuiet)
	polls := count(r.bus.sentHex(), "408f")
	// The TV says nothing when it wakes; its soundbar coming on prompts a check,
	// and PiCouch claims the input even before the TV says it is on.
	r.recv(0x5f, 0x72, 0x01)
	r.eventually(t, "power query", func() bool { return count(r.bus.sentHex(), "408f") > polls })
	r.eventually(t, "early claim", func() bool { return count(r.bus.sentHex(), "4f821100") >= 2 })
	r.recv(0x04, opReportPowerStatus, 0x00)
	if st := r.c.State(); !st.Active || st.TV != "on" || st.Remote != "waking" {
		t.Errorf("after waking: %+v", st)
	}
	// The TV rescans PiCouch; shortly after, its remote works.
	r.recv(0x04, 0x1a, 0x01)
	r.eventually(t, "remote ready", func() bool { return r.c.State().Remote == "ready" })
	// Once the TV is on, the claiming stops.
	n := count(r.bus.sentHex(), "4f821100")
	time.Sleep(3 * stirredPollEvery)
	r.recv(0x0f)
	if m := count(r.bus.sentHex(), "4f821100"); m != n {
		t.Errorf("kept claiming the input after the TV came on: %d then %d", n, m)
	}
	r.recv(0x0f, opStandby)
	if st := r.c.State(); st.Remote != "" {
		t.Errorf("remote state survived standby: %+v", st)
	}
}

func TestAssumesItIsOnScreenAfterARestart(t *testing.T) {
	defer func(d time.Duration) { probeWait = d }(probeWait)
	probeWait = 50 * time.Millisecond
	r := newRig(t)
	r.eventually(t, "who is on screen?", func() bool { return slices.Contains(r.bus.sentHex(), "4f85") })
	r.recv(0x04, opReportPowerStatus, 0x00) // TV on; nobody else answers
	r.eventually(t, "active", func() bool { return r.c.State().Active })
	// …so the next wake takes the input back.
	r.recv(0x0f, opStandby)
	r.recv(0x04, opReportPowerStatus, 0x00)
	if n := count(r.bus.sentHex(), "4f821100"); n != 1 {
		t.Errorf("announced active source %d times, want 1 (wake): %v", n, r.bus.sentHex())
	}
}

func TestBelievesAnotherSourceThatAnswersAtStartup(t *testing.T) {
	defer func(d time.Duration) { probeWait = d }(probeWait)
	probeWait = 50 * time.Millisecond
	r := newRig(t)
	r.recv(0x04, opReportPowerStatus, 0x00)
	r.recv(0x8f, opActiveSource, 0x20, 0x00) // another device is on screen
	time.Sleep(100 * time.Millisecond)
	r.recv(0x0f) // let the loop run past the probe deadline
	if st := r.c.State(); st.Active {
		t.Errorf("claimed the input: %+v", st)
	}
}

func TestLeavesTheInputAloneIfItWasNotShowingUs(t *testing.T) {
	r := newRig(t)
	r.recv(0x0f, opSetStreamPath, 0x20, 0x00) // another input
	r.recv(0x0f, opStandby)
	r.recv(0x04, opReportPowerStatus, 0x00)
	if st := r.c.State(); st.Active {
		t.Errorf("claimed the input: %+v", st)
	}
	if slices.Contains(r.bus.sentHex(), "4f821100") {
		t.Errorf("announced active source: %v", r.bus.sentHex())
	}
}

func TestVolumeGoesToTheSoundbar(t *testing.T) {
	r := newRig(t)
	// No soundbar answers: the TV gets the keys.
	r.bus.mu.Lock()
	r.bus.absent = map[byte]bool{addrAudio: true}
	r.bus.mu.Unlock()
	if err := r.c.Volume("volumeup"); err != nil {
		t.Fatal(err)
	}
	r.eventually(t, "TV volume key", func() bool { return count(r.bus.sentHex(), "404441") == 1 })

	// A soundbar that is on but hasn't said anything still gets them.
	r.bus.mu.Lock()
	r.bus.absent = nil
	r.bus.mu.Unlock()
	if err := r.c.Volume("mute"); err != nil {
		t.Fatal(err)
	}
	r.eventually(t, "soundbar mute key", func() bool {
		return count(r.bus.sentHex(), "454443") == 1 && count(r.bus.sentHex(), "4545") == 1
	})
	if st := r.c.State(); st.Volume != nil {
		t.Errorf("volume before the soundbar said: %d", *st.Volume)
	}
	r.recv(0x54, opReportAudioStatus, 0x80|21)
	if st := r.c.State(); st.Volume == nil || *st.Volume != 21 || !st.Muted {
		t.Errorf("after audio status: %+v", st)
	}
	if err := r.c.Volume("louder"); err == nil {
		t.Error("unknown volume key was accepted")
	}
}
