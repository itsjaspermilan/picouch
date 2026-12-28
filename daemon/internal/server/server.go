// Package server exposes the shell UI and the local PiCouch API over HTTP.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

type Options struct {
	Version string
	UI      fs.FS
	Store   *config.Store
	Hub     *events.Hub
	// AllowRemote exposes the full API to other machines. By default only the
	// status and input endpoints are reachable from the network.
	AllowRemote bool
	// Player plays video; nil disables playback.
	Player Player
	// Music plays music behind the shell; nil disables it.
	Music Music
	// YouTube runs the YouTube app; nil disables it.
	YouTube YouTube
	// CEC controls the TV over HDMI; nil disables it.
	CEC CEC
	// Updates installs system updates; nil disables it.
	Updates Updates
}

type Server struct {
	Options
	hostname string

	mu           sync.Mutex
	quickConnect map[string]*pendingQuickConnect

	seerr seerrState
	// requestsChanged nudges the request watcher after a new request.
	requestsChanged chan struct{}
}

func New(opts Options) *Server {
	host, _ := os.Hostname()
	if host == "" {
		host = "PiCouch"
	}
	return &Server{
		Options: opts, hostname: host, quickConnect: map[string]*pendingQuickConnect{},
		seerr:           seerrState{users: map[string]cachedSeerrUser{}, cache: newTTLCache()},
		requestsChanged: make(chan struct{}, 1),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/input", s.input)
	mux.HandleFunc("GET /api/events", s.eventsSocket)

	mux.HandleFunc("GET /api/setup/discover", s.discover)
	mux.HandleFunc("POST /api/setup/server", s.setServer)
	mux.HandleFunc("DELETE /api/setup/server", s.forgetServer)

	mux.HandleFunc("GET /api/profiles", s.listProfiles)
	mux.HandleFunc("GET /api/profiles/{id}/avatar", s.profileAvatar)
	mux.HandleFunc("POST /api/profiles/{id}/password", s.passwordLogin)
	mux.HandleFunc("POST /api/profiles/{id}/activate", s.activateProfile)
	mux.HandleFunc("POST /api/profiles/{id}/signout", s.signOut)
	mux.HandleFunc("PUT /api/profiles/{id}/accent", s.setAccent)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.setSettings)
	mux.HandleFunc("POST /api/quickconnect", s.startQuickConnect)
	mux.HandleFunc("GET /api/quickconnect/{id}", s.pollQuickConnect)

	mux.HandleFunc("GET /api/home", s.home)
	mux.HandleFunc("GET /api/browse/{kind}", s.browse)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/items/{id}", s.item)
	mux.HandleFunc("GET /api/items/{id}/seasons", s.seasons)
	mux.HandleFunc("GET /api/items/{id}/episodes", s.episodes)
	mux.HandleFunc("GET /api/items/{id}/nextup", s.nextUp)
	mux.HandleFunc("GET /api/items/{id}/similar", s.similar)
	mux.HandleFunc("PUT /api/items/{id}/played", s.setPlayed)
	mux.HandleFunc("PUT /api/items/{id}/favorite", s.setFavorite)
	mux.HandleFunc("GET /api/people/{id}/items", s.personItems)
	mux.HandleFunc("GET /api/images/{id}/{kind}", s.image)

	mux.HandleFunc("GET /api/seerr", s.seerrStatus)
	mux.HandleFunc("POST /api/seerr", s.setSeerr)
	mux.HandleFunc("DELETE /api/seerr", s.forgetSeerr)
	mux.HandleFunc("GET /api/seerr/detect", s.detectSeerr)
	mux.HandleFunc("GET /api/discover", s.discoverRows)
	mux.HandleFunc("GET /api/discover/list", s.discoverList)
	mux.HandleFunc("GET /api/discover/tiles/{set}", s.discoverTiles)
	mux.HandleFunc("GET /api/discover/title/{type}/{id}", s.discoverTitle)
	mux.HandleFunc("POST /api/discover/request", s.discoverRequest)
	mux.HandleFunc("GET /api/discover/person/{id}", s.discoverPerson)
	mux.HandleFunc("GET /api/discover/search", s.discoverSearch)
	mux.HandleFunc("GET /api/discover/surprise", s.discoverSurprise)

	mux.HandleFunc("GET /api/live", s.liveTV)

	mux.HandleFunc("GET /api/player", s.playerState)
	mux.HandleFunc("POST /api/player/play", s.playerPlay)
	mux.HandleFunc("POST /api/player/stop", s.playerStop)
	mux.HandleFunc("POST /api/player/key", s.playerKey)
	mux.HandleFunc("POST /api/player/command", s.playerCommand)

	mux.HandleFunc("GET /api/music", s.musicState)
	mux.HandleFunc("GET /api/music/queue", s.musicQueue)
	mux.HandleFunc("POST /api/music/play", s.musicPlay)
	mux.HandleFunc("POST /api/music/command", s.musicCommand)
	mux.HandleFunc("GET /api/music/favorites", s.favoriteSongs)
	mux.HandleFunc("GET /api/music/lyrics/{id}", s.lyrics)
	mux.HandleFunc("GET /api/music/albums/{id}/tracks", s.albumTracks)
	mux.HandleFunc("GET /api/music/artists/{id}/albums", s.artistAlbums)

	mux.HandleFunc("GET /api/state", s.deviceState)
	mux.HandleFunc("POST /api/app", s.switchApp)

	mux.HandleFunc("GET /api/youtube", s.youtubeState)
	mux.HandleFunc("POST /api/youtube/open", s.youtubeOpen)
	mux.HandleFunc("POST /api/youtube/hide", s.youtubeHide)
	mux.HandleFunc("DELETE /api/youtube/account", s.youtubeSignOut)
	mux.HandleFunc("GET /api/cec", s.cecState)
	mux.HandleFunc("POST /api/tv/power", s.tvPower)

	mux.HandleFunc("GET /api/system/updates", s.updatesState)
	mux.HandleFunc("POST /api/system/updates", s.installUpdates)
	mux.HandleFunc("GET /api/system/wifi", s.wifiNetworks)
	mux.HandleFunc("POST /api/system/wifi", s.connectWiFi)

	mux.Handle("GET /", http.FileServerFS(s.UI))
	return s.guardRemote(mux)
}

