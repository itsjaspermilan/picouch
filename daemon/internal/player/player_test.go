package player

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/loudness"
	"github.com/itsjaspermilan/picouch/daemon/internal/mpv"
)

const (
	episodeID = "bc388f2f8fbb6aa6b8a5aa3420692010"
	nextID    = "0e0e5f1aa1c84b3c9d6a2f7d5c1b9a11"
	seriesID  = "5d2c4b8e9f0a4c1d8e7f6a5b4c3d2e1f"
	userID    = "8e8f353430014b57be517486401b05a4"
)

func TestMPVTrackIDSkipsExternalStreams(t *testing.T) {
	src := jellyfin.MediaSource{MediaStreams: []jellyfin.MediaStream{
		{Index: 0, Type: "Video"},
		{Index: 1, Type: "Audio"},
		{Index: 2, Type: "Audio"},
		{Index: 3, Type: "Subtitle", IsExternal: true, DeliveryURL: "/Videos/x/Subtitles/3/0/Stream.srt"},
		{Index: 4, Type: "Subtitle"},
		{Index: 5, Type: "Subtitle"},
	}}
	cases := map[int]int{1: 1, 2: 2, 3: 0, 4: 1, 5: 2, -1: 0, 9: 0}
	for index, want := range cases {
		if got := mpvTrackID(src, index); got != want {
			t.Errorf("mpvTrackID(%d) = %d, want %d", index, got, want)
		}
	}
	if _, ok := externalSub(src, 3, true); !ok {
		t.Error("external subtitle file not loaded separately")
	}
	if _, ok := externalSub(src, 4, true); ok {
		t.Error("embedded subtitle loaded separately during direct play")
	}
}

func TestPickTracks(t *testing.T) {
	def := 2
	src := jellyfin.MediaSource{DefaultAudioStreamIndex: &def, MediaStreams: []jellyfin.MediaStream{
		{Index: 0, Type: "Video"},
		{Index: 1, Type: "Audio", Language: "eng", Title: "Director's Commentary"},
		{Index: 2, Type: "Audio", Language: "jpn", IsDefault: true},
		{Index: 3, Type: "Audio", Language: "en"},
		{Index: 4, Type: "Subtitle", Language: "eng", IsForced: true},
		{Index: 5, Type: "Subtitle", Language: "eng"},
		{Index: 6, Type: "Subtitle", Language: "jpn", IsForced: true},
		{Index: 7, Type: "Subtitle", Language: "spa"},
	}}
	cases := []struct {
		name       string
		prefs      TrackPrefs
		original   string
		audio, sub int
	}{
		{"English audio, not the commentary; forced English subtitles only", TrackPrefs{AudioLanguage: "eng", SubtitleLanguage: "eng"}, "", 3, 4},
		{"no language keeps Jellyfin's default and its forced subtitles", TrackPrefs{}, "", 2, 6},
		{"subtitles on skip forced ones", TrackPrefs{AudioLanguage: "eng", Subtitles: true, SubtitleLanguage: "eng"}, "", 3, 5},
		{"other subtitle language", TrackPrefs{AudioLanguage: "jpn", Subtitles: true, SubtitleLanguage: "spa"}, "", 2, 7},
		{"missing languages fall back", TrackPrefs{AudioLanguage: "tam", Subtitles: true, SubtitleLanguage: "tam"}, "", 2, 6},
		{"original language comes before English", TrackPrefs{OriginalAudio: true, AudioLanguage: "eng"}, "ja", 2, 6},
		{"English when the original isn't there", TrackPrefs{OriginalAudio: true, AudioLanguage: "eng"}, "ta", 3, 4},
		{"English when the original isn't known", TrackPrefs{OriginalAudio: true, AudioLanguage: "eng"}, "", 3, 4},
		{"original audio turned off", TrackPrefs{AudioLanguage: "eng"}, "ja", 3, 4},
	}
	for _, c := range cases {
		if a, s := pickTracks(src, c.prefs, c.original); a != c.audio || s != c.sub {
			t.Errorf("%s: got audio %d, subtitles %d; want %d, %d", c.name, a, s, c.audio, c.sub)
		}
	}
}

func TestTrackLabels(t *testing.T) {
	cases := []struct {
		s    jellyfin.MediaStream
		want string
	}{
		{jellyfin.MediaStream{Type: "Audio", Language: "eng", DisplayTitle: "English - AAC - Stereo - Default", ChannelLayout: "stereo", Channels: 2}, "English · Stereo"},
		{jellyfin.MediaStream{Type: "Audio", Language: "eng", DisplayTitle: "English - EAC3 - 5.1", ChannelLayout: "5.1(side)", Channels: 6}, "English · 5.1"},
		{jellyfin.MediaStream{Type: "Audio", Language: "eng", DisplayTitle: "Commentary - English - AAC", Title: "Commentary", Channels: 2}, "Commentary · Stereo"},
		{jellyfin.MediaStream{Type: "Audio", DisplayTitle: "AAC - Stereo", Channels: 2}, "Stereo"},
		{jellyfin.MediaStream{Type: "Subtitle", Language: "spa", DisplayTitle: "Spanish - Forced - SUBRIP", IsForced: true}, "Spanish · Forced"},
		{jellyfin.MediaStream{Type: "Subtitle", Index: 7}, "Subtitle 7"},
	}
	for _, c := range cases {
		if got := trackLabel(c.s); got != c.want {
			t.Errorf("trackLabel(%q) = %q, want %q", c.s.DisplayTitle, got, c.want)
		}
	}
}

