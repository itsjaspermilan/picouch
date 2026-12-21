package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
)

// fakeSeerr signs people in through Jellyfin Quick Connect and serves a few titles.
type fakeSeerr struct {
	*httptest.Server
	mu        sync.Mutex
	sessions  map[string]bool
	signIns   int
	noAccount bool
	requests  []map[string]any // what was POSTed to /request
	media     int              // status of the requested show
	reqStatus int
}

func newFakeSeerr(t *testing.T) *fakeSeerr {
	f := &fakeSeerr{sessions: map[string]bool{}, media: 2, reqStatus: 1}
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ck, err := r.Cookie("connect.sid")
			f.mu.Lock()
			ok := err == nil && f.sessions[ck.Value]
			f.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				write(w, map[string]any{"message": "Unauthorized"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		write(w, map[string]any{"version": "3.5.2"})
	})
	mux.HandleFunc("GET /api/v1/settings/public", func(w http.ResponseWriter, _ *http.Request) {
		write(w, map[string]any{"initialized": true, "applicationTitle": "Seerr", "mediaServerType": 2, "partialRequestsEnabled": true})
	})
	mux.HandleFunc("POST /api/v1/auth/jellyfin/quickconnect/initiate", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		f.signIns++
		n := f.signIns
		f.mu.Unlock()
		write(w, map[string]any{"code": "code" + strconv.Itoa(n), "secret": "secret" + strconv.Itoa(n)})
	})
	mux.HandleFunc("POST /api/v1/auth/jellyfin/quickconnect/authenticate", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Secret string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		code := strings.Replace(body.Secret, "secret", "code", 1)
		if _, ok := authorizedCodes.Load(code); !ok {
			http.Error(w, `{"message":"not authorized"}`, http.StatusUnauthorized)
			return
		}
		if f.noAccount {
			http.Error(w, `{"message":"Access denied."}`, http.StatusForbidden)
			return
		}
		sid := "sid-" + code
		f.mu.Lock()
		f.sessions[sid] = true
		f.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: sid})
		write(w, map[string]any{"id": 3, "displayName": "Jasper", "jellyfinUserId": jasperID, "permissions": 32})
	})
	mux.HandleFunc("GET /api/v1/auth/me", authed(func(w http.ResponseWriter, _ *http.Request) {
		write(w, map[string]any{"id": 3, "displayName": "Jasper", "jellyfinUserId": jasperID, "permissions": 32})
	}))
	mux.HandleFunc("GET /api/v1/discover/trending", authed(func(w http.ResponseWriter, _ *http.Request) {
		write(w, map[string]any{"page": 1, "totalPages": 1, "results": []map[string]any{
			{"id": 1, "mediaType": "tv", "name": "Severance", "firstAirDate": "2022-02-17", "posterPath": "/s.jpg", "genreIds": []int{18, 9648},
				"mediaInfo": map[string]any{"status": 5, "jellyfinMediaId": "abc"}},
			{"id": 2, "mediaType": "tv", "name": "Late Night Talk", "posterPath": "/t.jpg", "genreIds": []int{10767}},
			{"id": 3, "mediaType": "person", "name": "Adam Scott", "profilePath": "/a.jpg"},
			{"id": 4, "mediaType": "movie", "title": "Dune", "releaseDate": "2021-09-15", "posterPath": "/d.jpg"},
		}})
	}))
	mux.HandleFunc("GET /api/v1/tv/{id}", authed(func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		write(w, map[string]any{"id": 7, "name": "Pluribus", "posterPath": "/p.jpg", "backdropPath": "/b.jpg",
			"seasons": []map[string]any{{"seasonNumber": 0, "name": "Specials"}, {"seasonNumber": 1, "name": "Season 1"}, {"seasonNumber": 2, "name": "Season 2"}, {"seasonNumber": 3, "name": "Season 3"}},
			"mediaInfo": map[string]any{"status": f.media, "seasons": []map[string]any{{"seasonNumber": 1, "status": 5}},
				"requests": []map[string]any{{"id": 9, "status": f.reqStatus, "seasons": []map[string]any{{"seasonNumber": 2}}, "requestedBy": map[string]any{"displayName": "Arya"}}}},
		})
	}))
	mux.HandleFunc("POST /api/v1/request", authed(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.requests = append(f.requests, body)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		write(w, map[string]any{"id": 10, "status": 2, "type": "tv"})
	}))
	mux.HandleFunc("GET /api/v1/request", authed(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		write(w, map[string]any{"results": []map[string]any{
			{"id": 9, "status": f.reqStatus, "type": "tv", "media": map[string]any{"tmdbId": 7, "status": f.media, "jellyfinMediaId": "plur"}},
		}})
	}))
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeSeerr) expireSessions() {
	f.mu.Lock()
	f.sessions = map[string]bool{}
	f.mu.Unlock()
}

