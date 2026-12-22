package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

// Keys understood by the shell. Remotes (CEC, Home Assistant, phone) send these.
var validKeys = map[string]bool{
	"up": true, "down": true, "left": true, "right": true, "select": true,
	"back": true, "home": true, "menu": true, "playpause": true,
	"next": true, "previous": true, "stop": true, "power": true, "profiles": true,
	"volumeup": true, "volumedown": true, "mute": true,
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil || !s.Key(req.Key) {
		writeError(w, http.StatusBadRequest, "unknown key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Key routes a remote key to whatever is on screen. It reports false for unknown keys.
func (s *Server) Key(key string) bool {
	if !validKeys[key] {
		return false
	}
	// Neither touches the TV; turning it off is POST /api/tv/power.
	if key == "power" || key == "profiles" {
		s.LogOff()
		return true
	}
	if key == "volumeup" || key == "volumedown" || key == "mute" {
		// The soundbar or TV does volume, whatever is on screen.
		if s.CEC == nil {
			return false
		}
		go func() {
			if err := s.CEC.Volume(key); err != nil {
				slog.Warn("volume over HDMI-CEC failed", "key", key, "err", err)
			}
		}()
		return true
	}
	// While a video is up, the remote drives the player rather than the shell.
	switch {
	case s.Player != nil && s.Player.Active():
		s.Player.Key(key)
	case musicKeys[key] && s.musicActive() && (s.YouTube == nil || !s.YouTube.Visible()):
		// Music plays behind the shell: media keys control it, the rest move around.
		s.Music.Key(key)
	case s.YouTube != nil && s.YouTube.Visible():
		// Home always comes back to PiCouch; everything else belongs to YouTube.
		if key == "home" {
			s.YouTube.Hide()
			s.Hub.Publish(events.Event{Type: "input", Key: key})
		} else {
			s.YouTube.Key(key)
		}
	default:
		s.Hub.Publish(events.Event{Type: "input", Key: key})
	}
	return true
}

// LogOff stops whatever is playing and sends the shell back to "Who's watching?".
func (s *Server) LogOff() {
	if s.Player != nil && s.Player.Active() {
		s.Player.Stop()
	}
	s.stopMusic()
	if s.YouTube != nil {
		s.YouTube.Hide()
	}
	s.Hub.Publish(events.Event{Type: "input", Key: "power"})
}

// eventsSocket streams hub events to the shell UI over a WebSocket.
func (s *Server) eventsSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	remote := !s.AllowRemote && !isLoopback(r.RemoteAddr)
	ch, unsubscribe := s.Hub.Subscribe()
	defer unsubscribe()
	ctx := conn.CloseRead(r.Context())
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if remote && !remoteEvents[ev.Type] {
				continue
			}
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(writeCtx, conn, ev)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
