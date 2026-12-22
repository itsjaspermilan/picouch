package server

import (
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/cec"
)

// CEC controls the TV over HDMI; *cec.Controller implements it.
type CEC interface {
	State() cec.State
	PowerOn() error
	Standby() error
	Volume(key string) error
}

func (s *Server) cecState(w http.ResponseWriter, r *http.Request) {
	if s.CEC == nil {
		writeJSON(w, http.StatusOK, cec.State{TV: "unknown"})
		return
	}
	writeJSON(w, http.StatusOK, s.CEC.State())
}

// tvPower turns the TV on (and over to PiCouch) or off: {"on": true}.
func (s *Server) tvPower(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On *bool `json:"on"`
	}
	if err := readJSON(r, &req); err != nil || req.On == nil {
		writeError(w, http.StatusBadRequest, `expected {"on": true|false}`)
		return
	}
	if s.CEC == nil {
		writeError(w, http.StatusNotImplemented, "HDMI-CEC isn't available on this device")
		return
	}
	var err error
	if *req.On {
		err = s.CEC.PowerOn()
	} else {
		err = s.CEC.Standby()
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "The TV didn't respond: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.CEC.State())
}
