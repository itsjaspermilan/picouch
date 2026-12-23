package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

const jasperID = "8e8f353430014b57be517486401b05a4"

// fakeJellyfin implements just enough of the Jellyfin API for the profile flows.
func fakeJellyfin(t *testing.T, qcApproved *atomic.Bool) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /System/Info/Public", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Id":"srv1","ServerName":"mediaserver","Version":"12.4.0"}`))
	})
	mux.HandleFunc("GET /Users/Public", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"Id":"` + jasperID + `","Name":"Jasper","HasPassword":true,"PrimaryImageTag":"x"},{"Id":"600c8313bf9f4d6f873bc4a2aa5d1fd9","Name":"Arya"}]`))
	})
	mux.HandleFunc("POST /Users/AuthenticateByName", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["Username"] != "Jasper" || body["Pw"] != "hunter2" {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"User":{"Id":"` + jasperID + `","Name":"Jasper"},"AccessToken":"tok-pw"}`))
	})
	mux.HandleFunc("GET /QuickConnect/Enabled", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("true")) })
	mux.HandleFunc("POST /QuickConnect/Initiate", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Secret":"sec","Code":"424242"}`))
	})
	mux.HandleFunc("GET /QuickConnect/Connect", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"Secret": "sec", "Authenticated": qcApproved.Load()})
	})
	mux.HandleFunc("POST /Users/AuthenticateWithQuickConnect", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"User":{"Id":"` + jasperID + `","Name":"Jasper"},"AccessToken":"tok-qc"}`))
	})
	mux.HandleFunc("GET /Users/Me", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), `Token="tok-`) {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"Id":"` + jasperID + `","Name":"Jasper"}`))
	})
	mux.HandleFunc("POST /QuickConnect/Authorize", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), `Token="tok-`) {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		authorizedCodes.Store(r.URL.Query().Get("code"), true)
		_, _ = w.Write([]byte("true"))
	})
	mux.HandleFunc("POST /Sessions/Logout", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	libraryRoutes(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

// authorizedCodes are Quick Connect codes approved through the fake Jellyfin.
var authorizedCodes sync.Map

type testAPI struct {
	t     *testing.T
	h     http.Handler
	store *config.Store
	srv   *Server
}

func newTestAPI(t *testing.T) *testAPI {
	store, err := config.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<h1>PiCouch</h1>")}}
	s := New(Options{Version: "1.2.3", UI: ui, Store: store, Hub: events.NewHub()})
	return &testAPI{t: t, h: s.Handler(), store: store, srv: s}
}

func (a *testAPI) call(method, path, body string, out any) int {
	a.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			a.t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func TestSetupAndSignInFlows(t *testing.T) {
	var approved atomic.Bool
	jf := fakeJellyfin(t, &approved)
	api := newTestAPI(t)

	if code := api.call("GET", "/api/profiles", "", nil); code != http.StatusConflict {
		t.Fatalf("profiles before setup: %d", code)
	}
	var srv config.Server
	if code := api.call("POST", "/api/setup/server", `{"address":"`+jf.URL+`"}`, &srv); code != 200 || srv.ID != "srv1" {
		t.Fatalf("setup: %d %+v", code, srv)
	}

	var profiles []profileSummary
	api.call("GET", "/api/profiles", "", &profiles)
	if len(profiles) != 2 || profiles[0].Name != "Arya" || profiles[1].SignedIn {
		t.Fatalf("profiles: %+v", profiles)
	}

	if code := api.call("POST", "/api/profiles/"+jasperID+"/password", `{"password":"nope"}`, nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	if code := api.call("POST", "/api/profiles/"+jasperID+"/password", `{"password":"hunter2"}`, nil); code != 200 {
		t.Fatalf("password login: %d", code)
	}
	if st := api.store.Get(); st.ActiveProfile != jasperID || st.Profiles[jasperID].Token != "tok-pw" {
		t.Fatalf("state after login: %+v", st)
	}

	var qc map[string]string
	api.call("POST", "/api/quickconnect", "", &qc)
	if qc["code"] != "424242" || qc["id"] == "" || strings.Contains(qc["id"], "sec") {
		t.Fatalf("quick connect start: %+v", qc)
	}
	if code := api.call("GET", "/api/quickconnect/"+qc["id"], "", nil); code != http.StatusAccepted {
		t.Fatalf("pending poll: %d", code)
	}
	approved.Store(true)
	if code := api.call("GET", "/api/quickconnect/"+qc["id"], "", nil); code != 200 {
		t.Fatalf("approved poll: %d", code)
	}
	if api.store.Get().Profiles[jasperID].Token != "tok-qc" {
		t.Fatal("quick connect token not saved")
	}
	if code := api.call("GET", "/api/quickconnect/"+qc["id"], "", nil); code != http.StatusGone {
		t.Fatalf("reused code: %d", code)
	}

	if code := api.call("POST", "/api/profiles/"+jasperID+"/activate", "", nil); code != 200 {
		t.Fatalf("activate: %d", code)
	}
	var status statusResponse
	api.call("GET", "/api/status", "", &status)
	if status.ActiveProfile == nil || status.ActiveProfile.Name != "Jasper" || status.Server.Name != "mediaserver" {
		t.Fatalf("status: %+v", status)
	}

	// Each profile keeps its own theme colour, even after signing out.
	if code := api.call("PUT", "/api/profiles/"+jasperID+"/accent", `{"accent":"red"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad accent: %d", code)
	}
	if code := api.call("PUT", "/api/profiles/"+jasperID+"/accent", `{"accent":"#4C9DFF"}`, nil); code != http.StatusNoContent {
		t.Fatalf("accent: %d", code)
	}
	api.call("GET", "/api/status", "", &status)
	if status.ActiveProfile.Accent != "#4c9dff" || api.srv.ActiveAccent() != "#4c9dff" {
		t.Fatalf("accent not active: %+v", status.ActiveProfile)
	}

	// A revoked token signs the profile out instead of activating it.
	_ = api.store.Update(func(st *config.State) error { st.Profiles[jasperID].Token = "revoked"; return nil })
	if code := api.call("POST", "/api/profiles/"+jasperID+"/activate", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("revoked activate: %d", code)
	}
	if _, ok := api.store.Get().Profiles[jasperID]; ok {
		t.Fatal("revoked profile kept")
	}
	var after []profileSummary
	api.call("GET", "/api/profiles", "", &after)
	for _, p := range after {
		if p.ID == jasperID && (p.Accent != "#4c9dff" || p.SignedIn) {
			t.Fatalf("accent lost on sign-out: %+v", p)
		}
	}
	if code := api.call("PUT", "/api/profiles/"+jasperID+"/accent", `{"accent":"#ffffff"}`, nil); code != http.StatusUnauthorized {
		t.Fatalf("accent while signed out: %d", code)
	}
}

func TestRemoteClientsLimitedToStatusAndInput(t *testing.T) {
	api := newTestAPI(t)
	for path, want := range map[string]int{"/api/status": 200, "/api/profiles": 403, "/": 200} {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "192.168.2.50:4000"
		rec := httptest.NewRecorder()
		api.h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("remote GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestWiFiStaysOnTV(t *testing.T) {
	h := New(Options{AllowRemote: true, UI: fstest.MapFS{}}).Handler()
	for _, method := range []string{"GET", "POST"} {
		req := httptest.NewRequest(method, "/api/system/wifi", nil)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("remote %s wifi = %d", method, rec.Code)
		}
	}
}

func TestInputReachesEventSocket(t *testing.T) {
	api := newTestAPI(t)
	ts := httptest.NewServer(api.h)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	// The subscription is registered asynchronously; retry until the event arrives.
	got := make(chan events.Event, 1)
	go func() {
		var ev events.Event
		if wsjson.Read(ctx, conn, &ev) == nil {
			got <- ev
		}
	}()
	for {
		resp, err := http.Post(ts.URL+"/api/input", "application/json", bytes.NewBufferString(`{"key":"left"}`))
		if err != nil || resp.StatusCode != http.StatusNoContent {
			t.Fatalf("input: %v %v", resp, err)
		}
		select {
		case ev := <-got:
			if ev.Type != "input" || ev.Key != "left" {
				t.Fatalf("event %+v", ev)
			}
			return
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("no event received")
		}
	}
}
