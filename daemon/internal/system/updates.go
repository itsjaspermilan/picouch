// Package system watches for operating-system updates and installs them on request.
//
// Checking needs no privileges (apt-get's simulation mode). Installing runs the
// root picouch-update.service, which install.sh sets up together with a polkit
// rule that lets the PiCouch user start it; the service reports its progress in
// a status file and reboots when it's done.
package system

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

// Updates is what the shell shows about pending updates.
type Updates struct {
	// Supported is false when this device can't install updates from PiCouch
	// (not installed by install.sh, e.g. in development).
	Supported bool `json:"supported"`
	// Count is how many packages have updates; Security how many of those are security fixes.
	Count    int `json:"count"`
	Security int `json:"security"`
	// RestartNeeded means updates are installed but only take effect after a restart.
	RestartNeeded bool      `json:"restartNeeded"`
	CheckedAt     time.Time `json:"checkedAt,omitzero"`
	// Progress is set while an update runs, and after one fails.
	Progress *Progress `json:"progress,omitempty"`
}

// Progress is written by picouch-update as JSON.
type Progress struct {
	// Phase is checking, downloading, installing, restarting or failed.
	Phase   string  `json:"phase"`
	Percent float64 `json:"percent"`
	Detail  string  `json:"detail,omitempty"`
}

func (p *Progress) running() bool {
	return p != nil && p.Phase != "" && p.Phase != "failed"
}

type Options struct {
	Hub *events.Hub
	Log *slog.Logger
	// Updater is the root script the service runs; its absence means unsupported.
	Updater string
	// StatusPath is where the updater writes its Progress.
	StatusPath string
	// RebootFlag exists when Debian packages ask for a reboot.
	RebootFlag string
	// Binaries are long-running programs that keep using their old version until a restart.
	Binaries []string
	// Simulate lists pending upgrades in apt-get -s format.
	Simulate func(ctx context.Context) (string, error)
	// Start starts the update service.
	Start func(ctx context.Context) error
	// BootTime is when the system booted.
	BootTime func() time.Time
	// StartTimeout is how long the service may take to write its first status
	// (default a minute).
	StartTimeout time.Duration
}

// Defaults for a Pi set up by install.sh.
func DefaultOptions(hub *events.Hub, log *slog.Logger) Options {
	return Options{
		Hub:        hub,
		Log:        log,
		Updater:    "/usr/local/sbin/picouch-update",
		StatusPath: "/run/picouch-update/status.json",
		RebootFlag: "/run/reboot-required",
		Binaries:   []string{"/usr/lib/chromium/chromium", "/usr/bin/mpv", "/usr/bin/sway"},
		Simulate: func(ctx context.Context) (string, error) {
			cmd := exec.CommandContext(ctx, "apt-get", "-s", "-o", "Debug::NoLocking=1", "full-upgrade")
			cmd.Env = append(os.Environ(), "LC_ALL=C")
			out, err := cmd.Output()
			return string(out), err
		},
		Start: func(ctx context.Context) error {
			out, err := exec.CommandContext(ctx, "systemctl", "start", "--no-block", "picouch-update.service").CombinedOutput()
			if err != nil {
				return errors.New(strings.TrimSpace(string(out)))
			}
			return nil
		},
		BootTime: procBootTime,
	}
}

type Watcher struct {
	opts Options

	mu    sync.Mutex
	state Updates
	wake  chan struct{}
	// startedAt is when this daemon started an update; until the service writes its
	// first status the shell shows a placeholder.
	startedAt time.Time
}

func New(opts Options) *Watcher {
	if opts.StartTimeout == 0 {
		opts.StartTimeout = time.Minute
	}
	return &Watcher{opts: opts, wake: make(chan struct{}, 1)}
}

// Checks run this often, and when asked for after staleAfter.
const (
	checkEvery = 3 * time.Hour
	staleAfter = 15 * time.Minute
)

// State returns the latest result and asks for a fresh check if it is old.
func (w *Watcher) State() Updates {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Since(w.state.CheckedAt) > staleAfter {
		w.nudge()
	}
	st := w.state
	st.Supported = w.supported()
	return st
}

func (w *Watcher) nudge() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

