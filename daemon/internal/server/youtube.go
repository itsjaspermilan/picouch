package server

import (
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/youtube"
)

// YouTube is the YouTube app; *youtube.App implements it.
type YouTube interface {
	Open(profile string) error
	Hide()
	Visible() bool
	Key(key string)
	State() youtube.State
	Forget(profile string) error
	CloseUnless(profile string)
}

func (s *Server) youtubeState(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		writeJSON(w, http.StatusOK, youtube.State{})
		return
	}
	writeJSON(w, http.StatusOK, s.YouTube.State())
}

// youtubeProfile is the profile whose YouTube account is used: whoever is watching.
func (s *Server) youtubeProfile(w http.ResponseWriter) (string, bool) {
	if s.YouTube == nil {
		writeError(w, http.StatusNotImplemented, "YouTube isn't available on this device")
		return "", false
	}
	id := s.Store.Get().ActiveProfile
	if id == "" {
		writeError(w, http.StatusUnauthorized, "Pick a profile first")
		return "", false
	}
	return id, true
}

func (s *Server) youtubeOpen(w http.ResponseWriter, r *http.Request) {
	id, ok := s.youtubeProfile(w)
	if !ok {
		return
	}
	s.stopMusic()
	if err := s.YouTube.Open(id); err != nil {
		writeError(w, http.StatusInternalServerError, "YouTube didn't start: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.YouTube.State())
}

func (s *Server) youtubeHide(w http.ResponseWriter, r *http.Request) {
	if s.YouTube != nil {
		s.YouTube.Hide()
	}
	w.WriteHeader(http.StatusNoContent)
}

// youtubeSignOut forgets the active profile's YouTube sign-in.
func (s *Server) youtubeSignOut(w http.ResponseWriter, r *http.Request) {
	id, ok := s.youtubeProfile(w)
	if !ok {
		return
	}
	if err := s.YouTube.Forget(id); err != nil {
		writeError(w, http.StatusInternalServerError, "Couldn't sign out of YouTube")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
