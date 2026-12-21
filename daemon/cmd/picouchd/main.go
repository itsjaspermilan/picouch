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

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/server"
	"github.com/itsjaspermilan/picouch/daemon/internal/web"
)

// Set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	listen := flag.String("listen", ":8099", "HTTP listen address")
	statePath := flag.String("state", defaultStatePath(), "path of the state file (holds access tokens)")
	allowRemote := flag.Bool("allow-remote", false, "expose the full API to the network (development only)")
	flag.Parse()

	store, err := config.Open(*statePath)
	if err != nil {
		slog.Error("cannot open state", "path", *statePath, "err", err)
		os.Exit(1)
	}
	api := server.New(server.Options{
		Version:     version,
		UI:          web.FS(),
		Store:       store,
		Hub:         events.NewHub(),
		AllowRemote: *allowRemote,
	})
	srv := &http.Server{
		Addr:              *listen,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
}

func defaultStatePath() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "picouch", "state.json")
}
