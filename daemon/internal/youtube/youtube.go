// Package youtube runs YouTube's TV interface (youtube.com/tv) as a PiCouch
// app: a separate Chromium per profile, so everyone keeps their own Google
// sign-in and Premium, driven by the remote through the DevTools protocol.
package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/cdp"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

const (
	// Workspace is the sway workspace YouTube lives on; the sway config sends windows with AppID there.
	Workspace = "youtube"
	// ShellWorkspace holds the TV shell (and the video player).
	ShellWorkspace = "1"
	AppID          = "picouch-youtube"

	homeURL = "https://www.youtube.com/tv"
	// youtube.com/tv only serves its TV interface to TVs. Cobalt (YouTube's own
	// TV runtime) gets the full current app, phone sign-in and playback without
	// Widevine; older TV identities (e.g. Tizen 6.5) get "This device no longer
	// fully supports YouTube".
	userAgent = "Mozilla/5.0 (X11; Linux aarch64) Cobalt/25.lts.30.1034943-gold (unlike Gecko), Unknown_TV_Unknown_0/Unknown (Unknown, Unknown)"

	exitBinding = "picouchExit"
	// readyTimeout caps how long the TV keeps showing the shell while YouTube loads.
	readyTimeout = 8 * time.Second
	// exitTimeout outlasts the browser's own shutdown (Browser.close, then SIGKILL).
	exitTimeout = 10 * time.Second

	// signedInMarker in a profile's browser directory records that it is signed in to YouTube,
	// so the shell knows before YouTube has run since the daemon started.
	signedInMarker = ".picouch-signed-in"
	// signedInCheck asks YouTube's TV app whether it holds any Google account.
	signedInCheck = `(() => {
  try {
    const v = JSON.parse(localStorage.getItem('yt.leanback.default::available-identities') || 'null');
    return !!(v && v.data && Object.keys(v.data).length);
  } catch (e) { return false; }
})()`
)

// tizenShim catches YouTube leaving: Back in the home screen's sidebar, or
// YouTube itself exiting (Cobalt builds call window.close(), Tizen builds
// tizen.application.getCurrentApplication().hide()). That is our cue to return
// to PiCouch. Everything else on the stubbed Tizen API is a no-op.
const tizenShim = `(() => {
  if (window.top !== window) return;
  const leave = () => { try { window.` + exitBinding + `(''); } catch (e) {} };
  const noop = new Proxy(function () {}, {
    get: (t, k) => (typeof k === 'symbol' || k === 'then' ? undefined : noop),
    apply: () => undefined,
  });
  const stub = (o) => new Proxy(o, {
    get: (t, k) => (k in t ? t[k] : typeof k === 'symbol' || k === 'then' ? undefined : noop),
  });
  const app = stub({ exit: leave, hide: leave });
  Object.defineProperty(window, 'tizen', {
    value: stub({ application: stub({ getCurrentApplication: () => app }) }),
    configurable: true,
  });
  window.close = leave;
  // Back in the sidebar of YouTube's home screen would open its account
  // switcher; on a TV box Back there means "leave YouTube".
  const isBack = (e) => e.key === 'Escape' || e.key === 'GoBack' || e.key === 'BrowserBack' || e.keyCode === 10009;
  window.addEventListener('keydown', (e) => {
    if (!isBack(e) || !/^#\/?(\?|$)/.test(location.hash)) return;
    const el = document.activeElement;
    if (!el || !el.closest('ytlr-guide-response')) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    leave();
  }, true);
})();`

// WindowManager switches what the TV shows.
type WindowManager interface {
	ShowWorkspace(name string) error
}

// browser is a running Chromium; tests replace it.
type browser interface {
	Call(ctx context.Context, sessionID, method string, params, result any) error
	Events() <-chan cdp.Event
	// Done is closed when the browser has exited.
	Done() <-chan struct{}
	// Close quits the browser and returns once it has exited.
	Close()
}