var (
	ErrUnsupported = errors.New("this device can't install updates from PiCouch")
	ErrRunning     = errors.New("an update is already running")
)

// Install starts installing all updates; the device restarts when it's done.
func (w *Watcher) Install(ctx context.Context) error {
	if !w.supported() {
		return ErrUnsupported
	}
	w.mu.Lock()
	if w.state.Progress.running() {
		w.mu.Unlock()
		return ErrRunning
	}
	w.mu.Unlock()
	// Show progress straight away; the service takes a moment to write its own.
	_ = os.Remove(w.opts.StatusPath)
	w.set(func(u *Updates) { u.Progress = &Progress{Phase: "checking"} })
	if err := w.opts.Start(ctx); err != nil {
		w.set(func(u *Updates) { u.Progress = &Progress{Phase: "failed", Detail: "The update didn't start"} })
		w.opts.Log.Warn("starting the update failed", "err", err)
		return err
	}
	w.mu.Lock()
	w.startedAt = time.Now()
	w.mu.Unlock()
	w.nudge()
	return nil
}

func (w *Watcher) supported() bool {
	_, err := os.Stat(w.opts.Updater)
	return err == nil
}

// Run checks periodically and follows a running update until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	if !w.supported() {
		return
	}
	// Let startup traffic settle first; apt's simulation is CPU heavy for a few seconds.
	next := time.After(30 * time.Second)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-next:
			w.check(ctx)
			next = time.After(checkEvery)
		case <-w.wake:
			w.readProgress()
			if !w.running() {
				w.check(ctx)
			}
		case <-tick.C:
			// Cheap: one small file, so it also notices updates started elsewhere.
			w.readProgress()
		}
	}
}

func (w *Watcher) running() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state.Progress.running()
}

func (w *Watcher) readProgress() {
	var p *Progress
	if b, err := os.ReadFile(w.opts.StatusPath); err == nil {
		p = new(Progress)
		if json.Unmarshal(b, p) != nil || p.Phase == "" {
			p = nil
		}
	}
	w.mu.Lock()
	waiting := p == nil && !w.startedAt.IsZero() && w.state.Progress.running()
	silent := time.Since(w.startedAt) > w.opts.StartTimeout
	w.mu.Unlock()
	if waiting && silent {
		p = &Progress{Phase: "failed", Detail: "The update didn't start"}
	} else if waiting {
		return
	}
	w.set(func(u *Updates) { u.Progress = p })
}

func (w *Watcher) check(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := w.opts.Simulate(ctx)
	if err != nil {
		w.opts.Log.Warn("checking for updates failed", "err", err)
		return
	}
	count, security := ParseSimulation(out)
	restart := w.restartNeeded()
	w.set(func(u *Updates) {
		u.Count, u.Security, u.RestartNeeded, u.CheckedAt = count, security, restart, time.Now()
	})
}

func (w *Watcher) restartNeeded() bool {
	if _, err := os.Stat(w.opts.RebootFlag); err == nil {
		return true
	}
	boot := w.opts.BootTime()
	for _, b := range w.opts.Binaries {
		if fi, err := os.Stat(b); err == nil && fi.ModTime().After(boot) {
			return true
		}
	}
	return false
}

// set changes the state and tells the shell when what it shows has changed.
func (w *Watcher) set(change func(*Updates)) {
	w.mu.Lock()
	before := w.state
	change(&w.state)
	w.state.Supported = true
	after := w.state
	w.mu.Unlock()
	if !reflect.DeepEqual(before, after) && w.opts.Hub != nil {
		w.opts.Hub.Publish(events.Event{Type: "updates", Data: after})
	}
}

// ParseSimulation counts the upgrades in apt-get -s output, and how many come
// from a security archive, e.g.
//
//	Inst sudo [1.9.16p2-3+deb13u5] (1.9.16p2-3+deb13u8 Debian-Security:13/stable-security [arm64])
func ParseSimulation(out string) (count, security int) {
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		count++
		if strings.Contains(line, "-security") || strings.Contains(line, "Debian-Security") {
			security++
		}
	}
	return count, security
}

func procBootTime() time.Time {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Now()
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			if secs, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return time.Unix(secs, 0)
			}
		}
	}
	return time.Now()
}
