package system

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

const simulation = `Reading package lists...
Calculating upgrade...
The following packages will be upgraded:
  chromium sudo
Inst sudo [1.9.16p2-3+deb13u5] (1.9.16p2-3+deb13u8 Debian-Security:13/stable-security [arm64])
Inst chromium [143.0.7499.40-1] (143.0.7499.109-1~deb13u1 Debian:13.9/stable [arm64])
Conf sudo (1.9.16p2-3+deb13u8 Debian-Security:13/stable-security [arm64])
Conf chromium (143.0.7499.109-1~deb13u1 Debian:13.9/stable [arm64])
`

func TestParseSimulation(t *testing.T) {
	if n, sec := ParseSimulation(simulation); n != 2 || sec != 1 {
		t.Errorf("got %d updates, %d security; want 2, 1", n, sec)
	}
	if n, sec := ParseSimulation("Reading package lists...\n0 upgraded, 0 newly installed\n"); n != 0 || sec != 0 {
		t.Errorf("nothing to do counted %d, %d", n, sec)
	}
}

type fixture struct {
	w      *Watcher
	dir    string
	status string
	events <-chan events.Event
	starts chan struct{}
}

func newFixture(t *testing.T, startTimeout time.Duration) *fixture {
	t.Helper()
	dir := t.TempDir()
	updater := filepath.Join(dir, "picouch-update")
	if err := os.WriteFile(updater, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "chromium")
	if err := os.WriteFile(binary, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	ch, unsubscribe := hub.Subscribe()
	t.Cleanup(unsubscribe)
	f := &fixture{dir: dir, status: filepath.Join(dir, "status.json"), events: ch, starts: make(chan struct{}, 1)}
	boot := time.Now().Add(time.Hour) // after the binary's mtime: no restart needed yet
	f.w = New(Options{
		Hub:          hub,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Updater:      updater,
		StatusPath:   f.status,
		RebootFlag:   filepath.Join(dir, "reboot-required"),
		Binaries:     []string{binary},
		Simulate:     func(context.Context) (string, error) { return simulation, nil },
		Start:        func(context.Context) error { f.starts <- struct{}{}; return nil },
		BootTime:     func() time.Time { return boot },
		StartTimeout: startTimeout,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go f.w.Run(ctx)
	return f
}

// waitFor returns the first published state that matches.
func (f *fixture) waitFor(t *testing.T, what string, ok func(Updates) bool) Updates {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-f.events:
			if u, isUpdates := ev.Data.(Updates); isUpdates && ok(u) {
				return u
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s; state %+v", what, f.w.State())
		}
	}
}

func TestCheckFindsUpdatesAndRestarts(t *testing.T) {
	f := newFixture(t, 0)
	f.w.State() // never checked, so this asks for a check
	u := f.waitFor(t, "a check", func(u Updates) bool { return !u.CheckedAt.IsZero() })
	if !u.Supported || u.Count != 2 || u.Security != 1 || u.RestartNeeded {
		t.Errorf("after a check: %+v", u)
	}

	// unattended-upgrades installed a kernel: Debian leaves the reboot flag.
	if err := os.WriteFile(filepath.Join(f.dir, "reboot-required"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.w.mu.Lock()
	f.w.state.CheckedAt = time.Time{}
	f.w.mu.Unlock()
	f.w.State()
	f.waitFor(t, "restart needed", func(u Updates) bool { return u.RestartNeeded })
}

func TestInstallFollowsTheServiceProgress(t *testing.T) {
	f := newFixture(t, 0)
	if err := os.WriteFile(f.status, []byte(`{"phase":"failed","percent":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f.waitFor(t, "an old failure", func(u Updates) bool { return u.Progress != nil && u.Progress.Phase == "failed" })

	if err := f.w.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-f.starts
	// The old status is gone; the shell sees a placeholder until the service writes.
	if p := f.w.State().Progress; p == nil || p.Phase != "checking" {
		t.Fatalf("progress right after starting: %+v", p)
	}
	if err := f.w.Install(context.Background()); err != ErrRunning {
		t.Errorf("a second install returned %v", err)
	}
	if err := os.WriteFile(f.status, []byte(`{"phase":"installing","percent":62.5,"detail":"chromium"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	u := f.waitFor(t, "installing", func(u Updates) bool { return u.Progress != nil && u.Progress.Phase == "installing" })
	if u.Progress.Percent != 62.5 || u.Progress.Detail != "chromium" {
		t.Errorf("progress %+v", u.Progress)
	}
}

func TestInstallFailsWhenTheServiceStaysSilent(t *testing.T) {
	f := newFixture(t, 100*time.Millisecond)
	if err := f.w.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.waitFor(t, "a failure", func(u Updates) bool { return u.Progress != nil && u.Progress.Phase == "failed" })
}

func TestUnsupportedWithoutTheUpdater(t *testing.T) {
	w := New(Options{Updater: filepath.Join(t.TempDir(), "missing"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := w.Install(context.Background()); err != ErrUnsupported {
		t.Errorf("install returned %v", err)
	}
	if w.State().Supported {
		t.Error("supported without the updater")
	}
}
