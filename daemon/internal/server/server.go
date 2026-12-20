// Package server exposes the shell UI and the local PiCouch API over HTTP.
package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
)

type Server struct {
	version string
	ui      fs.FS
}

func New(version string, ui fs.FS) *Server {
	return &Server{version: version, ui: ui}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.status)
	mux.Handle("GET /", http.FileServerFS(s.ui))
	return mux
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	host, _ := os.Hostname()
	writeJSON(w, map[string]string{"version": s.version, "hostname": host})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
