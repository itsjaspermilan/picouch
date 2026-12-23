package server

import (
	"errors"
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/system"
)

func (s *Server) wifiNetworks(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "Scan for Wi-Fi from the TV")
		return
	}
	networks, err := system.ScanWiFi(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Couldn't scan for Wi-Fi networks")
		return
	}
	writeJSON(w, http.StatusOK, networks)
}

func (s *Server) connectWiFi(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r.RemoteAddr) || r.Header.Get("Content-Type") != "application/json" {
		writeError(w, http.StatusForbidden, "Connect to Wi-Fi from the TV")
		return
	}
	var req struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
	}
	if readJSON(r, &req) != nil {
		writeError(w, http.StatusBadRequest, "Invalid network details")
		return
	}
	switch err := system.ConnectWiFi(r.Context(), req.SSID, req.Password); {
	case errors.Is(err, system.ErrInvalidWiFi):
		writeError(w, http.StatusBadRequest, "Check the network name and password")
	case err != nil:
		writeError(w, http.StatusBadGateway, "Couldn't connect. Check the password and try again.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