func TestTrickplayLocate(t *testing.T) {
	tp := &trickplay{Info: jellyfin.TrickplayInfo{Width: 320, Height: 180, TileWidth: 10, TileHeight: 10, ThumbnailCount: 250, Interval: 10000}}
	cases := []struct {
		sec  float64
		tile int
		x, y int
	}{
		{0, 0, 0, 0},
		{25, 0, 640, 0},       // thumbnail 2
		{115, 0, 320, 180},    // thumbnail 11
		{1005, 1, 0, 0},       // thumbnail 100 starts the second tile
		{99999, 2, 2880, 720}, // clamped to the last thumbnail (249)
	}
	for _, c := range cases {
		tile, r := tp.locate(c.sec)
		if tile != c.tile || r.Min.X != c.x || r.Min.Y != c.y || r.Dx() != 320 || r.Dy() != 180 {
			t.Errorf("locate(%v) = %d %v, want %d (%d,%d)", c.sec, tile, r, c.tile, c.x, c.y)
		}
	}
}

func TestRenderEscapesTextAndHidesWhenIdle(t *testing.T) {
	if ass, _ := render(view{Now: time.Now()}); ass != "" {
		t.Errorf("idle OSD drew %q", ass)
	}
	ass, _ := render(view{Title: `Who's {there}\N?`, Bar: 1, Pos: 61, Dur: 3725, Now: time.Date(2025, 1, 1, 20, 0, 0, 0, time.UTC)})
	if strings.Contains(ass, "{there}") || !strings.Contains(ass, `\{there\}`) || strings.Contains(ass, `}Who's {there}\N`) {
		t.Errorf("title not escaped:\n%s", ass)
	}
	for _, want := range []string{"1:01", "-1:01:04", "ends 9:01 PM", "8:00 PM", assColor(colorAccent)} {
		if !strings.Contains(ass, want) {
			t.Errorf("OSD lacks %q", want)
		}
	}
	// The progress bar takes the profile's theme colour.
	ass, _ = render(view{Bar: 1, Pos: 61, Dur: 3725, Now: time.Now(), Accent: "#4c9dff"})
	if !strings.Contains(ass, assColor("#4c9dff")) || strings.Contains(ass, assColor(colorAccent)) {
		t.Error("OSD ignores the profile's accent")
	}
}

// fakeMPV records commands and lets tests inject events.
type fakeMPV struct {
	mu     sync.Mutex
	props  map[string]string // get_property answers, as JSON
	cmds   [][]any
	events chan mpv.Event
	done   chan struct{}
	// nextEntry, when set, numbers loaded files from here on (default: always 7).
	nextEntry int64
}

func newFakeMPV() *fakeMPV {
	return &fakeMPV{events: make(chan mpv.Event), done: make(chan struct{})}
}

func (f *fakeMPV) Command(_ context.Context, args ...any) (json.RawMessage, error) {
	f.mu.Lock()
	f.cmds = append(f.cmds, args)
	f.mu.Unlock()
	switch args[0] {
	case "loadfile":
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.nextEntry != 0 {
			f.nextEntry++
			return json.RawMessage(fmt.Sprintf(`{"playlist_entry_id":%d}`, f.nextEntry-1)), nil
		}
		return json.RawMessage(`{"playlist_entry_id":7}`), nil
	case "get_property":
		f.mu.Lock()
		v, ok := f.props[args[1].(string)]
		f.mu.Unlock()
		if ok {
			return json.RawMessage(v), nil
		}
		if args[1] == "time-pos" {
			return json.RawMessage(`600.5`), nil
		}
	}
	return json.RawMessage(`null`), nil
}

func (f *fakeMPV) Events() <-chan mpv.Event { return f.events }
func (f *fakeMPV) Done() <-chan struct{}    { return f.done }
func (f *fakeMPV) Close() error             { return nil }

// findProp returns the last set_property command for prop.
func (f *fakeMPV) findProp(prop string) []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.cmds) - 1; i >= 0; i-- {
		if f.cmds[i][0] == "set_property" && f.cmds[i][1] == prop {
			return f.cmds[i]
		}
	}
	return nil
}

func (f *fakeMPV) find(name string) []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.cmds) - 1; i >= 0; i-- {
		if f.cmds[i][0] == name {
			return f.cmds[i]
		}
	}
	return nil
}

// count is how many times a command was sent.
func (f *fakeMPV) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.cmds {
		if c[0] == name {
			n++
		}
	}
	return n
}

// fakeServer is a Jellyfin that records playback reports.
type fakeServer struct {
	*httptest.Server
	mu      sync.Mutex
	reports []string
	bodies  []map[string]any
	// stopDelay makes Jellyfin slow to accept stop reports; itemFetches records what
	// had been reported each time the item (and so its resume point) was fetched.
	stopDelay   time.Duration
	itemFetches [][]string
}

