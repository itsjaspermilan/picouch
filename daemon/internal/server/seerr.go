package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/seerr"
)

// Seerr sessions are created without any typing: PiCouch asks Seerr to start a
// Jellyfin Quick Connect sign-in, approves the code itself with the profile's
// Jellyfin token, and keeps the resulting session cookie with the profile.

var errNoSeerr = errors.New("Seerr isn't set up")

// seerrAccessError means the profile can't get into Seerr (no account, sign-in refused).
type seerrAccessError struct{ msg string }

func (e *seerrAccessError) Error() string { return e.msg }

// seerrState is per-daemon Seerr bookkeeping: sign-in serialisation and cached identities.
type seerrState struct {
	signIn sync.Mutex
	mu     sync.Mutex
	users  map[string]cachedSeerrUser // by Jellyfin user ID
	cache  *ttlCache
}

type cachedSeerrUser struct {
	user    *seerr.User
	fetched time.Time
}

// seerrSession is a signed-in Seerr client for the active profile.
type seerrSession struct {
	*seerr.Client
	profile config.Profile
	userID  int
}

const defaultSeerrPort = "5055"

// seerrCandidates turns what someone typed into URLs worth trying.
func seerrCandidates(address string) []string {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil
	}
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" {
			return nil
		}
		return []string{strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")}
	}
	host, path, _ := strings.Cut(address, "/")
	if path != "" {
		path = "/" + strings.TrimRight(path, "/")
	}
	if _, _, err := net.SplitHostPort(host); err == nil {
		return []string{"http://" + host + path, "https://" + host + path}
	}
	return []string{"http://" + net.JoinHostPort(host, defaultSeerrPort) + path, "https://" + host + path, "http://" + host + path}
}

