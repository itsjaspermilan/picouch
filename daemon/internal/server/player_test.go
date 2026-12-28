package server

import (
	"fmt"
	"net/http"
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
func (f *fakePlayer) Stop()          { f.cmds = append(f.cmds, "stop") }
func (f *fakePlayer) Key(key string) { f.keys = append(f.keys, key) }
func (f *fakePlayer) State() player.State {
	if f.active {
		return player.State{State: "playing"}
	}
	return player.State{State: "idle"}
}
func (f *fakePlayer) Active() bool   { return f.active }
func (f *fakePlayer) ApplySettings() { f.cmds = append(f.cmds, "settings") }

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

func TestVolumeLevelingSetting(t *testing.T) {
	api := newTestAPI(t)
	fp := &fakePlayer{}
	api.srv.Player = fp
	var got settings
	if api.call("GET", "/api/settings", "", &got); !got.LevelVolume {
		t.Fatal("volume levelling should be on by default")
	}
	if code := api.call("PUT", "/api/settings", `{"levelVolume":false}`, &got); code != http.StatusOK || got.LevelVolume {
		t.Fatalf("PUT = %d %+v", code, got)
	}
	if api.srv.LevelVolume() || !api.store.Get().VolumeLevelingOff {
		t.Error("setting not saved")
	}
	if len(fp.cmds) != 1 || fp.cmds[0] != "settings" {
		t.Errorf("player not told: %v", fp.cmds)
	}
	// Other settings in later PUTs leave it alone.
	api.call("PUT", "/api/settings", `{}`, &got)
	if got.LevelVolume || len(fp.cmds) != 1 {
		t.Errorf("an empty PUT changed something: %+v %v", got, fp.cmds)
	}
	if code := api.call("PUT", "/api/settings", `{"subtitleSize":"huge"}`, nil); code != http.StatusBadRequest {
		t.Errorf("unknown subtitle size: %d", code)
	}
	if api.call("PUT", "/api/settings", `{"subtitleSize":"large"}`, &got); got.SubtitleSize != "large" || api.srv.SubtitleSize() != "large" {
		t.Errorf("subtitle size not saved: %+v", got)
	}
}

func TestTrackPrefsArePerProfile(t *testing.T) {
	api := newTestAPI(t)
	_ = api.store.Update(func(st *config.State) error {
		st.Profiles = map[string]*config.Profile{jasperID: {UserID: jasperID, Name: "Jasper"}}
		st.ActiveProfile = jasperID
		return nil
	})
	var got settings
	if api.call("GET", "/api/settings", "", &got); !got.OriginalAudio || got.AudioLanguage != "eng" || got.Subtitles || got.SubtitleLanguage != "eng" {
		t.Fatalf("defaults = %+v, want original audio, else English, and subtitles off", got)
	}
	if code := api.call("PUT", "/api/settings", `{"audioLanguage":"english"}`, nil); code != http.StatusBadRequest {
		t.Errorf("bad language code: %d", code)
	}
	if code := api.call("PUT", "/api/settings", `{"originalAudio":false,"audioLanguage":"tam","subtitles":true}`, &got); code != http.StatusOK ||
		got.OriginalAudio || got.AudioLanguage != "tam" || !got.Subtitles || got.SubtitleLanguage != "eng" {
		t.Fatalf("PUT = %d %+v", code, got)
	}
	if tp := api.srv.TrackPrefs(jasperID); tp.OriginalAudio || tp.AudioLanguage != "tam" || !tp.Subtitles {
		t.Errorf("player sees %+v", tp)
	}
	if tp := api.srv.TrackPrefs("another-user"); !tp.OriginalAudio || tp.AudioLanguage != "eng" || tp.Subtitles {
		t.Errorf("another profile got %+v", tp)
	}
	_ = api.store.Update(func(st *config.State) error { st.ActiveProfile = ""; return nil })
	if code := api.call("PUT", "/api/settings", `{"subtitles":false}`, nil); code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", code)
	}
}

type fakeMusic struct {
	active bool
	keys   []string
	cmds   []string
}

func (f *fakeMusic) Play(req player.MusicRequest) error { f.active = true; return nil }
func (f *fakeMusic) Stop()                              { f.active = false; f.cmds = append(f.cmds, "stop") }
func (f *fakeMusic) Key(key string)                     { f.keys = append(f.keys, key) }
func (f *fakeMusic) Pause()                             { f.cmds = append(f.cmds, "pause") }
func (f *fakeMusic) Resume()                            { f.cmds = append(f.cmds, "play") }
func (f *fakeMusic) Seek(position float64)              { f.cmds = append(f.cmds, fmt.Sprint("seek ", position)) }
func (f *fakeMusic) PlayIndex(i int)                    { f.cmds = append(f.cmds, fmt.Sprint("index ", i)) }
func (f *fakeMusic) Queue() []player.Track              { return nil }
func (f *fakeMusic) Active() bool                       { return f.active }
func (f *fakeMusic) ApplySettings()                     {}
func (f *fakeMusic) MarkFavorite(id string, fav bool) {
	f.cmds = append(f.cmds, fmt.Sprint("favorite ", id, " ", fav))
}
func (f *fakeMusic) State() player.MusicState {
	if f.active {
		return player.MusicState{State: "playing", Type: "Audio"}
	}
	return player.MusicState{State: "idle"}
}

func TestMusicTakesMediaKeysAndMakesWayForVideo(t *testing.T) {
	store, err := config.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	shell, unsubscribe := hub.Subscribe()
	defer unsubscribe()
	fp, fm := &fakePlayer{}, &fakeMusic{}
	s := New(Options{UI: fstest.MapFS{}, Store: store, Hub: hub, Player: fp, Music: fm})
	api := &testAPI{t: t, h: s.Handler(), store: store}

	if code := api.call("POST", "/api/music/play", `{"favorites":true,"id":"`+jasperID+`"}`, nil); code != 400 {
		t.Errorf("favourites with an id: %d", code)
	}
	if code := api.call("POST", "/api/music/play", `{"favorites":true}`, nil); code != 202 {
		t.Errorf("favourites: %d", code)
	}
	if code := api.call("POST", "/api/music/play", `{"id":"`+jasperID+`"}`, nil); code != 202 || !fm.active {
		t.Fatalf("music play: %d", code)
	}
	var state struct{ App string }
	if api.call("GET", "/api/state", "", &state); state.App != "music" {
		t.Errorf("app = %q while music plays", state.App)
	}

	// Media keys control the music; the arrows keep moving around the shell.
	api.call("POST", "/api/input", `{"key":"next"}`, nil)
	api.call("POST", "/api/input", `{"key":"down"}`, nil)
	if ev := <-shell; ev.Key != "down" || len(fm.keys) != 1 || fm.keys[0] != "next" {
		t.Errorf("shell got %+v, music got %v", ev, fm.keys)
	}
	// Home Assistant's transport controls reach the music too.
	if code := api.call("POST", "/api/player/command", `{"command":"pause"}`, nil); code != 204 || fm.cmds[len(fm.cmds)-1] != "pause" {
		t.Errorf("pause: %d %v", code, fm.cmds)
	}

	// A video takes over.
	api.call("POST", "/api/player/play", `{"id":"`+jasperID+`"}`, nil)
	if fm.active || len(fp.played) != 1 {
		t.Errorf("video didn't replace the music: music active %v, played %v", fm.active, fp.played)
	}
}