func newFakeServer(t *testing.T) *fakeServer {
	fs := &fakeServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /Items/{id}", func(w http.ResponseWriter, r *http.Request) {
		if ch, ok := liveChannels[r.PathValue("id")]; ok {
			fmt.Fprintf(w, `{"Id":%q,"Name":%q,"Type":"TvChannel","ChannelNumber":%q}`, r.PathValue("id"), ch.name, ch.number)
			return
		}
		fs.mu.Lock()
		fs.itemFetches = append(fs.itemFetches, append([]string(nil), fs.reports...))
		fs.mu.Unlock()
		fmt.Fprintf(w, `{"Id":%q,"Name":"The Honking","Type":"Episode","SeriesId":%q,"SeriesName":"Futurama",
			"ParentIndexNumber":3,"IndexNumber":1,"RunTimeTicks":13559350000,
			"UserData":{"PlaybackPositionTicks":4510000000}}`, r.PathValue("id"), seriesID)
	})
	mux.HandleFunc("POST /Items/{id}/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := liveChannels[r.PathValue("id")]; ok {
			fmt.Fprintf(w, `{"PlaySessionId":"ps-live","MediaSources":[{"Id":"src-live","Protocol":"Http",
				"Path":"https://tv.example/%s.m3u8","MediaStreams":[]}]}`, r.PathValue("id"))
			return
		}
		io.WriteString(w, `{"PlaySessionId":"ps1","MediaSources":[{"Id":"src1","SupportsDirectPlay":true,
			"DefaultAudioStreamIndex":2,"DefaultSubtitleStreamIndex":-1,"MediaStreams":[
			{"Index":0,"Type":"Video"},{"Index":1,"Type":"Audio","Language":"eng"},{"Index":2,"Type":"Audio","Language":"jpn","Channels":6},
			{"Index":3,"Type":"Subtitle","Language":"eng"}]}]}`)
	})
	mux.HandleFunc("GET /MediaSegments/{id}", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"Items":[{"Type":"Intro","StartTicks":0,"EndTicks":600000000}]}`)
	})
	mux.HandleFunc("GET /Shows/{id}/Episodes", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"Items":[{"Id":%q},{"Id":%q,"Name":"War Is the H-Word","Type":"Episode","ParentIndexNumber":3,"IndexNumber":2}]}`,
			r.URL.Query().Get("startItemId"), nextID)
	})
	mux.HandleFunc("GET /Items/{id}/Images/{kind}", http.NotFound)
	mux.HandleFunc("GET /LiveTv/Channels", func(w http.ResponseWriter, r *http.Request) {
		// Out of order on purpose: the player goes by channel number.
		fmt.Fprintf(w, `{"Items":[{"Id":%q,"ChannelNumber":"12"},{"Id":%q,"ChannelNumber":"2"},{"Id":%q,"ChannelNumber":"5"}]}`,
			chanC, chanA, chanB)
	})
	mux.HandleFunc("GET /LiveTv/Programs", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		fmt.Fprintf(w, `{"Items":[{"Name":"The National","StartDate":%q,"EndDate":%q},{"Name":"Late Show","StartDate":%q,"EndDate":%q}]}`,
			now.Add(-10*time.Minute).Format(time.RFC3339), now.Add(20*time.Minute).Format(time.RFC3339),
			now.Add(20*time.Minute).Format(time.RFC3339), now.Add(80*time.Minute).Format(time.RFC3339))
	})
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			fs.mu.Lock()
			delay := fs.stopDelay
			fs.mu.Unlock()
			if name == "stopped" {
				time.Sleep(delay)
			}
			fs.mu.Lock()
			fs.reports = append(fs.reports, name)
			fs.bodies = append(fs.bodies, body)
			fs.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("POST /Sessions/Playing", record("start"))
	mux.HandleFunc("POST /Sessions/Playing/Progress", record("progress"))
	mux.HandleFunc("POST /Sessions/Playing/Stopped", record("stopped"))
	fs.Server = httptest.NewServer(mux)
	t.Cleanup(fs.Close)
	return fs
}

const (
	chanA = "c0a0000000000000000000000000000a"
	chanB = "c0b0000000000000000000000000000b"
	chanC = "c0c0000000000000000000000000000c"
)

var liveChannels = map[string]struct{ name, number string }{
	chanA: {"CBC News", "2"}, chanB: {"Pluto Comedy", "5"}, chanC: {"Stingray Jazz", "12"},
}

func (fs *fakeServer) last() (string, map[string]any) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.reports) == 0 {
		return "", nil
	}
	return fs.reports[len(fs.reports)-1], fs.bodies[len(fs.bodies)-1]
}

type harness struct {
	t        *testing.T
	p        *Player
	mpv      *fakeMPV
	jf       *fakeServer
	hub      <-chan events.Event
	settings *fakeSettings
}

type fakeSettings struct {
	mu     sync.Mutex
	level  bool
	night  bool
	size   string
	tracks TrackPrefs
}

func (f *fakeSettings) TrackPrefs(string) TrackPrefs {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tracks
}

func (f *fakeSettings) NightMode() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.night
}

func (f *fakeSettings) SetNightMode(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.night = on
	return nil
}

// fakeLoudness has measurements for some tracks and records what's asked for.
type fakeLoudness struct {
	mu       sync.Mutex
	lufs     map[loudness.Track]float64
	measure  []loudness.Track
	prefetch []string
}

func (f *fakeLoudness) Lookup(t loudness.Track) (float64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.lufs[t]
	return v, ok
}

func (f *fakeLoudness) Measure(t loudness.Track) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.measure = append(f.measure, t)
}

func (f *fakeLoudness) Prefetch(ids ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefetch = append(f.prefetch, ids...)
}

func (f *fakeSettings) LevelVolume() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.level
}

