package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// Profiles are Jellyfin users. A profile is "signed in" once this device holds a token for it.
type profileSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	HasImage bool   `json:"hasImage"`
	SignedIn bool   `json:"signedIn"`
	// Accent is the profile's theme colour (#rrggbb); empty means the default.
	Accent string `json:"accent,omitempty"`
}

var (
	userIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{32,36}$`)
	accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

const quickConnectTTL = 10 * time.Minute

type pendingQuickConnect struct {
	secret  string
	started time.Time
}

func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	jf, err := s.jellyfinClient()
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	st := s.Store.Get()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	users, err := jf.PublicUsers(ctx)
	if err != nil && len(st.Profiles) == 0 {
		writeUpstreamError(w, err)
		return
	}

	out := []profileSummary{}
	listed := map[string]bool{}
	for _, u := range users {
		_, signedIn := st.Profiles[u.ID]
		out = append(out, profileSummary{ID: u.ID, Name: u.Name, HasImage: u.PrimaryImageTag != "", SignedIn: signedIn, Accent: st.Accents[u.ID]})
		listed[u.ID] = true
	}
	// Hidden users (not on the public list) that signed in here still get a profile.
	for id, p := range st.Profiles {
		if !listed[id] {
			out = append(out, profileSummary{ID: id, Name: p.Name, HasImage: true, SignedIn: true, Accent: st.Accents[id]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) profileAvatar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !userIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	jf, err := s.jellyfinClient()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		jf.BaseURL+"/Users/"+id+"/Images/Primary?fillWidth=400&fillHeight=400&quality=90", nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	resp, err := jf.HTTP.Do(req)
	if err != nil {
		http.Error(w, "image unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = io.Copy(w, resp.Body)
}

func (s *Server) passwordLogin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	jf, err := s.jellyfinClient()
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	name := ""
	if p, ok := s.Store.Get().Profiles[id]; ok {
		name = p.Name
	} else if users, err := jf.PublicUsers(ctx); err == nil {
		for _, u := range users {
			if u.ID == id {
				name = u.Name
			}
		}
	}
	if name == "" {
		writeError(w, http.StatusNotFound, "unknown profile")
		return
	}

	res, err := jf.AuthenticateByName(ctx, name, req.Password)
	if err != nil {
		if jellyfin.IsUnauthorized(err) {
			writeError(w, http.StatusUnauthorized, "Wrong password")
			return
		}
		writeUpstreamError(w, err)
		return
	}
	s.finishSignIn(w, res)
}

// finishSignIn stores the new token and makes the profile active.
func (s *Server) finishSignIn(w http.ResponseWriter, res *jellyfin.AuthResult) {
	err := s.Store.Update(func(st *config.State) error {
		st.Profiles[res.User.ID] = &config.Profile{UserID: res.User.ID, Name: res.User.Name, Token: res.AccessToken}
		st.ActiveProfile = res.User.ID
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save sign-in")
		return
	}
	writeJSON(w, http.StatusOK, profileSummary{ID: res.User.ID, Name: res.User.Name, HasImage: res.User.PrimaryImageTag != "", SignedIn: true, Accent: s.Store.Get().Accents[res.User.ID]})
}

func (s *Server) startQuickConnect(w http.ResponseWriter, r *http.Request) {
	jf, err := s.jellyfinClient()
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if enabled, err := jf.QuickConnectEnabled(ctx); err == nil && !enabled {
		writeError(w, http.StatusConflict, "Quick Connect is turned off on this server")
		return
	}
	qc, err := jf.QuickConnectInitiate(ctx)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}

	b := make([]byte, 12)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	s.mu.Lock()
	for k, p := range s.quickConnect {
		if time.Since(p.started) > quickConnectTTL {
			delete(s.quickConnect, k)
		}
	}
	s.quickConnect[id] = &pendingQuickConnect{secret: qc.Secret, started: time.Now()}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "code": qc.Code})
}

func (s *Server) pollQuickConnect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	p, ok := s.quickConnect[id]
	if ok && time.Since(p.started) > quickConnectTTL {
		delete(s.quickConnect, id)
		ok = false
	}
	s.mu.Unlock()
	if !ok {
		writeError(w, http.StatusGone, "This code has expired")
		return
	}

	jf, err := s.jellyfinClient()
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	state, err := jf.QuickConnectState(ctx, p.secret)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	if !state.Authenticated {
		writeJSON(w, http.StatusAccepted, map[string]string{"state": "pending"})
		return
	}
	res, err := jf.AuthenticateWithQuickConnect(ctx, p.secret)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	s.mu.Lock()
	delete(s.quickConnect, id)
	s.mu.Unlock()
	s.finishSignIn(w, res)
}

func (s *Server) activateProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st := s.Store.Get()
	p, ok := st.Profiles[id]
	if !ok || st.Server == nil {
		writeError(w, http.StatusUnauthorized, "Sign in first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	_, err := jellyfin.New(st.Server.URL, s.device()).WithToken(p.Token).Me(ctx)
	if jellyfin.IsUnauthorized(err) {
		_ = s.Store.Update(func(st *config.State) error {
			delete(st.Profiles, id)
			if st.ActiveProfile == id {
				st.ActiveProfile = ""
			}
			return nil
		})
		writeError(w, http.StatusUnauthorized, "You've been signed out. Sign in again.")
		return
	}
	// Other errors (server offline) shouldn't lock people out of their profile.
	if err := s.Store.Update(func(st *config.State) error { st.ActiveProfile = id; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	if s.YouTube != nil {
		go s.YouTube.CloseUnless(id)
	}
	s.publishProfile()
	writeJSON(w, http.StatusOK, profileSummary{ID: id, Name: p.Name, HasImage: true, SignedIn: true, Accent: st.Accents[id]})
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st := s.Store.Get()
	if p, ok := st.Profiles[id]; ok && st.Server != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		_ = jellyfin.New(st.Server.URL, s.device()).WithToken(p.Token).Logout(ctx)
		cancel()
	}
	err := s.Store.Update(func(st *config.State) error {
		delete(st.Profiles, id)
		if st.ActiveProfile == id {
			st.ActiveProfile = ""
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	if s.YouTube != nil && s.YouTube.State().Profile == id {
		go s.YouTube.CloseUnless("")
	}
	s.publishProfile()
	w.WriteHeader(http.StatusNoContent)
}

// setAccent saves a profile's theme colour: {"accent": "#rrggbb"}, or "" for the default.
func (s *Server) setAccent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Accent string `json:"accent"`
	}
	if err := readJSON(r, &req); err != nil || (req.Accent != "" && !accentPattern.MatchString(req.Accent)) {
		writeError(w, http.StatusBadRequest, "accent must look like #f5a524")
		return
	}
	if _, ok := s.Store.Get().Profiles[id]; !ok {
		writeError(w, http.StatusUnauthorized, "Sign in first")
		return
	}
	err := s.Store.Update(func(st *config.State) error {
		if req.Accent == "" {
			delete(st.Accents, id)
			return nil
		}
		if st.Accents == nil {
			st.Accents = map[string]string{}
		}
		st.Accents[id] = strings.ToLower(req.Accent)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	s.publishProfile()
	w.WriteHeader(http.StatusNoContent)
}

// ActiveAccent is the theme colour of the profile that's watching, or "" for the default.
func (s *Server) ActiveAccent() string {
	st := s.Store.Get()
	return st.Accents[st.ActiveProfile]
}
