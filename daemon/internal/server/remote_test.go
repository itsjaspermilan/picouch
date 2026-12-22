package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
)

func TestRemoteControllerCommands(t *testing.T) {
	store, err := config.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakePlayer{}
	s := New(Options{UI: fstest.MapFS{}, Store: store, Hub: events.NewHub(), Player: fp})
	api := &testAPI{t: t, h: s.Handler(), store: store}

	if code := api.call("POST", "/api/player/command", `{"command":"pause"}`, nil); code != http.StatusConflict {
		t.Errorf("command while idle: %d", code)
	}
	fp.active = true
	for body, want := range map[string]int{
		`{"command":"seek"}`:                 400,
		`{"command":"seek","position":-1}`:   400,
		`{"command":"explode"}`:              400,
		`{"command":"seek","position":61.5}`: 204,
	} {
		if code := api.call("POST", "/api/player/command", body, nil); code != want {
			t.Errorf("%s = %d, want %d", body, code, want)
		}
	}
	for _, c := range []string{"pause", "play", "next"} {
		api.call("POST", "/api/player/command", `{"command":"`+c+`"}`, nil)
	}
	if got := strings.Join(fp.cmds, ","); got != "seek 61.5,pause,play" || len(fp.keys) != 1 || fp.keys[0] != "next" {
		t.Errorf("player got cmds %q keys %v", got, fp.keys)
	}

	var st deviceState
	api.call("GET", "/api/state", "", &st)
	if st.App != "player" || st.Player.State != "playing" || st.TV.TV != "unknown" || st.Profile != nil {
		t.Errorf("state = %+v", st)
	}
	if code := api.call("POST", "/api/app", `{"app":"settings"}`, nil); code != 400 {
		t.Errorf("unknown app: %d", code)
	}
}

func TestRemoteClientsOnlySeeRemoteEvents(t *testing.T) {
	api := newTestAPI(t)
	asRemote := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.2.50:4000"
		api.h.ServeHTTP(w, r)
	})
	ts := httptest.NewServer(asRemote)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	// The subscription is registered asynchronously; keep publishing until something arrives.
	got := make(chan events.Event, 1)
	go func() {
		var ev events.Event
		if wsjson.Read(ctx, conn, &ev) == nil {
			got <- ev
		}
	}()
	for {
		api.srv.Hub.Publish(events.Event{Type: "notify", Data: "private"})
		api.srv.Hub.Publish(events.Event{Type: "input", Key: "up"})
		api.srv.Hub.Publish(events.Event{Type: "cec", Data: "tv"})
		select {
		case ev := <-got:
			if ev.Type != "cec" {
				t.Fatalf("remote client got %+v", ev)
			}
			return
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("no event received")
		}
	}
}

func TestRemoteClientsMayFetchArtwork(t *testing.T) {
	api := newTestAPI(t)
	req := httptest.NewRequest("GET", "/api/images/"+jasperID+"/Primary", nil)
	req.RemoteAddr = "192.168.2.50:4000"
	rec := httptest.NewRecorder()
	api.h.ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden {
		t.Error("artwork is forbidden to remote clients")
	}
}