func (f *fakeSettings) SetLevelVolume(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.level = on
	return nil
}

func (f *fakeSettings) SubtitleSize() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.size
}

func (f *fakeSettings) SetSubtitleSize(size string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.size = size
	return nil
}

func newHarness(t *testing.T) *harness {
	jf := newFakeServer(t)
	m := newFakeMPV()
	hub := events.NewHub()
	sub, unsubscribe := hub.Subscribe()
	t.Cleanup(unsubscribe)
	p := New(Options{
		Client: func() (*jellyfin.Client, string, error) {
			return jellyfin.New(jf.URL, jellyfin.Device{ID: "dev1", Name: "test"}).WithToken("tok"), userID, nil
		},
		Hub:          hub,
		RuntimeDir:   t.TempDir(),
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		launch:       func(context.Context) (conn, error) { return m, nil },
		sinkChannels: func() int { return 2 },
	})
	h := &harness{t: t, p: p, mpv: m, jf: jf, hub: sub, settings: &fakeSettings{}}
	p.opts.Settings = h.settings
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return h
}

// waitState waits for the player to publish a state.
func (h *harness) waitState(want string) State {
	h.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.hub:
			if st, ok := ev.Data.(State); ok && ev.Type == "player" && st.State == want {
				return st
			}
		case <-timeout:
			h.t.Fatalf("player never became %q (now %q)", want, h.p.State().State)
		}
	}
}

