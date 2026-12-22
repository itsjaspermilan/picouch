package server

import (
	"fmt"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/player"
)

type fakePlayer struct {
	active bool
	keys   []string
	played []string
	cmds   []string
}

func (f *fakePlayer) Pause()                { f.cmds = append(f.cmds, "pause") }
func (f *fakePlayer) Resume()               { f.cmds = append(f.cmds, "play") }
func (f *fakePlayer) Seek(position float64) { f.cmds = append(f.cmds, fmt.Sprint("seek ", position)) }

func (f *fakePlayer) Play(id string, fromStart bool) error {
	f.played = append(f.played, id)
	return nil
}
func (f *fakePlayer) Stop()               { f.cmds = append(f.cmds, "stop") }
func (f *fakePlayer) Key(key string)      { f.keys = append(f.keys, key) }
func (f *fakePlayer) State() player.State { return player.State{State: "playing"} }
func (f *fakePlayer) Active() bool        { return f.active }

func TestRemoteDrivesThePlayerWhileItIsActive(t *testing.T) {
	store, err := config.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	shell, unsubscribe := hub.Subscribe()
	defer unsubscribe()
	fp := &fakePlayer{}
	s := New(Options{UI: fstest.MapFS{}, Store: store, Hub: hub, Player: fp})
	api := &testAPI{t: t, h: s.Handler(), store: store}

	api.call("POST", "/api/input", `{"key":"select"}`, nil)
	if ev := <-shell; ev.Key != "select" || len(fp.keys) != 0 {
		t.Fatalf("idle player: shell got %+v, player got %v", ev, fp.keys)
	}

	fp.active = true
	api.call("POST", "/api/input", `{"key":"left"}`, nil)
	select {
	case ev := <-shell:
		t.Errorf("shell got %+v during playback", ev)
	default:
	}
	if len(fp.keys) != 1 || fp.keys[0] != "left" {
		t.Errorf("player keys = %v", fp.keys)
	}

	// Power logs off: playback stops and the shell goes back to the profiles.
	api.call("POST", "/api/input", `{"key":"power"}`, nil)
	if ev := <-shell; ev.Key != "power" || len(fp.cmds) != 1 || fp.cmds[0] != "stop" {
		t.Errorf("power: shell got %+v, player cmds %v", ev, fp.cmds)
	}
	// So does "profiles" (holding Home on the Home Assistant remote).
	api.call("POST", "/api/input", `{"key":"profiles"}`, nil)
	if ev := <-shell; ev.Key != "power" {
		t.Errorf("profiles: shell got %+v", ev)
	}

	if code := api.call("POST", "/api/player/play", `{"id":"../../etc"}`, nil); code != 400 {
		t.Errorf("bad id: %d", code)
	}
	if code := api.call("POST", "/api/player/play", `{"id":"`+jasperID+`"}`, nil); code != 202 || len(fp.played) != 1 {
		t.Errorf("play: %d %v", code, fp.played)
	}
}
