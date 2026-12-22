package server

import (
	"context"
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
	"next": true, "previous": true, "stop": true,
}

func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil || !validKeys[req.Key] {
		writeError(w, http.StatusBadRequest, "unknown key")
		return
	}
	// While a video is up, the remote drives the player rather than the shell.
	switch {
	case s.Player != nil && s.Player.Active():
		s.Player.Key(req.Key)
	case s.YouTube != nil && s.YouTube.Visible():
		// Home always comes back to PiCouch; everything else belongs to YouTube.
		if req.Key == "home" {
			s.YouTube.Hide()
			s.Hub.Publish(events.Event{Type: "input", Key: req.Key})
		} else {
			s.YouTube.Key(req.Key)
		}
	default:
		s.Hub.Publish(events.Event{Type: "input", Key: req.Key})
	}
	w.WriteHeader(http.StatusNoContent)
}

// eventsSocket streams hub events to the shell UI over a WebSocket.
func (s *Server) eventsSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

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
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(writeCtx, conn, ev)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