func (h *harness) eventually(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// sync waits until the player loop has handled everything sent so far.
func (h *harness) sync() {
	done := make(chan struct{})
	h.p.post(func() { close(done) })
	<-done
}

func (h *harness) startPlaying() {
	h.t.Helper()
	if err := h.p.Play(episodeID, false); err != nil {
		h.t.Fatal(err)
	}
	h.waitState("loading")
	h.eventually("loadfile", func() bool { return h.mpv.find("loadfile") != nil })
	h.mpv.events <- mpv.Event{Event: "start-file", EntryID: 7}
	h.mpv.events <- mpv.Event{Event: "file-loaded"}
	h.waitState("playing")
	h.eventually("start report", func() bool { r, _ := h.jf.last(); return r == "start" })
}

func TestPlayResumesWithJellyfinTracksAndReports(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()

	load := h.mpv.find("loadfile")
	if !strings.HasPrefix(load[1].(string), h.jf.URL+"/Videos/"+episodeID+"/stream?") {
		t.Errorf("loaded %v", load[1])
	}
	opts := load[4].(string)
	for _, want := range []string{"start=451.000", "pause=no", "aid=2", "sid=no", "force-media-title=%11%The Honking"} {
		if !strings.Contains(opts, want) {
			t.Errorf("loadfile options %q lack %q", opts, want)
		}
	}
	_, body := h.jf.last()
	if body["PlayMethod"] != "DirectPlay" || body["PlaySessionId"] != "ps1" || body["AudioStreamIndex"] != 2.0 {
		t.Errorf("start report = %v", body)
	}

	// The overlay shows as a video starts: Back hides it, then stops.
	h.p.Key("back")
	h.sync()
	if st := h.p.State().State; st != "playing" {
		t.Fatalf("first Back changed state to %q", st)
	}
	h.p.Key("back")
	st := h.waitState("idle")
	if st.ItemID != episodeID {
		t.Errorf("idle state lost the item: %+v", st)
	}
	h.eventually("stopped report", func() bool { r, _ := h.jf.last(); return r == "stopped" })
	if h.mpv.find("stop") == nil {
		t.Error("mpv was not stopped")
	}
}

func TestPickedSubtitlesCarryToTheNextEpisode(t *testing.T) {
	h := newHarness(t)
	h.settings.tracks = TrackPrefs{AudioLanguage: "eng", SubtitleLanguage: "eng"}
	h.startPlaying()
	if opts := h.mpv.find("loadfile")[4].(string); !strings.Contains(opts, "aid=1") || !strings.Contains(opts, "sid=no") {
		t.Fatalf("first episode started with %q, want English audio and no subtitles", opts)
	}
	h.p.post(func() { h.p.setSub(track{Index: 3, Label: "English"}) })
	h.sync()

	if err := h.p.Play(nextID, false); err != nil {
		t.Fatal(err)
	}
	h.eventually("second loadfile", func() bool { return h.mpv.count("loadfile") == 2 })
	if opts := h.mpv.find("loadfile")[4].(string); !strings.Contains(opts, "sid=1") {
		t.Errorf("next episode started with %q, want the subtitles picked in the last one", opts)
	}

	// Another profile starts with its own choices.
	h.p.cmu.Lock()
	h.p.carried.userID = "someone-else"
	h.p.cmu.Unlock()
	if got := h.p.trackPrefs(userID, &jellyfin.Item{SeriesID: seriesID}); got.Subtitles {
		t.Error("subtitles carried over to a different profile")
	}
}

func TestOriginalAudioComesFirst(t *testing.T) {
	h := newHarness(t)
	h.settings.tracks = TrackPrefs{OriginalAudio: true, AudioLanguage: "eng", SubtitleLanguage: "eng"}
	h.p.opts.OriginalLanguage = func(ctx context.Context, jf *jellyfin.Client, user string, item *jellyfin.Item) string {
		if item.SeriesID != seriesID {
			t.Errorf("asked about %+v", item)
		}
		return "ja"
	}
	h.startPlaying()
	if opts := h.mpv.find("loadfile")[4].(string); !strings.Contains(opts, "aid=2") {
		t.Errorf("started with %q, want the Japanese original", opts)
	}
}

func TestSelectSkipsIntroThenPauses(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	h.eventually("segments", func() bool {
		var n int
		done := make(chan struct{})
		h.p.post(func() { n = len(h.p.s.segments); close(done) })
		<-done
		return n == 1
	})
	h.p.post(func() { h.p.s.pos = 10 })
	h.p.Key("select")
	h.sync()
	if seek := h.mpv.find("seek"); seek == nil || seek[1] != 60.0 {
		t.Fatalf("select during the intro seeked %v, want 60", seek)
	}
	h.p.Key("select")
	h.sync()
	if set := h.mpv.find("set_property"); set == nil || set[1] != "pause" || set[2] != true {
		t.Errorf("second select sent %v, want pause", set)
	}
}

func TestEndOfEpisodePlaysNextUnlessDismissed(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	h.eventually("next episode", func() bool {
		var ok bool
		done := make(chan struct{})
		h.p.post(func() { ok = h.p.s.next != nil; close(done) })
		<-done
		return ok
	})
	h.mpv.events <- mpv.Event{Event: "end-file", EntryID: 7, Reason: "eof"}
	st := h.waitState("loading")
	if st.ItemID != nextID {
		t.Errorf("autoplay loaded %q, want the next episode", st.ItemID)
	}
	h.eventually("stopped report", func() bool {
		h.jf.mu.Lock()
		defer h.jf.mu.Unlock()
		for _, r := range h.jf.reports {
			if r == "stopped" {
				return true
			}
		}
		return false
	})

	// Dismissing Up Next with Back means the show ends with this episode.
	h2 := newHarness(t)
	h2.startPlaying()
	h2.eventually("next episode", func() bool {
		var ok bool
		done := make(chan struct{})
		h2.p.post(func() { ok = h2.p.s.next != nil; close(done) })
		<-done
		return ok
	})
	h2.p.post(func() { h2.p.s.pos = 1340; h2.p.hideControls(); h2.p.updateUpNext() })
	h2.p.Key("back")
	h2.sync()
	h2.mpv.events <- mpv.Event{Event: "end-file", EntryID: 7, Reason: "eof"}
	h2.waitState("idle")
}

func TestAutoplayKeepsGoingWithoutKeyPresses(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	h.mpv.mu.Lock()
	h.mpv.nextEntry = 8
	h.mpv.mu.Unlock()
	entry := int64(7)
	for i := 0; i < 5; i++ {
		h.eventually("next episode", func() bool {
			var ok bool
			done := make(chan struct{})
			h.p.post(func() { ok = h.p.s.next != nil && h.p.s.loaded; close(done) })
			<-done
			return ok
		})
		h.mpv.events <- mpv.Event{Event: "end-file", EntryID: entry, Reason: "eof"}
		h.waitState("loading")
		entry++
		h.eventually("loadfile", func() bool {
			h.mpv.mu.Lock()
			defer h.mpv.mu.Unlock()
			return h.mpv.nextEntry > entry
		})
		h.mpv.events <- mpv.Event{Event: "start-file", EntryID: entry}
		h.mpv.events <- mpv.Event{Event: "file-loaded"}
		if st := h.waitState("playing"); st.ItemID != nextID {
			t.Fatalf("autoplay %d is %q", i+1, st.ItemID)
		}
	}
}

func TestIgnoresEndOfOtherFiles(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	h.mpv.events <- mpv.Event{Event: "end-file", EntryID: 6, Reason: "error"}
	h.sync()
	if st := h.p.State().State; st != "playing" {
		t.Errorf("an old file's end changed state to %q", st)
	}
}

func TestSeekPublishesThePosition(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	// The video started at 451s; mpv now reports 600.5s, a jump nobody announced.
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.hub:
			if st, ok := ev.Data.(State); ok && ev.Type == "player" && st.State == "playing" && st.Position == 600.5 {
				return
			}
		case <-timeout:
			t.Fatal("the new position was never published")
		}
	}
}

func TestRestartsVideoThatIsNotOnScreen(t *testing.T) {
	defer func(d time.Duration) { videoShownWait = d }(videoShownWait)
	videoShownWait = 0
	h := newHarness(t)
	h.mpv.mu.Lock()
	h.mpv.props = map[string]string{"vo-configured": "true", "display-names": "[]", "vid": "1"}
	h.mpv.mu.Unlock()
	h.startPlaying()
	h.eventually("video off", func() bool { c := h.mpv.find("set_property"); return c != nil && c[2] == "no" })
	h.mpv.mu.Lock()
	h.mpv.props["display-names"] = `["HDMI-A-1"]`
	h.mpv.mu.Unlock()
	h.eventually("video back", func() bool {
		c := h.mpv.find("set_property")
		v, ok := c[2].(json.RawMessage)
		return ok && string(v) == "1"
	})
	n := func() (n int) {
		h.mpv.mu.Lock()
		defer h.mpv.mu.Unlock()
		for _, c := range h.mpv.cmds {
			if c[0] == "set_property" && c[1] == "vid" {
				n++
			}
		}
		return n
	}
	before := n()
	time.Sleep(600 * time.Millisecond)
	if after := n(); after != before {
		t.Errorf("kept restarting video once it was on screen: %d then %d", before, after)
	}
}

