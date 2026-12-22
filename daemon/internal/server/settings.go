package server

import (
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
)

// settings are the device-wide preferences shown in the shell's Settings screen.
type settings struct {
	LevelVolume bool `json:"levelVolume"`
}

func (s *Server) currentSettings() settings {
	return settings{LevelVolume: !s.Store.Get().VolumeLevelingOff}
}

// LevelVolume reports whether the player should even out loudness.
func (s *Server) LevelVolume() bool { return s.currentSettings().LevelVolume }

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.currentSettings())
}

// setSettings changes the settings present in the body and returns them all.
func (s *Server) setSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LevelVolume *bool `json:"levelVolume"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings")
		return
	}
	err := s.Store.Update(func(st *config.State) error {
		if req.LevelVolume != nil {
			st.VolumeLevelingOff = !*req.LevelVolume
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	if req.LevelVolume != nil && s.Player != nil {
		s.Player.RefreshAudioFilter()
	}
	writeJSON(w, http.StatusOK, s.currentSettings())
}
