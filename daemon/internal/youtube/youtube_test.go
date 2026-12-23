package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/cdp"
)

type fakeBrowser struct {
	dir    string
	events chan cdp.Event
	done   chan struct{}

	mu    sync.Mutex
	calls []string
	once  sync.Once
	// hold, when set, keeps Close from returning until it is closed (a slow shutdown).
	hold chan struct{}
	// signedIn is what YouTube's page answers when asked for its accounts.
	signedIn bool
}

func newFakeBrowser(dir string) *fakeBrowser {
	return &fakeBrowser{dir: dir, events: make(chan cdp.Event, 8), done: make(chan struct{})}
}

func (b *fakeBrowser) Call(ctx context.Context, session, method string, params, result any) error {
	b.mu.Lock()
	entry := method
	if p, ok := params.(map[string]any); ok && method == "Input.dispatchKeyEvent" {
		entry += " " + p["type"].(string) + " " + p["key"].(string)
	}
	var reply string
	if p, ok := params.(map[string]any); ok && method == "Runtime.evaluate" {
		if p["expression"] == signedInCheck {
			entry += " signin"
			reply = fmt.Sprintf(`{"result":{"type":"boolean","value":%t}}`, b.signedIn)
		} else {
			entry += " script"
		}
	}
	b.calls = append(b.calls, entry)
	b.mu.Unlock()
	switch method {
	case "Target.getTargets":
		reply = `{"targetInfos":[{"targetId":"W","type":"service_worker"},{"targetId":"T1","type":"page"}]}`
	case "Target.attachToTarget":
		reply = `{"sessionId":"S1"}`
	}
	if result != nil && reply != "" {
		return json.Unmarshal([]byte(reply), result)
	}
	return nil
}

func (b *fakeBrowser) Events() <-chan cdp.Event { return b.events }
func (b *fakeBrowser) Done() <-chan struct{}    { return b.done }
func (b *fakeBrowser) Close() {
	b.mu.Lock()
	hold := b.hold
	b.mu.Unlock()
	if hold != nil {
		<-hold
	}
	b.once.Do(func() { close(b.done) })
}

func (b *fakeBrowser) called(prefix string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, c := range b.calls {
		if len(c) >= len(prefix) && c[:len(prefix)] == prefix {
			out = append(out, c)
		}
	}
	return out
}

type fakeWM struct {
	mu    sync.Mutex
	shown []string
}

func (w *fakeWM) ShowWorkspace(name string) error {
	w.mu.Lock()
	w.shown = append(w.shown, name)
	w.mu.Unlock()
	return nil
}

func (w *fakeWM) last() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.shown) == 0 {
		return ""
	}
	return w.shown[len(w.shown)-1]
}

type harness struct {
	app      *App
	wm       *fakeWM
	mu       sync.Mutex
	browsers []*fakeBrowser
}

func newHarness(t *testing.T) *harness {
	h := &harness{wm: &fakeWM{}}
	h.app = New(Options{DataDir: t.TempDir(), WM: h.wm, launch: func(_, dir string) (browser, error) {
		b := newFakeBrowser(dir)
		h.mu.Lock()
		h.browsers = append(h.browsers, b)
		h.mu.Unlock()
		return b, nil
	}})
	return h
}