func TestPlayAgainWaitsForTheStopReport(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()
	h.jf.mu.Lock()
	h.jf.stopDelay = 300 * time.Millisecond
	h.jf.mu.Unlock()

	h.p.Stop()
	if err := h.p.Play(episodeID, false); err != nil {
		t.Fatal(err)
	}
	h.eventually("second item fetch", func() bool {
		h.jf.mu.Lock()
		defer h.jf.mu.Unlock()
		return len(h.jf.itemFetches) == 2
	})
	h.jf.mu.Lock()
	seen := h.jf.itemFetches[1]
	h.jf.mu.Unlock()
	if len(seen) == 0 || seen[len(seen)-1] != "stopped" {
		t.Errorf("resume point fetched before the stop report landed; reports so far: %v", seen)
	}
}

func TestTellsTheShellOnceTheResumePointIsSaved(t *testing.T) {
	h := newHarness(t)
	h.jf.mu.Lock()
	h.jf.stopDelay = 300 * time.Millisecond
	h.jf.mu.Unlock()
	h.startPlaying()
	h.p.Key("home")
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.hub:
			if ev.Type != "progress" {
				continue
			}
			if r, _ := h.jf.last(); r != "stopped" {
				t.Fatalf("progress event before Jellyfin had the stop report (last report %q)", r)
			}
			return
		case <-deadline:
			t.Fatal("no progress event after stopping")
		}
	}
}

func TestMeasuredLoudnessSetsAFixedGain(t *testing.T) {
	h := newHarness(t)
	jpn := loudness.Track{Item: episodeID, Source: "src1", Audio: 2}
	ld := &fakeLoudness{lufs: map[loudness.Track]float64{jpn: -26}}
	h.p.opts.Loudness = ld
	h.settings.SetLevelVolume(true)
	h.startPlaying()
	// The 5.1 track is mixed to stereo before the gain (+6 dB to reach -20 LUFS) and the limiter.
	opts := h.mpv.find("loadfile")[4].(string)
	for _, want := range []string{"format=channels=stereo,@picouch:lavfi=[volume=volume=6.00dB", "alimiter"} {
		if !strings.Contains(opts, want) {
			t.Errorf("loadfile options %q lack %q", opts, want)
		}
	}
	if strings.Contains(opts, "acompressor") {
		t.Errorf("night mode is off but got %q", opts)
	}
	h.eventually("next episode prefetch", func() bool {
		ld.mu.Lock()
		defer ld.mu.Unlock()
		return len(ld.prefetch) == 1 && ld.prefetch[0] == nextID
	})

	h.settings.SetNightMode(true)
	h.p.ApplySettings()
	h.sync()
	if set := h.mpv.findProp("af"); set == nil || !strings.Contains(set[2].(string), "acompressor") {
		t.Errorf("night mode sent %v", set)
	}

	h.settings.SetLevelVolume(false)
	h.settings.SetNightMode(false)
	h.p.ApplySettings()
	h.sync()
	if set := h.mpv.findProp("af"); set == nil || set[2] != "format=channels=stereo" {
		t.Errorf("turning both off sent %v", set)
	}
}

func TestLoudnessMeasuredDuringPlaybackEasesIn(t *testing.T) {
	h := newHarness(t)
	ld := &fakeLoudness{}
	h.p.opts.Loudness = ld
	h.settings.SetLevelVolume(true)
	h.startPlaying()
	jpn := loudness.Track{Item: episodeID, Source: "src1", Audio: 2}
	ld.mu.Lock()
	asked := ld.measure
	ld.mu.Unlock()
	if len(asked) != 1 || asked[0] != jpn {
		t.Fatalf("asked to measure %v", asked)
	}
	if opts := h.mpv.find("loadfile")[4].(string); !strings.Contains(opts, "volume=volume=0.00dB") {
		t.Errorf("unmeasured track should start at 0 dB: %q", opts)
	}
	h.p.LoudnessMeasured(loudness.Track{Item: "other", Source: "src1", Audio: 2}, -30)
	h.p.LoudnessMeasured(jpn, -14)
	h.eventually("gain eased to -6 dB", func() bool {
		c := h.mpv.find("af-command")
		return c != nil && c[3] == "-6.00dB"
	})
	if steps := h.mpv.count("af-command"); steps < 10 {
		t.Errorf("gain changed in %d steps, want a ramp", steps)
	}
}

// keys presses remote keys and waits for the player to handle them.
func (h *harness) keys(keys ...string) {
	for _, k := range keys {
		h.p.Key(k)
	}
	h.sync()
}

// view returns what the OSD would show now.
func (h *harness) view() view {
	var v view
	done := make(chan struct{})
	h.p.post(func() { v = h.p.view(); close(done) })
	<-done
	return v
}

func labels(items []item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.label)
	}
	return out
}