type Options struct {
	// Browser is the Chromium executable.
	Browser string
	// DataDir holds one browser profile per PiCouch profile.
	DataDir string
	Hub     *events.Hub
	WM      WindowManager
	Log     *slog.Logger

	launch func(browser, dir string) (browser, error)
}

// State is published as the "youtube" event and served by the API.
type State struct {
	Running bool   `json:"running"`
	Visible bool   `json:"visible"`
	Loading bool   `json:"loading"`
	Profile string `json:"profile,omitempty"`
	// SignedIn lists the profiles signed in to YouTube.
	SignedIn []string `json:"signedIn"`
}

type App struct {
	opts Options

	// life serialises starting, stopping and deleting browsers; mu only guards state,
	// so keys and the API stay responsive while a browser starts or exits.
	life    sync.Mutex
	mu      sync.Mutex
	cur     *instance
	visible bool
	// lastExit is closed once the previous browser has exited, so its profile directory is free again.
	lastExit <-chan struct{}
	signedIn map[string]bool
}

type instance struct {
	profile string
	b       browser
	// Set once the page is attached and YouTube has loaded; guarded by App.mu.
	session string
	ready   bool
}

func New(opts Options) *App {
	if opts.launch == nil {
		opts.launch = launchChromium
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	closed := make(chan struct{})
	close(closed)
	a := &App{opts: opts, lastExit: closed, signedIn: map[string]bool{}}
	if entries, err := os.ReadDir(opts.DataDir); err == nil {
		for _, e := range entries {
			if _, err := os.Stat(filepath.Join(opts.DataDir, e.Name(), signedInMarker)); err == nil {
				a.signedIn[e.Name()] = true
			}
		}
	}
	return a
}

var profileIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (a *App) profileDir(profile string) (string, error) {
	if !profileIDPattern.MatchString(profile) {
		return "", errors.New("youtube: invalid profile id")
	}
	return filepath.Join(a.opts.DataDir, profile), nil
}

// Open shows YouTube for profile, starting it if needed. A YouTube running for
// someone else is closed first, so accounts never mix.
func (a *App) Open(profile string) error {
	dir, err := a.profileDir(profile)
	if err != nil {
		return err
	}
	a.life.Lock()
	defer a.life.Unlock()
	a.mu.Lock()
	if a.cur != nil && a.cur.profile != profile {
		a.stopLocked()
	}
	if a.cur == nil {
		exited := a.lastExit
		a.mu.Unlock()
		// The old browser must have let go of its profile directory first.
		select {
		case <-exited:
		case <-time.After(exitTimeout):
			return errors.New("youtube: previous browser did not exit")
		}
		b, err := a.opts.launch(a.opts.Browser, dir)
		if err != nil {
			return err
		}
		inst := &instance{profile: profile, b: b}
		a.mu.Lock()
		a.cur = inst
		go a.run(inst)
	}
	defer a.mu.Unlock()
	a.visible = true
	if a.cur.ready {
		a.showLocked(Workspace)
	}
	a.publishLocked()
	return nil
}

// Hide returns to the shell and pauses whatever is playing; YouTube keeps running so it resumes instantly.
func (a *App) Hide() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hideLocked()
}

func (a *App) hideLocked() {
	if !a.visible {
		return
	}
	a.visible = false
	a.showLocked(ShellWorkspace)
	if inst := a.cur; inst != nil && inst.ready {
		go a.eval(inst.b, inst.session, `document.querySelectorAll('video').forEach((v) => v.pause())`)
		// Leaving YouTube is when someone has just signed in (or out).
		go a.checkSignIn(inst)
	}
	a.publishLocked()
}

// Close quits YouTube and waits for the browser to exit.
func (a *App) Close() {
	a.life.Lock()
	defer a.life.Unlock()
	a.close()
}

func (a *App) close() {
	a.mu.Lock()
	if a.visible {
		a.visible = false
		a.showLocked(ShellWorkspace)
	}
	a.stopLocked()
	a.publishLocked()
	exited := a.lastExit
	a.mu.Unlock()
	select {
	case <-exited:
	case <-time.After(exitTimeout):
	}
}

