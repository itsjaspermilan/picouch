package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/system"
)

// Updates installs operating-system updates; *system.Watcher implements it.
type Updates interface {
	State() system.Updates
	Install(ctx context.Context) error
}

func (s *Server) updatesState(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		writeJSON(w, http.StatusOK, system.Updates{})
		return
	}
	writeJSON(w, http.StatusOK, s.Updates.State())
}

// installUpdates installs everything pending and restarts the device.
func (s *Server) installUpdates(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		writeError(w, http.StatusNotImplemented, system.ErrUnsupported.Error())
		return
	}
	switch err := s.Updates.Install(r.Context()); {
	case err == nil:
		s.stopMusic()
		writeJSON(w, http.StatusAccepted, s.Updates.State())
	case errors.Is(err, system.ErrUnsupported):
		writeError(w, http.StatusNotImplemented, "This PiCouch can't install updates itself")
	case errors.Is(err, system.ErrRunning):
		writeError(w, http.StatusConflict, "An update is already running")
	default:
		writeError(w, http.StatusInternalServerError, "The update didn't start")
	}
}
