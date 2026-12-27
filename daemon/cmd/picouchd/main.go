// Command picouchd is the PiCouch daemon: it serves the TV shell UI and
// coordinates playback, input, CEC and integrations.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/cec"
	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/loudness"
	"github.com/itsjaspermilan/picouch/daemon/internal/player"
	"github.com/itsjaspermilan/picouch/daemon/internal/server"
	"github.com/itsjaspermilan/picouch/daemon/internal/system"
	"github.com/itsjaspermilan/picouch/daemon/internal/web"
	"github.com/itsjaspermilan/picouch/daemon/internal/youtube"
)

// Set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	listen := flag.String("listen", ":8099", "HTTP listen address")
	statePath := flag.String("state", defaultStatePath(), "path of the state file (holds access tokens)")
	mpvPath := flag.String("mpv", "mpv", "path of the mpv binary used for playback")
	browserPath := flag.String("browser", "chromium", "path of the Chromium binary used for YouTube")
	cecDevice := flag.String("cec", "", `HDMI-CEC adapter: a /dev/cecN path, "" to pick one, or "off"`)
	allowRemote := flag.Bool("allow-remote", false, "expose the full API to the network (development only)")
	flag.Parse()

	store, err := config.Open(*statePath)
	if err != nil {
		slog.Error("cannot open state", "path", *statePath, "err", err)
		os.Exit(1)
	}
	hub := events.NewHub()
	api := server.New(server.Options{
		Version:     version,
		UI:          web.FS(),
		Store:       store,
		Hub:         hub,
		AllowRemote: *allowRemote,
	})
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = os.TempDir()
	}
	var pl *player.Player
	meter := loudness.New(loudness.Options{
		Client:     api.UserClient,
		MPVPath:    *mpvPath,
		CachePath:  filepath.Join(filepath.Dir(*statePath), "loudness.json"),
		RuntimeDir: runtimeDir,
		Log:        slog.Default(),
		Measured:   func(t loudness.Track, lufs float64) { pl.LoudnessMeasured(t, lufs) },
	})
	pl = player.New(player.Options{
		Client:     api.UserClient,
		Hub:        hub,
		RuntimeDir: runtimeDir,
		MPVPath:    *mpvPath,
		Log:        slog.Default(),
		Accent:     api.ActiveAccent,
		Settings:   api,
		Loudness:   meter,

		OriginalLanguage: api.OriginalLanguage,
	})
	api.Player = pl
	music := player.NewMusic(player.MusicOptions{
		Client:     api.UserClient,
		Hub:        hub,
		RuntimeDir: runtimeDir,
		MPVPath:    *mpvPath,
		Log:        slog.Default(),
		Settings:   api,
	})
	api.Music = music
	yt := youtube.New(youtube.Options{
		Browser: *browserPath,
		DataDir: filepath.Join(filepath.Dir(*statePath), "youtube"),
		Hub:     hub,
		WM:      youtube.Sway{},
		Log:     slog.Default(),
	})
	api.YouTube = yt
	tv := cec.New(cec.Options{
		Device: *cecDevice,
		Hub:    hub,
		Key:    func(key string) { api.Key(key) },
		// Nobody is watching any more: stop (the position is saved) and log off,
		// so turning the TV back on starts at "Who's watching?".
		TVOff: api.LogOff,
		Log:   slog.Default(),
	})
	api.CEC = tv
	updates := system.New(system.DefaultOptions(hub, slog.Default()))
	api.Updates = updates
	// If the daemon restarted while YouTube was up, its window is gone: bring the shell back.
	_ = youtube.Sway{}.ShowWorkspace(youtube.ShellWorkspace)
	srv := &http.Server{
		Addr:              *listen,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	playerDone := make(chan struct{})
	musicDone := make(chan struct{})
	go func() {
		pl.Run(ctx)
		close(playerDone)
	}()
	go func() {
		music.Run(ctx)
		close(musicDone)
	}()
	go meter.Run(ctx)
	go api.WatchRequests(ctx, time.Minute)
	go tv.Run(ctx)
	go updates.Run(ctx)
	go wakeTVOnPlay(ctx, hub, tv)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	slog.Info("picouchd starting", "version", version, "listen", *listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
	yt.Close()
	deadline := time.After(5 * time.Second)
	for _, done := range []chan struct{}{playerDone, musicDone} {
		select {
		case <-done:
		case <-deadline:
		}
	}
}

// wakeTVOnPlay turns the TV on and over to PiCouch when something starts playing,
// so playing from a phone or Home Assistant just works (One Touch Play).
func wakeTVOnPlay(ctx context.Context, hub *events.Hub, tv *cec.Controller) {
	ch, unsubscribe := hub.Subscribe()
	defer unsubscribe()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			switch st := ev.Data.(type) {
			case player.State:
				if st.State == "loading" {
					go tv.Wake()
				}
			case player.MusicState:
				// The soundbar listens through the TV, so music wakes it too.
				if st.State == "loading" {
					go tv.Wake()
				}
			case youtube.State:
				if st.Visible {
					go tv.Wake()
				}
			}
		}
	}
}

func defaultStatePath() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "picouch", "state.json")
}