// Forget signs profile out of YouTube by deleting its browser profile.
func (a *App) Forget(profile string) error {
	dir, err := a.profileDir(profile)
	if err != nil {
		return err
	}
	a.life.Lock()
	defer a.life.Unlock()
	a.mu.Lock()
	if a.cur != nil && a.cur.profile == profile {
		if a.visible {
			a.visible = false
			a.showLocked(ShellWorkspace)
		}
		a.stopLocked()
		a.publishLocked()
	}
	exited := a.lastExit
	a.mu.Unlock()
	select {
	case <-exited:
	case <-time.After(exitTimeout):
		return errors.New("youtube: browser did not exit")
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	a.mu.Lock()
	if a.signedIn[profile] {
		delete(a.signedIn, profile)
		a.publishLocked()
	}
	a.mu.Unlock()
	return nil
}

// CloseUnless quits YouTube when it is running for anyone but profile (after a profile switch).
func (a *App) CloseUnless(profile string) {
	a.life.Lock()
	defer a.life.Unlock()
	a.mu.Lock()
	running := a.cur != nil && a.cur.profile != profile
	a.mu.Unlock()
	if running {
		a.close()
	}
}

// Visible reports whether YouTube is on screen; the remote then drives it.
func (a *App) Visible() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.visible
}

func (a *App) State() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stateLocked()
}

func (a *App) stateLocked() State {
	st := State{Visible: a.visible, SignedIn: []string{}}
	for p := range a.signedIn {
		st.SignedIn = append(st.SignedIn, p)
	}
	slices.Sort(st.SignedIn)
	if a.cur != nil {
		st.Running = true
		st.Loading = !a.cur.ready
		st.Profile = a.cur.profile
	}
	return st
}

func (a *App) publishLocked() {
	if a.opts.Hub != nil {
		a.opts.Hub.Publish(events.Event{Type: "youtube", Data: a.stateLocked()})
	}
}

func (a *App) showLocked(workspace string) {
	if a.opts.WM == nil {
		return
	}
	if err := a.opts.WM.ShowWorkspace(workspace); err != nil {
		a.opts.Log.Warn("cannot switch workspace", "workspace", workspace, "err", err)
	}
}

// stopLocked forgets the current browser and quits it in the background.
func (a *App) stopLocked() {
	inst := a.cur
	if inst == nil {
		return
	}
	a.cur = nil
	exited := make(chan struct{})
	a.lastExit = exited
	go func() {
		inst.b.Close()
		close(exited)
	}()
}

type keySpec struct {
	key  string
	code int
}

// TV remote keys as YouTube's TV app expects them from a keyboard.
var keys = map[string]keySpec{
	"up":        {"ArrowUp", 38},
	"down":      {"ArrowDown", 40},
	"left":      {"ArrowLeft", 37},
	"right":     {"ArrowRight", 39},
	"select":    {"Enter", 13},
	"back":      {"Escape", 27},
	"playpause": {"MediaPlayPause", 179},
	"next":      {"MediaTrackNext", 176},
	"previous":  {"MediaTrackPrevious", 177},
	"stop":      {"MediaStop", 178},
}

// Key sends a remote key to YouTube. Home is handled by the caller (it leaves YouTube).
func (a *App) Key(key string) {
	spec, ok := keys[key]
	if !ok {
		return
	}
	a.mu.Lock()
	inst := a.cur
	var session string
	if inst != nil && inst.ready {
		session = inst.session
	}
	a.mu.Unlock()
	if session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, typ := range []string{"rawKeyDown", "keyUp"} {
		err := inst.b.Call(ctx, session, "Input.dispatchKeyEvent", map[string]any{
			"type": typ, "key": spec.key, "code": spec.key,
			"windowsVirtualKeyCode": spec.code, "nativeVirtualKeyCode": spec.code,
		}, nil)
		if err != nil {
			a.opts.Log.Warn("youtube key failed", "key", key, "err", err)
			return
		}
	}
}

