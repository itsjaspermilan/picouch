package server

import (
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/player"
)

// settings are the device-wide preferences. Settings in the shell and the
// player's own panels both change them.
type settings struct {
	LevelVolume bool `json:"levelVolume"`
	NightMode   bool `json:"nightMode"`
	// SubtitleSize is one of player.SubtitleSizes ("" is normal).
	SubtitleSize string `json:"subtitleSize"`
}

func (s *Server) currentSettings() settings {
	st := s.Store.Get()
	return settings{LevelVolume: !st.VolumeLevelingOff, NightMode: st.NightMode, SubtitleSize: st.SubtitleSize}
}

// LevelVolume reports whether the player should even out loudness.
func (s *Server) LevelVolume() bool { return s.currentSettings().LevelVolume }

// SetLevelVolume saves whether the player evens out loudness.
func (s *Server) SetLevelVolume(on bool) error {
	return s.Store.Update(func(st *config.State) error {
		st.VolumeLevelingOff = !on
		return nil
	})
}

// NightMode reports whether the player softens loud scenes.
func (s *Server) NightMode() bool { return s.currentSettings().NightMode }

// SetNightMode saves whether the player softens loud scenes.
func (s *Server) SetNightMode(on bool) error {
	return s.Store.Update(func(st *config.State) error {
		st.NightMode = on
		return nil
	})
}

// SubtitleSize is the subtitle size picked in the player.
func (s *Server) SubtitleSize() string { return s.currentSettings().SubtitleSize }

// SetSubtitleSize saves the subtitle size.
func (s *Server) SetSubtitleSize(size string) error {
	return s.Store.Update(func(st *config.State) error {
		st.SubtitleSize = size
		return nil
	})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.currentSettings())
}

// setSettings changes the settings present in the body and returns them all.
func (s *Server) setSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LevelVolume  *bool   `json:"levelVolume"`
		NightMode    *bool   `json:"nightMode"`
		SubtitleSize *string `json:"subtitleSize"`
	}
	if err := readJSON(r, &req); err != nil || (req.SubtitleSize != nil && !player.ValidSubtitleSize(*req.SubtitleSize)) {
		writeError(w, http.StatusBadRequest, "invalid settings")
		return
	}
	err := s.Store.Update(func(st *config.State) error {
		if req.LevelVolume != nil {
			st.VolumeLevelingOff = !*req.LevelVolume
		}
		if req.NightMode != nil {
			st.NightMode = *req.NightMode
		}
		if req.SubtitleSize != nil {
			st.SubtitleSize = *req.SubtitleSize
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	if (req.LevelVolume != nil || req.NightMode != nil || req.SubtitleSize != nil) && s.Player != nil {
		s.Player.ApplySettings()
	}
	if req.LevelVolume != nil && s.Music != nil {
		s.Music.ApplySettings()
	}
	writeJSON(w, http.StatusOK, s.currentSettings())
}