func (h *harness) browser(i int) *fakeBrowser {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.browsers[i]
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOpenShowsYouTubeOnceLoadedAndRoutesKeys(t *testing.T) {
	h := newHarness(t)
	if err := h.app.Open("jasper"); err != nil {
		t.Fatal(err)
	}
	b := h.browser(0)
	// The TV keeps showing the shell until the page has loaded.
	eventually(t, "navigation", func() bool { return len(b.called("Page.navigate")) == 1 })
	if st := h.app.State(); !st.Visible || !st.Loading || h.wm.last() != "" {
		t.Fatalf("state before load = %+v, shown %v", st, h.wm.shown)
	}
	b.events <- cdp.Event{Method: "Page.loadEventFired", SessionID: "S1"}
	eventually(t, "youtube workspace", func() bool { return h.wm.last() == Workspace })
	if len(b.called("Page.addScriptToEvaluateOnNewDocument")) != 1 || len(b.called("Runtime.addBinding")) != 1 || len(b.called("Runtime.enable")) != 1 {
		t.Errorf("shim not installed: %v", b.calls)
	}

	h.app.Key("back")
	h.app.Key("home") // not YouTube's to handle
	want := []string{"Input.dispatchKeyEvent rawKeyDown Escape", "Input.dispatchKeyEvent keyUp Escape"}
	if got := b.called("Input."); !slices.Equal(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
}

func TestBackOnYouTubeHomeReturnsToShellAndKeepsItRunning(t *testing.T) {
	h := newHarness(t)
	_ = h.app.Open("jasper")
	b := h.browser(0)
	eventually(t, "navigation", func() bool { return len(b.called("Page.navigate")) == 1 })
	b.events <- cdp.Event{Method: "Page.loadEventFired", SessionID: "S1"}
	b.events <- cdp.Event{Method: "Runtime.bindingCalled", SessionID: "S1", Params: json.RawMessage(`{"name":"picouchExit","payload":""}`)}
	eventually(t, "shell workspace", func() bool { return h.wm.last() == ShellWorkspace })
	if st := h.app.State(); st.Visible || !st.Running {
		t.Errorf("state = %+v, want hidden but running", st)
	}
	eventually(t, "pause", func() bool { return len(b.called("Runtime.evaluate script")) == 1 })

	// Coming back reuses the same browser, straight onto its workspace.
	_ = h.app.Open("jasper")
	if h.wm.last() != Workspace || len(h.browsers) != 1 {
		t.Errorf("reopen: shown %v, %d browsers", h.wm.shown, len(h.browsers))
	}
}

func TestProfileSwitchAndCrash(t *testing.T) {
	h := newHarness(t)
	_ = h.app.Open("jasper")
	first := h.browser(0)
	h.app.Hide()
	_ = h.app.Open("arya")
	select {
	case <-first.Done():
	case <-time.After(time.Second):
		t.Fatal("Jasper's YouTube still running after switching to Arya")
	}
	second := h.browser(1)
	if second.dir == first.dir {
		t.Errorf("profiles share a browser directory %q", first.dir)
	}

	// A crash while on screen returns to the shell.
	second.events <- cdp.Event{Method: "Page.loadEventFired", SessionID: "S1"}
	eventually(t, "youtube workspace", func() bool { return h.wm.last() == Workspace })
	second.Close()
	eventually(t, "shell after crash", func() bool { return h.wm.last() == ShellWorkspace && !h.app.State().Running })

	if err := h.app.Open("../etc"); err == nil {
		t.Error("accepted a path as profile id")
	}
}

func TestSwitchingProfileWaitsForOldBrowserWithoutBlockingState(t *testing.T) {
	h := newHarness(t)
	if err := h.app.Open("jasper"); err != nil {
		t.Fatal(err)
	}
	old := h.browser(0)
	hold := make(chan struct{})
	old.mu.Lock()
	old.hold = hold
	old.mu.Unlock()

	opened := make(chan error, 1)
	go func() { opened <- h.app.Open("arya") }()
	// While the old browser shuts down, remote keys and the API must not stall.
	eventually(t, "old browser stopping", func() bool { return !h.app.State().Running })
	_ = h.app.Visible()
	h.mu.Lock()
	n := len(h.browsers)
	h.mu.Unlock()
	if n != 1 {
		t.Fatal("new browser started before the old one exited")
	}

	close(hold)
	if err := <-opened; err != nil {
		t.Fatal(err)
	}
	if st := h.app.State(); st.Profile != "arya" || h.browser(1).dir == old.dir {
		t.Errorf("state %+v, dirs %s %s", st, old.dir, h.browser(1).dir)
	}
	h.app.Close()
}

func TestSignInIsRememberedPerProfile(t *testing.T) {
	h := newHarness(t)
	_ = h.app.Open("jasper")
	b := h.browser(0)
	eventually(t, "navigation", func() bool { return len(b.called("Page.navigate")) == 1 })
	b.events <- cdp.Event{Method: "Page.loadEventFired", SessionID: "S1"}
	eventually(t, "check on load", func() bool { return len(b.called("Runtime.evaluate signin")) == 1 })
	if st := h.app.State(); len(st.SignedIn) != 0 {
		t.Fatalf("signed in before signing in: %+v", st)
	}

	// Signing in happens inside YouTube; leaving it notices.
	b.mu.Lock()
	b.signedIn = true
	b.mu.Unlock()
	h.app.Hide()
	eventually(t, "signed in", func() bool { return slices.Equal(h.app.State().SignedIn, []string{"jasper"}) })

	// A restarted daemon still knows, from the marker in the profile directory.
	again := New(Options{DataDir: h.app.opts.DataDir})
	if got := again.State().SignedIn; !slices.Equal(got, []string{"jasper"}) {
		t.Errorf("after restart signedIn = %v", got)
	}

	if err := h.app.Forget("jasper"); err != nil {
		t.Fatal(err)
	}
	if got := h.app.State().SignedIn; len(got) != 0 {
		t.Errorf("after sign-out signedIn = %v", got)
	}
	if _, err := os.Stat(filepath.Join(h.app.opts.DataDir, "jasper")); !os.IsNotExist(err) {
		t.Errorf("profile directory left behind: %v", err)
	}
}