func (a *App) eval(b browser, session, expr string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.Call(ctx, session, "Runtime.evaluate", map[string]any{"expression": expr}, nil)
}

// checkSignIn records whether inst's profile is signed in to YouTube.
func (a *App) checkSignIn(inst *instance) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var res struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	err := inst.b.Call(ctx, inst.session, "Runtime.evaluate",
		map[string]any{"expression": signedInCheck, "returnByValue": true}, &res)
	if err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// A browser being stopped or forgotten no longer speaks for its profile.
	if a.cur != inst || a.signedIn[inst.profile] == res.Result.Value {
		return
	}
	dir := filepath.Join(a.opts.DataDir, inst.profile)
	marker := filepath.Join(dir, signedInMarker)
	if res.Result.Value {
		a.signedIn[inst.profile] = true
		err := os.MkdirAll(dir, 0o700)
		if err == nil {
			err = os.WriteFile(marker, nil, 0o600)
		}
		if err != nil {
			a.opts.Log.Warn("cannot record YouTube sign-in", "err", err)
		}
	} else {
		delete(a.signedIn, inst.profile)
		_ = os.Remove(marker)
	}
	a.publishLocked()
}

// run prepares the page, then follows the browser until it exits.
func (a *App) run(inst *instance) {
	session, err := a.attach(inst.b)
	if err != nil {
		a.opts.Log.Error("cannot start YouTube", "err", err)
		inst.b.Close()
		a.exited(inst)
		return
	}

	evs := inst.b.Events()
	timeout := time.NewTimer(readyTimeout)
	defer timeout.Stop()
	for {
		select {
		case ev, ok := <-evs:
			if !ok {
				evs = nil
				continue
			}
			if ev.SessionID != session {
				continue
			}
			switch ev.Method {
			case "Page.loadEventFired":
				a.markReady(inst, session)
			case "Runtime.bindingCalled":
				var p struct {
					Name string `json:"name"`
				}
				if json.Unmarshal(ev.Params, &p) == nil && p.Name == exitBinding {
					a.mu.Lock()
					if a.cur == inst {
						a.hideLocked()
					}
					a.mu.Unlock()
				}
			}
		case <-timeout.C:
			a.markReady(inst, session)
		case <-inst.b.Done():
			a.exited(inst)
			return
		}
	}
}

func (a *App) markReady(inst *instance, session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if inst.ready || a.cur != inst {
		return
	}
	inst.session = session
	inst.ready = true
	if a.visible {
		a.showLocked(Workspace)
	}
	a.publishLocked()
	go a.checkSignIn(inst)
}

// attach finds the browser's tab, installs the Tizen shim and opens YouTube.
func (a *App) attach(b browser) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var targetID string
	for targetID == "" {
		var res struct {
			TargetInfos []struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
			} `json:"targetInfos"`
		}
		if err := b.Call(ctx, "", "Target.getTargets", nil, &res); err != nil {
			return "", err
		}
		for _, t := range res.TargetInfos {
			if t.Type == "page" {
				targetID = t.TargetID
				break
			}
		}
		if targetID == "" {
			select {
			case <-ctx.Done():
				return "", errors.New("youtube: browser opened no window")
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.Call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": targetID, "flatten": true}, &att); err != nil {
		return "", err
	}
	s := att.SessionID
	steps := []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		// Without Runtime.enable Chromium never reports binding calls.
		{"Runtime.enable", nil},
		{"Runtime.addBinding", map[string]any{"name": exitBinding}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": tizenShim}},
		{"Page.navigate", map[string]any{"url": homeURL}},
	}
	for _, step := range steps {
		if err := b.Call(ctx, s, step.method, step.params, nil); err != nil {
			return "", err
		}
	}
	return s, nil
}

// exited cleans up after a browser that quit (or crashed) on its own.
func (a *App) exited(inst *instance) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != inst {
		return
	}
	a.cur = nil
	if a.visible {
		a.visible = false
		a.showLocked(ShellWorkspace)
	}
	a.publishLocked()
}