type seerrFound struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// probeSeerr checks that url is a Seerr connected to Jellyfin.
func probeSeerr(ctx context.Context, u string) (*seerrFound, error) {
	c := seerr.New(u)
	st, err := c.Status(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := c.PublicSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !ps.Initialized {
		return nil, errors.New("This Seerr hasn't been set up yet. Finish its setup in a browser first.")
	}
	if ps.MediaServerType != seerr.ServerJellyfin {
		return nil, errors.New("This Seerr isn't connected to Jellyfin.")
	}
	return &seerrFound{URL: u, Name: orElse(ps.ApplicationTitle, "Seerr"), Version: st.Version}, nil
}

// detectSeerr looks for Seerr next to the Jellyfin server and at common names.
func (s *Server) detectSeerr(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Get()
	hosts := []string{"seerr.local", "jellyseerr.local"}
	if st.Server != nil {
		if u, err := url.Parse(st.Server.URL); err == nil && u.Hostname() != "" {
			hosts = append([]string{u.Hostname()}, hosts...)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	found := make([]*seerrFound, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() {
			found[i], _ = probeSeerr(ctx, "http://"+net.JoinHostPort(h, defaultSeerrPort))
		})
	}
	wg.Wait()
	out := []*seerrFound{}
	for _, f := range found {
		if f != nil {
			out = append(out, f)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type seerrStatusResponse struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
	Name       string `json:"name,omitempty"`
	Version    string `json:"version,omitempty"`
	// Error explains why this profile can't use Seerr right now.
	Error string     `json:"error,omitempty"`
	User  *seerrInfo `json:"user,omitempty"`
}

type seerrInfo struct {
	Name           string `json:"name"`
	RequestMovies  bool   `json:"requestMovies"`
	RequestShows   bool   `json:"requestShows"`
	ApproveMovies  bool   `json:"autoApproveMovies"`
	ApproveShows   bool   `json:"autoApproveShows"`
	PartialSeasons bool   `json:"partialSeasons"`
}

// seerrStatus reports whether Seerr is set up and signs the active profile in.
func (s *Server) seerrStatus(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Get()
	if st.Seerr == nil {
		writeJSON(w, http.StatusOK, seerrStatusResponse{})
		return
	}
	resp := seerrStatusResponse{Configured: true, URL: st.Seerr.URL}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if f, err := probeSeerr(ctx, st.Seerr.URL); err == nil {
		resp.Name, resp.Version = f.Name, f.Version
	}
	sess, err := s.seerrSession(ctx)
	if err == nil {
		var info *seerrInfo
		info, err = s.seerrInfo(ctx, sess)
		resp.User = info
	}
	if err != nil {
		resp.Error = seerrErrorMessage(err)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) seerrInfo(ctx context.Context, sess *seerrSession) (*seerrInfo, error) {
	u, err := s.seerrUser(ctx, sess)
	if err != nil {
		return nil, err
	}
	info := &seerrInfo{
		Name:          u.DisplayName,
		RequestMovies: u.CanRequest("movie"), RequestShows: u.CanRequest("tv"),
		ApproveMovies: u.AutoApproved("movie"), ApproveShows: u.AutoApproved("tv"),
	}
	if ps, err := s.seerrSettings(ctx, sess.BaseURL); err == nil {
		info.PartialSeasons = ps.PartialRequestsEnabled
	}
	return info, nil
}

func (s *Server) seerrSettings(ctx context.Context, base string) (*seerr.PublicSettings, error) {
	v, err := s.seerr.cache.get(ctx, "settings:"+base, 10*time.Minute, func(ctx context.Context) (any, error) {
		return seerr.New(base).PublicSettings(ctx)
	})
	if err != nil {
		return nil, err
	}
	return v.(*seerr.PublicSettings), nil
}

// seerrUser returns the session's Seerr user (permissions), cached for a few minutes.
func (s *Server) seerrUser(ctx context.Context, sess *seerrSession) (*seerr.User, error) {
	s.seerr.mu.Lock()
	c, ok := s.seerr.users[sess.profile.UserID]
	s.seerr.mu.Unlock()
	if ok && time.Since(c.fetched) < 5*time.Minute && c.user.ID == sess.userID {
		return c.user, nil
	}
	u, err := sess.Me(ctx)
	if err != nil {
		return nil, err
	}
	s.seerr.mu.Lock()
	s.seerr.users[sess.profile.UserID] = cachedSeerrUser{user: u, fetched: time.Now()}
	s.seerr.mu.Unlock()
	return u, nil
}

func (s *Server) setSeerr(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	candidates := seerrCandidates(req.Address)
	if len(candidates) == 0 {
		writeError(w, http.StatusBadRequest, "Enter the address of your Seerr server")
		return
	}
	var found *seerrFound
	var lastErr error
	for _, u := range candidates {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		found, lastErr = probeSeerr(ctx, u)
		cancel()
		if found != nil {
			break
		}
	}
	if found == nil {
		var apiErr *seerr.APIError
		msg := "No Seerr found at " + req.Address
		if lastErr != nil && !errors.As(lastErr, &apiErr) && !isNetError(lastErr) && lastErr.Error() != "not a Seerr server" {
			msg = lastErr.Error()
		}
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	s.forgetSeerrSessions(r.Context())
	err := s.Store.Update(func(st *config.State) error {
		st.Seerr = &config.Seerr{URL: found.URL}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	s.Hub.Publish(events.Event{Type: "seerr"})
	s.notifyRequestsChanged()
	s.seerrStatus(w, r)
}

func isNetError(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded)
}

func (s *Server) forgetSeerr(w http.ResponseWriter, r *http.Request) {
	s.forgetSeerrSessions(r.Context())
	err := s.Store.Update(func(st *config.State) error {
		st.Seerr = nil
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	s.Hub.Publish(events.Event{Type: "seerr"})
	w.WriteHeader(http.StatusNoContent)
}

// forgetSeerrSessions signs every profile out of the current Seerr.
func (s *Server) forgetSeerrSessions(ctx context.Context) {
	st := s.Store.Get()
	if st.Seerr != nil {
		for _, p := range st.Profiles {
			if p.SeerrCookie != "" {
				ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_ = seerr.New(st.Seerr.URL).WithCookie(p.SeerrCookie).Logout(ctx)
				cancel()
			}
		}
	}
	_ = s.Store.Update(func(st *config.State) error {
		clearSeerrSessions(st)
		return nil
	})
	s.resetSeerrCaches()
}

func (s *Server) resetSeerrCaches() {
	s.seerr.mu.Lock()
	s.seerr.users = map[string]cachedSeerrUser{}
	s.seerr.mu.Unlock()
	s.seerr.cache.clear()
}

func clearSeerrSessions(st *config.State) {
	for _, p := range st.Profiles {
		p.SeerrCookie, p.SeerrUserID = "", 0
	}
}

// seerrSession returns a Seerr client signed in as the active profile, signing in if needed.
func (s *Server) seerrSession(ctx context.Context) (*seerrSession, error) {
	st := s.Store.Get()
	if st.Server == nil {
		return nil, errNoServer
	}
	if st.Seerr == nil {
		return nil, errNoSeerr
	}
	p, ok := st.Profiles[st.ActiveProfile]
	if !ok {
		return nil, errNotSignedIn
	}
	if p.SeerrCookie != "" {
		return &seerrSession{Client: seerr.New(st.Seerr.URL).WithCookie(p.SeerrCookie), profile: *p, userID: p.SeerrUserID}, nil
	}
	return s.seerrSignIn(ctx, p.UserID, "")
}

// seerrSignIn creates a Seerr session for a profile. stale is the cookie that just
// stopped working; if another request already replaced it, that session is reused.
func (s *Server) seerrSignIn(ctx context.Context, profileID, stale string) (*seerrSession, error) {
	s.seerr.signIn.Lock()
	defer s.seerr.signIn.Unlock()

	st := s.Store.Get()
	p, ok := st.Profiles[profileID]
	if !ok || st.Seerr == nil || st.Server == nil {
		return nil, errNotSignedIn
	}
	base := seerr.New(st.Seerr.URL)
	if p.SeerrCookie != "" && p.SeerrCookie != stale {
		return &seerrSession{Client: base.WithCookie(p.SeerrCookie), profile: *p, userID: p.SeerrUserID}, nil
	}

	qc, err := base.QuickConnectInitiate(ctx)
	if err != nil {
		slog.Warn("seerr quick connect failed", "err", err)
		if isNetError(err) {
			return nil, err
		}
		return nil, &seerrAccessError{"Seerr couldn't start a sign-in. Make sure Quick Connect is turned on in Jellyfin."}
	}
	jf := jellyfin.New(st.Server.URL, s.device()).WithToken(p.Token)
	if err := jf.QuickConnectAuthorize(ctx, qc.Code); err != nil {
		slog.Warn("authorizing seerr quick connect failed", "err", err)
		if jellyfin.IsUnauthorized(err) {
			return nil, err
		}
		return nil, &seerrAccessError{"Seerr and PiCouch seem to use different Jellyfin servers."}
	}
	user, sc, err := base.QuickConnectAuthenticate(ctx, qc.Secret)
	if err != nil {
		slog.Warn("seerr sign-in failed", "profile", p.Name, "err", err)
		if seerr.IsForbidden(err) || seerr.IsUnauthorized(err) {
			return nil, &seerrAccessError{fmt.Sprintf("%s doesn't have a Seerr account yet. Ask whoever runs Seerr to import this Jellyfin user.", p.Name)}
		}
		return nil, err
	}
	err = s.Store.Update(func(st *config.State) error {
		if sp, ok := st.Profiles[profileID]; ok {
			sp.SeerrCookie, sp.SeerrUserID = sc.Cookie, user.ID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.seerr.mu.Lock()
	s.seerr.users[profileID] = cachedSeerrUser{user: user, fetched: time.Now()}
	s.seerr.mu.Unlock()
	slog.Info("signed in to seerr", "profile", p.Name, "seerrUser", user.ID)
	p.SeerrCookie, p.SeerrUserID = sc.Cookie, user.ID
	return &seerrSession{Client: sc, profile: *p, userID: user.ID}, nil
}

// withSeerrSession runs fn signed in as the active profile, signing in again once if the session expired.
func (s *Server) withSeerrSession(ctx context.Context, fn func(ctx context.Context, sess *seerrSession) (any, error)) (any, error) {
	sess, err := s.seerrSession(ctx)
	if err != nil {
		return nil, err
	}
	out, err := fn(ctx, sess)
	if seerr.IsUnauthorized(err) {
		sess, err = s.seerrSignIn(ctx, sess.profile.UserID, sess.Cookie)
		if err != nil {
			return nil, err
		}
		out, err = fn(ctx, sess)
	}
	return out, err
}

// withSeerr is withSeerrSession for HTTP handlers.
func (s *Server) withSeerr(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, sess *seerrSession) (any, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := s.withSeerrSession(ctx, fn)
	if err != nil {
		writeSeerrError(w, err)
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func seerrErrorMessage(err error) string {
	var access *seerrAccessError
	var apiErr *seerr.APIError
	switch {
	case errors.Is(err, errNoSeerr), errors.Is(err, errNoServer):
		return err.Error()
	case errors.Is(err, errNotSignedIn):
		return "Choose a profile first"
	case errors.As(err, &access):
		return access.msg
	case jellyfin.IsUnauthorized(err):
		return "Sign-in was rejected by the Jellyfin server"
	case seerr.IsForbidden(err):
		if m := seerr.Message(err); m != "" && !strings.Contains(strings.ToLower(m), "permission to access") {
			return m
		}
		return "Your profile isn't allowed to do that in Seerr"
	case errors.As(err, &apiErr):
		return "Seerr returned an error"
	default:
		return "Can't reach Seerr"
	}
}

func writeSeerrError(w http.ResponseWriter, err error) {
	var access *seerrAccessError
	var apiErr *seerr.APIError
	msg := seerrErrorMessage(err)
	switch {
	case errors.Is(err, errNoSeerr):
		writeJSON(w, http.StatusConflict, map[string]string{"error": msg, "code": "no-seerr"})
	case errors.Is(err, errNoServer):
		writeError(w, http.StatusConflict, msg)
	case errors.Is(err, errNotSignedIn), jellyfin.IsUnauthorized(err):
		writeError(w, http.StatusUnauthorized, msg)
	case errors.As(err, &access), seerr.IsForbidden(err):
		writeError(w, http.StatusForbidden, msg)
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound:
		writeError(w, http.StatusNotFound, "Not found")
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict:
		writeError(w, http.StatusConflict, orElse(apiErr.Message, "That's already been requested"))
	case errors.As(err, &apiErr):
		slog.Warn("seerr error", "err", err)
		writeError(w, http.StatusBadGateway, msg)
	default:
		slog.Warn("seerr unreachable", "err", err)
		writeError(w, http.StatusBadGateway, msg)
	}
}

// OriginalLanguage returns the language a movie or show was made in (ISO 639-1,
// TMDB's via Seerr), or "" when that isn't known.
func (s *Server) OriginalLanguage(ctx context.Context, jf *jellyfin.Client, userID string, item *jellyfin.Item) string {
	title, kind := item.ID, "movie"
	switch item.Type {
	case "Movie":
	case "Episode":
		title, kind = item.SeriesID, "tv"
	default:
		return ""
	}
	if title == "" {
		return ""
	}
	v, err := s.seerr.cache.get(ctx, "language:"+title, 24*time.Hour, func(ctx context.Context) (any, error) {
		ids := item.ProviderIDs
		if kind == "tv" {
			show, err := jf.ItemWithFields(ctx, userID, title, "ProviderIds")
			if err != nil {
				return nil, err
			}
			ids = show.ProviderIDs
		}
		id, err := strconv.Atoi(ids["Tmdb"])
		if err != nil || id <= 0 {
			return "", nil
		}
		return s.withSeerrSession(ctx, func(ctx context.Context, sess *seerrSession) (any, error) {
			if kind == "tv" {
				t, err := sess.TV(ctx, id)
				if err != nil {
					return nil, err
				}
				return t.OriginalLanguage, nil
			}
			m, err := sess.Movie(ctx, id)
			if err != nil {
				return nil, err
			}
			return m.OriginalLanguage, nil
		})
	})
	if err != nil {
		slog.Debug("original language unknown", "item", item.ID, "err", err)
		return ""
	}
	return v.(string)
}