func TestControlRowOpensPanels(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()

	// Down shows the control row; ◀▶ move along it instead of scrubbing.
	h.keys("down", "right", "left")
	v := h.view()
	if want := []string{"Subtitles", "Audio", "Speed", "Info"}; strings.Join(v.Controls[:4], ",") != strings.Join(want, ",") || v.Control != 0 {
		t.Fatalf("controls %v, focus %d", v.Controls, v.Control)
	}
	if v.Scrub != nil || h.mpv.find("seek") != nil {
		t.Error("moving along the row scrubbed")
	}

	h.keys("select")
	v = h.view()
	if v.Panel == nil || v.Panel.Title != "Subtitles" || v.Panel.Row != 0 {
		t.Fatalf("panel = %+v", v.Panel)
	}
	if got := strings.Join(labels(v.Panel.Items), ","); got != "Off,eng,Size,Timing" {
		t.Errorf("subtitle items %s", got)
	}
	if v.ShowBar || v.Control >= 0 {
		t.Error("the bar stays up behind the panel")
	}

	// Picking a track closes the panels and switches to it.
	h.keys("down", "select")
	if set := h.mpv.findProp("sid"); set == nil || set[2] != 1 {
		t.Errorf("sid = %v", set)
	}
	if v := h.view(); v.Panel != nil || v.ShowBar {
		t.Error("the panel stayed open after picking a track")
	}

	// The row remembers its place: Speed is two to the right of Subtitles.
	h.keys("down", "right", "right", "select")
	if v := h.view(); v.Panel == nil || v.Panel.Title != "Speed" || v.Panel.Items[v.Panel.Row].label != "Normal" {
		t.Fatalf("speed panel = %+v", v.Panel)
	}
	h.keys("down", "select", "down")
	if set := h.mpv.findProp("speed"); set == nil || set[2] != 1.25 {
		t.Errorf("speed = %v", set)
	}
	if v := h.view(); v.Controls[2] != "Speed 1.25×" {
		t.Errorf("row shows %q", v.Controls[2])
	}
	// Each file starts at normal speed, whatever the last one played at.
	if opts := h.mpv.find("loadfile")[4].(string); !strings.Contains(opts, "speed=1,") {
		t.Errorf("loadfile options %q don't reset the speed", opts)
	}
}

func TestPanelSettingsAndSync(t *testing.T) {
	h := newHarness(t)
	h.startPlaying()

	// Subtitles › Size › Large is saved for the device and applied at once.
	h.keys("down", "select", "down", "down", "right")
	v := h.view()
	if v.Panel.Title != "Size" || v.Panel.Path != "Subtitles" || v.Panel.Items[v.Panel.Row].label != "Normal" {
		t.Fatalf("size panel = %+v", v.Panel)
	}
	h.keys("down", "select")
	if h.settings.SubtitleSize() != "large" {
		t.Errorf("size saved as %q", h.settings.SubtitleSize())
	}
	if set := h.mpv.findProp("sub-scale"); set == nil || set[2] != 1.25 {
		t.Errorf("sub-scale = %v", set)
	}
	v = h.view()
	if v.Panel.Title != "Subtitles" || v.Panel.Items[v.Panel.Row].value != "Large" {
		t.Fatalf("back in %+v", v.Panel)
	}

	// Timing moves by tenths with ◀▶ and OK resets it.
	h.keys("down", "right", "right", "right", "left")
	if set := h.mpv.findProp("sub-delay"); set == nil || set[2] != 0.2 {
		t.Errorf("sub-delay = %v", set)
	}
	if v := h.view(); v.Panel.Items[v.Panel.Row].value != "+0.2 s" || v.Panel.Hint == "" {
		t.Errorf("timing row %+v", v.Panel.Items[v.Panel.Row])
	}
	h.keys("select")
	if set := h.mpv.findProp("sub-delay"); set[2] != 0.0 {
		t.Errorf("OK didn't reset the delay: %v", set)
	}

	// Back leaves the panel for the row; Audio has the volume levelling switch.
	h.keys("back", "right", "select")
	v = h.view()
	if got := strings.Join(labels(v.Panel.Items), ","); v.Panel.Title != "Audio" || !strings.Contains(got, "Even out volume,Night mode,Audio sync") {
		t.Fatalf("audio panel %s: %s", v.Panel.Title, got)
	}
	// Focus starts on the track in use (Japanese, the second).
	h.keys("down", "select")
	if !h.settings.LevelVolume() {
		t.Error("the switch didn't turn levelling on")
	}
	if set := h.mpv.findProp("af"); set == nil || !strings.Contains(set[2].(string), "volume=volume=") {
		t.Errorf("af = %v", set)
	}
	if v := h.view(); v.Panel == nil {
		t.Error("a switch shouldn't close the panel")
	}
}

func TestInfoPanelShowsWhatMPVPlays(t *testing.T) {
	h := newHarness(t)
	h.mpv.props = map[string]string{
		"video-params":     `{"w":1920,"h":1080,"pixelformat":"yuv420p10"}`,
		"video-format":     `"hevc"`,
		"container-fps":    `23.976`,
		"hwdec-current":    `"drm-copy"`,
		"audio-codec-name": `"aac"`,
		"audio-params":     `{"channel-count":6,"samplerate":48000}`,
		"frame-drop-count": `2`,
	}
	h.startPlaying()
	h.keys("down", "right", "right", "right", "select")
	v := h.view()
	var got []string
	for _, it := range v.Panel.Items {
		got = append(got, it.label+": "+it.value)
	}
	want := []string{
		"Video: 1920×1080 · HEVC · 10-bit · 23.976 fps",
		"Decoding: Hardware (drm-copy)",
		"Audio: AAC · 5.1 · 48 kHz",
		"Playback: Direct play",
		"Dropped frames: 2",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("info:\n%s", strings.Join(got, "\n"))
	}
	if v.Panel.Row != -1 {
		t.Error("info rows shouldn't take focus")
	}
}

