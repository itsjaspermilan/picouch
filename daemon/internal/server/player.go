package server

import (
	"errors"
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/player"
)

// Player is the playback engine; *player.Player implements it.
type Player interface {
	Play(id string, fromStart bool) error
	Stop()
	Key(key string)
	Pause()
	Resume()
	Seek(position float64)
	State() player.State
	Active() bool
	// ApplySettings applies changed device settings to what is playing.
	ApplySettings()
}

func (s *Server) playerState(w http.ResponseWriter, r *http.Request) {
	if s.Player == nil {
		writeJSON(w, http.StatusOK, player.State{State: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, s.Player.State())
}

func (s *Server) playerPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"id"`
		FromStart bool   `json:"fromStart"`
	}
	if err := readJSON(r, &req); err != nil || !userIDPattern.MatchString(req.ID) {
		writeError(w, http.StatusBadRequest, "invalid item")
		return
	}
	if s.Player == nil {
		writeError(w, http.StatusServiceUnavailable, "playback is not available")
		return
	}
	s.stopMusic()
	if err := s.Player.Play(req.ID, req.FromStart); err != nil {
		if errors.Is(err, errNotSignedIn) {
			writeError(w, http.StatusUnauthorized, "Choose a profile first")
			return
		}
		writeUpstreamError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) playerStop(w http.ResponseWriter, r *http.Request) {
	if s.Player != nil {
		s.Player.Stop()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) playerKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil || !validKeys[req.Key] {
		writeError(w, http.StatusBadRequest, "unknown key")
		return
	}
	if s.Player != nil {
		s.Player.Key(req.Key)
	}
	w.WriteHeader(http.StatusNoContent)
}