func seerrAPI(t *testing.T) (*testAPI, *fakeSeerr) {
	api := signedInAPI(t, fakeJellyfin(t, nil))
	sr := newFakeSeerr(t)
	if code := api.call("POST", "/api/seerr", `{"address":"`+sr.URL+`"}`, nil); code != 200 {
		t.Fatalf("connect seerr: %d", code)
	}
	return api, sr
}

func TestSeerrSignsInAutomaticallyAndAgainWhenExpired(t *testing.T) {
	api, sr := seerrAPI(t)

	var list dList
	if code := api.call("GET", "/api/discover/list?src=trending", "", &list); code != 200 {
		t.Fatalf("trending: %d", code)
	}
	var titles []string
	for _, it := range list.Items {
		titles = append(titles, it.Title+":"+it.Status)
	}
	// People and talk shows are left out of browsing rows.
	if got := strings.Join(titles, ","); got != "Severance:available,Dune:" {
		t.Fatalf("items = %s", got)
	}
	if list.Items[0].LibraryID != "abc" || list.Items[0].Key != "tv-1" {
		t.Fatalf("severance = %+v", list.Items[0])
	}
	if p := api.store.Get().Profiles[jasperID]; p.SeerrCookie == "" || p.SeerrUserID != 3 {
		t.Fatalf("session not stored: %+v", p)
	}

	sr.expireSessions()
	api.srv.seerr.cache.clear()
	if code := api.call("GET", "/api/discover/list?src=trending", "", nil); code != 200 {
		t.Fatalf("trending after expiry: %d", code)
	}
	if sr.signIns != 2 {
		t.Fatalf("sign-ins = %d, want 2", sr.signIns)
	}
}

func TestSeerrWithoutAccountExplainsWhy(t *testing.T) {
	api, sr := seerrAPI(t)
	sr.noAccount = true
	sr.expireSessions()
	var out map[string]string
	if code := api.call("GET", "/api/discover/list?src=trending", "", &out); code != http.StatusForbidden {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out["error"], "doesn't have a Seerr account") {
		t.Fatalf("error = %q", out["error"])
	}
}

func TestNoSeerrConfigured(t *testing.T) {
	api := signedInAPI(t, fakeJellyfin(t, nil))
	var out map[string]string
	if code := api.call("GET", "/api/discover", "", &out); code != http.StatusConflict || out["code"] != "no-seerr" {
		t.Fatalf("code = %d %v", code, out)
	}
}

func TestRequestSeasonsAndTitleStatus(t *testing.T) {
	api, sr := seerrAPI(t)

	var title dTitle
	if code := api.call("POST", "/api/discover/request", `{"type":"tv","id":7,"seasons":[3]}`, &title); code != 200 {
		t.Fatalf("request: %d", code)
	}
	if len(sr.requests) != 1 || sr.requests[0]["mediaType"] != "tv" {
		t.Fatalf("requests = %v", sr.requests)
	}
	if seasons, _ := json.Marshal(sr.requests[0]["seasons"]); string(seasons) != "[3]" {
		t.Fatalf("seasons = %s", seasons)
	}
	// Specials are hidden; season 1 is in the library and Arya asked for season 2.
	var got []string
	for _, s := range title.Seasons {
		got = append(got, strconv.Itoa(s.Number)+":"+s.Status)
	}
	if strings.Join(got, ",") != "1:available,2:requested,3:" {
		t.Fatalf("seasons = %v", got)
	}
	if title.Status != "requested" || title.RequestedBy != "Arya" || !title.CanRequest || !title.PartialSeasons {
		t.Fatalf("title = %+v", title)
	}
}

func TestRequestWatcherAnnouncesAvailableTitles(t *testing.T) {
	api, sr := seerrAPI(t)
	ch, unsub := api.srv.Hub.Subscribe()
	defer unsub()

	ctx := context.Background()
	known, err := api.srv.pollRequests(ctx, nil)
	if err != nil || len(known) != 1 {
		t.Fatalf("first poll: %v %v", known, err)
	}
	sr.mu.Lock()
	sr.media, sr.reqStatus = 5, 2
	sr.mu.Unlock()
	if _, err := api.srv.pollRequests(ctx, known); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type != "notify" {
				continue
			}
			n := ev.Data.(*Notification)
			if n.Title != "Pluribus" || n.Message != "Ready to watch" || n.LibraryID != "plur" || n.Image != "/b.jpg" {
				t.Fatalf("notification = %+v", n)
			}
			return
		case <-timeout:
			t.Fatal("no notification")
		}
	}
}

func TestSourcesAreValidated(t *testing.T) {
	s := New(Options{Store: &config.Store{}})
	for src, ok := range map[string]bool{
		"trending": true, "popular:movie": true, "genre:tv:16": true, "genre:movie:28|12": true,
		"studio:420": true, "mood:quick": true, "world:anime": true, "recs:tv:1399": true,
		"popular:music": false, "genre:movie:x": false, "studio:abc": false, "mood:nope": false, "": false,
	} {
		if _, got := s.resolveSource(src); got != ok {
			t.Errorf("%q: valid = %v", src, got)
		}
	}
}