func TestUpNextButtons(t *testing.T) {
	cardUp := func(t *testing.T) *harness {
		h := newHarness(t)
		h.mpv.props = map[string]string{"time-pos": "1340"}
		h.startPlaying()
		h.eventually("Up Next card", func() bool { return h.view().UpNext != nil })
		h.p.post(h.p.hideControls) // the bar shows for a moment when a file starts
		return h
	}

	// Play now has focus; ◀ moves to Watch credits and OK there dismisses the card.
	h := cardUp(t)
	if f := h.view().UpNext.Focus; f != upNextPlay {
		t.Errorf("focus %d, want Play now", f)
	}
	h.keys("left")
	if f := h.view().UpNext.Focus; f != upNextCredits {
		t.Errorf("focus %d after ◀, want Watch credits", f)
	}
	h.keys("select")
	if v := h.view(); v.UpNext != nil || h.p.State().State != "playing" {
		t.Error("Watch credits didn't dismiss the card")
	}

	// With the controls up, OK belongs to them, so the card shows no focus.
	h = cardUp(t)
	h.keys("up")
	if f := h.view().UpNext.Focus; f != -1 {
		t.Errorf("card focused (%d) while the bar has focus", f)
	}
	h.keys("select")
	if set := h.mpv.findProp("pause"); set == nil || h.p.State().State != "playing" {
		t.Error("OK on the bar should pause, not play the next episode")
	}
	h.keys("back", "right", "select")
	if st := h.waitState("loading"); st.ItemID != nextID {
		t.Errorf("Play now loaded %q", st.ItemID)
	}
}

// loadedURLs lists the URLs given to loadfile, in order.
func (f *fakeMPV) loadedURLs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.cmds {
		if c[0] == "loadfile" {
			out = append(out, c[1].(string))
		}
	}
	return out
}

func (h *harness) tuneIn(channel string) {
	h.t.Helper()
	if err := h.p.Play(channel, false); err != nil {
		h.t.Fatal(err)
	}
	h.eventually("loadfile", func() bool { return h.mpv.find("loadfile") != nil })
	h.mpv.events <- mpv.Event{Event: "start-file", EntryID: 7}
	h.mpv.events <- mpv.Event{Event: "file-loaded"}
	h.waitState("playing")
}

func TestLiveChannelPlaysItsOwnStreamAndChangesChannel(t *testing.T) {
	h := newHarness(t)
	h.tuneIn(chanA)

	load := h.mpv.find("loadfile")
	if load[1] != "https://tv.example/"+chanA+".m3u8" || !strings.Contains(load[4].(string), "start=none") {
		t.Fatalf("loadfile = %v", load)
	}
	st := h.p.State()
	if st.Channel != "CBC News" || st.Title != "The National" || st.Type != "TvChannel" {
		t.Fatalf("state = %+v", st)
	}
	h.eventually("start report", func() bool { r, _ := h.jf.last(); return r == "start" })
	if _, body := h.jf.last(); body["CanSeek"] != false {
		t.Fatalf("a live channel reported CanSeek: %v", body)
	}

	// Up is the next channel by number (2 → 5), Down wraps around (2 → 12).
	h.p.Key("up")
	h.eventually("channel up", func() bool { return len(h.mpv.loadedURLs()) == 2 })
	h.p.Key("down")
	h.eventually("channel down", func() bool { return len(h.mpv.loadedURLs()) == 3 })
	h.p.Key("down")
	h.eventually("channel down again", func() bool { return len(h.mpv.loadedURLs()) == 4 })
	urls := h.mpv.loadedURLs()
	want := []string{chanA, chanB, chanA, chanC}
	for i, id := range want {
		if !strings.Contains(urls[i], id) {
			t.Fatalf("channels tuned = %v, want %v", urls, want)
		}
	}
}

func TestChannelThatWontPlayIsSkippedWhileChangingChannel(t *testing.T) {
	h := newHarness(t)
	h.mpv.nextEntry = 7
	h.tuneIn(chanA)
	h.p.Key("up")
	h.eventually("channel up", func() bool { return len(h.mpv.loadedURLs()) == 2 })
	h.sync()
	h.mpv.events <- mpv.Event{Event: "end-file", EntryID: 8, Reason: "error"}
	h.eventually("skipped to the next channel", func() bool { return len(h.mpv.loadedURLs()) == 3 })
	if u := h.mpv.loadedURLs()[2]; !strings.Contains(u, chanC) {
		t.Fatalf("after %s failed, tuned %s", chanB, u)
	}
}

func TestUpNextOnlyCutsKnownCredits(t *testing.T) {
	// Without credits data the card shows near the end but the episode plays out,
	// so a scene in the last seconds isn't skipped.
	s := &session{dur: 1400}
	if at := s.upNextAt(); at != 1370 {
		t.Errorf("card at %v, want 1370", at)
	}
	s.upNextFrom = 1370
	if d := s.upNextDeadline(); d != 1400 {
		t.Errorf("next episode at %v without credits data, want the end (1400)", d)
	}

	// Over known credits the countdown cuts them short.
	s.segments = []jellyfin.Segment{{Type: "Outro", StartTicks: 1300 * 1e7, EndTicks: 1400 * 1e7}}
	s.upNextFrom = s.upNextAt()
	if d := s.upNextDeadline(); d != 1300+upNextCountdown {
		t.Errorf("next episode at %v over credits, want %v", d, 1300+upNextCountdown)
	}
}
