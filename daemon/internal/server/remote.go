package server

import (
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"

	"github.com/itsjaspermilan/picouch/daemon/internal/cec"
	"github.com/itsjaspermilan/picouch/daemon/internal/player"
	"github.com/itsjaspermilan/picouch/daemon/internal/youtube"
)

// Events other devices on the network (Home Assistant) may follow. The rest
// (notifications, requests, raw keys) stay on the device.
var remoteEvents = map[string]bool{"player": true, "music": true, "youtube": true, "cec": true, "profile": true}

// deviceState is everything a remote controller needs in one request.
type deviceState struct {
	Version  string          `json:"version"`
	Hostname string          `json:"hostname"`
	Profile  *profileSummary `json:"profile"`
	// App is what's on screen: "home" (PiCouch), "player", "music" (the shell, with music playing) or "youtube".
	App     string            `json:"app"`
	Player  player.State      `json:"player"`
	Music   player.MusicState `json:"music"`
	YouTube youtube.State     `json:"youtube"`
	TV      cec.State         `json:"tv"`
}

func (s *Server) deviceState(w http.ResponseWriter, r *http.Request) {
	resp := deviceState{
		Version: s.Version, Hostname: s.hostname, App: "home",
		Player: player.State{State: "idle"}, Music: player.MusicState{State: "idle"}, TV: cec.State{TV: "unknown"},
	}
	if s.Music != nil {
		resp.Music = s.Music.State()
	}
	resp.Profile = s.activeProfile()
	if s.Player != nil {
		resp.Player = s.Player.State()
	}
	if s.YouTube != nil {
		resp.YouTube = s.YouTube.State()
	}
	if s.CEC != nil {
		resp.TV = s.CEC.State()
	}
	switch {
	case resp.Player.State != "idle":
		resp.App = "player"
	case resp.YouTube.Visible:
		resp.App = "youtube"
	case resp.Music.State != "idle":
		resp.App = "music"
	}
	writeJSON(w, http.StatusOK, resp)
}

// playerCommand controls playback: {"command": "play"|"pause"|"stop"|"next"|"previous"|"seek", "position": seconds}.
func (s *Server) playerCommand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command  string   `json:"command"`
		Position *float64 `json:"position"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid command")
		return
	}
	if (s.Player == nil || !s.Player.Active()) && s.musicActive() {
		if !s.musicCommandDo(req.Command, req.Position, nil) {
			writeError(w, http.StatusBadRequest, "invalid command")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if s.Player == nil || !s.Player.Active() {
		writeError(w, http.StatusConflict, "nothing is playing")
		return
	}
	switch req.Command {
	case "play":
		s.Player.Resume()
	case "pause":
		s.Player.Pause()
	case "stop":
		s.Player.Stop()
	case "next", "previous":
		s.Player.Key(req.Command)
	case "seek":
		if req.Position == nil || *req.Position < 0 {
			writeError(w, http.StatusBadRequest, "seek needs a position")
			return
		}
		s.Player.Seek(*req.Position)
	default:
		writeError(w, http.StatusBadRequest, "invalid command")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// switchApp shows PiCouch's home screen or YouTube: {"app": "home"|"youtube"}.
func (s *Server) switchApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		App string `json:"app"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid app")
		return
	}
	switch req.App {
	case "home":
		s.Key("home")
		w.WriteHeader(http.StatusNoContent)
	case "youtube":
		if s.Player != nil && s.Player.Active() {
			s.Player.Stop()
		}
		s.youtubeOpen(w, r)
	default:
		writeError(w, http.StatusBadRequest, "invalid app")
	}
}

func (s *Server) activeProfile() *profileSummary {
	st := s.Store.Get()
	if p, ok := st.Profiles[st.ActiveProfile]; ok {
		return &profileSummary{ID: p.UserID, Name: p.Name, SignedIn: true, Accent: st.Accents[st.ActiveProfile]}
	}
	return nil
}

func (s *Server) publishProfile() {
	if s.Hub != nil {
		s.Hub.Publish(events.Event{Type: "profile", Data: s.activeProfile()})
	}
}
