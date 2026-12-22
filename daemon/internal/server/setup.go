package server

import (
	"context"
	"net/http"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

func (s *Server) discover(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	// Ask over UDP and look for the web port at the same time; Jellyfin in Docker
	// often only answers the latter.
	scanned := make(chan []jellyfin.DiscoveredServer, 1)
	go func() { scanned <- jellyfin.Scan(ctx, jellyfin.LocalHosts(), jellyfin.DefaultPort) }()
	found, err := jellyfin.Discover(ctx)
	extra := <-scanned
	if err != nil && len(extra) == 0 {
		writeError(w, http.StatusInternalServerError, "discovery failed")
		return
	}
	seen := map[string]bool{}
	for _, srv := range found {
		seen[srv.ID] = true
	}
	for _, srv := range extra {
		if !seen[srv.ID] {
			seen[srv.ID] = true
			found = append(found, srv)
		}
	}
	if found == nil {
		found = []jellyfin.DiscoveredServer{}
	}
	writeJSON(w, http.StatusOK, found)
}

// setServer connects to the server the user picked or typed and saves it.
func (s *Server) setServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	candidates := jellyfin.CandidateURLs(req.Address)
	if len(candidates) == 0 {
		writeError(w, http.StatusBadRequest, "Enter the address of your Jellyfin server")
		return
	}

	var srv *config.Server
	for _, u := range candidates {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		info, err := jellyfin.New(u, s.device()).PublicInfo(ctx)
		cancel()
		if err == nil {
			srv = &config.Server{ID: info.ID, Name: info.ServerName, URL: u}
			break
		}
	}
	if srv == nil {
		writeError(w, http.StatusBadGateway, "No Jellyfin server found at "+req.Address)
		return
	}

	err := s.Store.Update(func(st *config.State) error {
		if st.Server == nil || st.Server.ID != srv.ID {
			// A different server: sign-ins for the old one are meaningless.
			st.Profiles = map[string]*config.Profile{}
			st.ActiveProfile = ""
			st.Seerr = nil
		}
		st.Server = srv
		return nil
	})
	s.resetSeerrCaches()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	writeJSON(w, http.StatusOK, srv)
}

func (s *Server) forgetServer(w http.ResponseWriter, r *http.Request) {
	s.forgetSeerrSessions(r.Context())
	st := s.Store.Get()
	if st.Server != nil {
		for _, p := range st.Profiles {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			_ = jellyfin.New(st.Server.URL, s.device()).WithToken(p.Token).Logout(ctx)
			cancel()
		}
	}
	err := s.Store.Update(func(st *config.State) error {
		st.Server = nil
		st.Profiles = map[string]*config.Profile{}
		st.ActiveProfile = ""
		st.Seerr = nil
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