var remoteAllowed = map[string]bool{
	"GET /api/status":          true,
	"GET /api/state":           true,
	"GET /api/events":          true, // filtered to remoteEvents
	"POST /api/input":          true,
	"GET /api/player":          true,
	"POST /api/player/command": true,
	"POST /api/app":            true,
	"GET /api/cec":             true,
	"POST /api/tv/power":       true,
}

// Artwork for what's playing, so remote controllers can show it.
const remoteImagePrefix = "GET /api/images/"

func (s *Server) guardRemote(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.AllowRemote && !isLoopback(r.RemoteAddr) && len(r.URL.Path) > 4 && r.URL.Path[:5] == "/api/" &&
			!remoteAllowed[r.Method+" "+r.URL.Path] && !strings.HasPrefix(r.Method+" "+r.URL.Path, remoteImagePrefix) {
			writeError(w, http.StatusForbidden, "this endpoint is only available on the device")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) device() jellyfin.Device {
	return jellyfin.Device{ID: s.Store.Get().DeviceID, Name: s.hostname, Version: s.Version}
}

// jellyfinClient returns an unauthenticated client for the configured server.
func (s *Server) jellyfinClient() (*jellyfin.Client, error) {
	st := s.Store.Get()
	if st.Server == nil {
		return nil, errNoServer
	}
	return jellyfin.New(st.Server.URL, s.device()), nil
}

var errNoServer = errors.New("no Jellyfin server is set up")

type statusResponse struct {
	// ID identifies this PiCouch across IP and hostname changes.
	ID            string          `json:"id"`
	Version       string          `json:"version"`
	Hostname      string          `json:"hostname"`
	Server        *config.Server  `json:"server"`
	ActiveProfile *profileSummary `json:"activeProfile"`
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	st := s.Store.Get()
	resp := statusResponse{ID: st.DeviceID, Version: s.Version, Hostname: s.hostname, Server: st.Server, ActiveProfile: s.activeProfile()}
	writeJSON(w, http.StatusOK, resp)
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<16)
	return json.NewDecoder(r.Body).Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// writeUpstreamError maps Jellyfin and network failures to a user-facing message.
func writeUpstreamError(w http.ResponseWriter, err error) {
	var apiErr *jellyfin.APIError
	switch {
	case errors.Is(err, errNoServer):
		writeError(w, http.StatusConflict, err.Error())
	case jellyfin.IsUnauthorized(err):
		writeError(w, http.StatusUnauthorized, "Sign-in was rejected by the server")
	case errors.As(err, &apiErr):
		slog.Warn("jellyfin error", "err", err)
		writeError(w, http.StatusBadGateway, "The Jellyfin server returned an error")
	default:
		slog.Warn("jellyfin unreachable", "err", err)
		writeError(w, http.StatusBadGateway, "Can't reach the Jellyfin server")
	}
}
