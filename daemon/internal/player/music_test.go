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
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/mpv"
)

const albumID = "a1b2c3d4e5f60718293a4b5c6d7e8f90"

var songIDs = []string{"11111111111111111111111111111111", "22222222222222222222222222222222", "33333333333333333333333333333333"}

type musicHarness struct {
	*harness
	m   *Music
	sub <-chan events.Event
}

func newMusicHarness(t *testing.T) *musicHarness {
	jf := &fakeServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /Items/{id}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"Id":%q,"Name":"Head Rush","Type":"MusicAlbum"}`, r.PathValue("id"))
	})
	mux.HandleFunc("GET /Items", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("parentId") != albumID || q.Get("includeItemTypes") != "Audio" || !strings.HasPrefix(q.Get("sortBy"), "ParentIndexNumber,IndexNumber") {
			t.Errorf("track query %v", q)
		}
		var items []string
		for i, id := range songIDs {
			items = append(items, fmt.Sprintf(`{"Id":%q,"Name":"Song %d","Type":"Audio","Album":"Head Rush","AlbumId":%q,
				"AlbumPrimaryImageTag":"tag1","Artists":["Channel Tres"],"RunTimeTicks":2000000000,"NormalizationGain":-6.5}`, id, i+1, albumID))
		}
		fmt.Fprintf(w, `{"Items":[%s],"TotalRecordCount":3}`, strings.Join(items, ","))
	})
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			jf.mu.Lock()
			jf.reports = append(jf.reports, name)
			jf.bodies = append(jf.bodies, body)
			jf.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("POST /Sessions/Playing", record("start"))
	mux.HandleFunc("POST /Sessions/Playing/Progress", record("progress"))
	mux.HandleFunc("POST /Sessions/Playing/Stopped", record("stopped"))
	jf.Server = httptest.NewServer(mux)
	t.Cleanup(jf.Close)

	fake := newFakeMPV()
	fake.nextEntry = 1
	hub := events.NewHub()
	sub, unsubscribe := hub.Subscribe()
	t.Cleanup(unsubscribe)
	settings := &fakeSettings{level: true}
	m := NewMusic(MusicOptions{
		Client: func() (*jellyfin.Client, string, error) {
			return jellyfin.New(jf.URL, jellyfin.Device{ID: "dev1", Name: "test"}).WithToken("tok"), userID, nil
		},
		Hub:      hub,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: settings,
		launch:   func(context.Context) (conn, error) { return fake, nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return &musicHarness{harness: &harness{t: t, mpv: fake, jf: jf, settings: settings}, m: m, sub: sub}
}

func (h *musicHarness) sync() {
	done := make(chan struct{})
	h.m.post(func() { close(done) })
	<-done
}

func (h *musicHarness) waitMusic(what string, ok func(MusicState) bool) MusicState {
	h.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.sub:
			if st, isMusic := ev.Data.(MusicState); isMusic && ev.Type == "music" && ok(st) {
				return st
			}
		case <-timeout:
			h.t.Fatalf("music never became %s (now %+v)", what, h.m.State())
		}
	}
}

func (h *musicHarness) reports() []string {
	h.jf.mu.Lock()
	defer h.jf.mu.Unlock()
	return append([]string(nil), h.jf.reports...)
}

func TestMusicPlaysAnAlbumGaplesslyAndReportsEachSong(t *testing.T) {
	h := newMusicHarness(t)
	if err := h.m.Play(MusicRequest{ID: albumID, StartID: songIDs[1]}); err != nil {
		t.Fatal(err)
	}
	st := h.waitMusic("loading", func(s MusicState) bool { return s.State == "loading" })
	if st.ItemID != songIDs[1] || st.Index != 1 || st.Count != 3 || st.Artist != "Channel Tres" ||
		st.Image != "/api/images/"+albumID+"/Primary?tag=tag1" {
		t.Errorf("loading state = %+v", st)
	}
	// The whole album is queued in mpv, so songs follow each other without a gap.
	var loads int
	h.mpv.mu.Lock()
	cmds := append([][]any(nil), h.mpv.cmds...)
	h.mpv.mu.Unlock()
	for _, c := range cmds {
		if c[0] == "loadfile" {
			if !strings.Contains(c[1].(string), "/Audio/"+songIDs[loads]+"/stream?") || c[2] != "append" {
				t.Errorf("loadfile %v", c)
			}
			loads++
		}
	}
	if play := h.mpv.find("playlist-play-index"); loads != 3 || play == nil || play[1] != 1 {
		t.Fatalf("loaded %d songs, then %v", loads, play)
	}

	h.mpv.events <- mpv.Event{Event: "start-file", EntryID: 2}
	h.mpv.events <- mpv.Event{Event: "file-loaded"}
	h.waitMusic("playing", func(s MusicState) bool { return s.State == "playing" })
	if gain := h.mpv.findProp("volume-gain"); gain == nil || gain[2] != -6.5 {
		t.Errorf("volume levelling: %v", gain)
	}

	// The song ends and the next one starts: Jellyfin hears the first finished.
	h.mpv.events <- mpv.Event{Event: "end-file", EntryID: 2, Reason: "eof"}
	h.mpv.events <- mpv.Event{Event: "start-file", EntryID: 3}
	st = h.waitMusic("the next song", func(s MusicState) bool { return s.ItemID == songIDs[2] })
	if st.State != "playing" || st.Index != 2 {
		t.Errorf("after the first song: %+v", st)
	}
	h.mpv.events <- mpv.Event{Event: "file-loaded"}
	h.eventually("reports", func() bool { return len(h.reports()) == 3 })
	if r := h.reports(); r[0] != "start" || r[1] != "stopped" || r[2] != "start" {
		t.Errorf("reports %v", r)
	}
	h.jf.mu.Lock()
	b := h.jf.bodies[1]
	h.jf.mu.Unlock()
	if b["ItemId"] != songIDs[1] || b["PositionTicks"] != 2e9 {
		t.Errorf("stop report %v", b)
	}

	// Previous early in a song goes back a song.
	h.m.Key("previous")
	h.sync()
	if c := h.mpv.find("playlist-play-index"); c[1] != 1 {
		t.Errorf("previous: %v", c)
	}

	// The last song ends: music stops.
	h.mpv.events <- mpv.Event{Event: "end-file", EntryID: 3, Reason: "eof"}
	h.waitMusic("idle", func(s MusicState) bool { return s.State == "idle" })
	h.eventually("final stop report", func() bool { r := h.reports(); return r[len(r)-1] == "stopped" })
}

func TestMusicPreviousRestartsASongUnderway(t *testing.T) {
	h := newMusicHarness(t)
	if err := h.m.Play(MusicRequest{ID: albumID, StartID: songIDs[1]}); err != nil {
		t.Fatal(err)
	}
	h.waitMusic("loading", func(s MusicState) bool { return s.State == "loading" })
	h.mpv.events <- mpv.Event{Event: "start-file", EntryID: 2}
	h.mpv.events <- mpv.Event{Event: "file-loaded"}
	h.waitMusic("playing", func(s MusicState) bool { return s.State == "playing" })
	h.m.Seek(42)
	h.m.Key("previous")
	h.sync()
	if c := h.mpv.find("seek"); c == nil || c[1] != 0.0 {
		t.Errorf("previous after 42s: %v", c)
	}
	if c := h.mpv.find("playlist-play-index"); c[1] != 1 {
		t.Errorf("previous changed song: %v", c)
	}
}

func TestMusicPlaysFavouriteSongs(t *testing.T) {
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/Items" || q.Get("filters") != "IsFavorite" || q.Get("includeItemTypes") != "Audio" || q.Get("parentId") != "" {
			t.Errorf("favourites query %s %v", r.URL.Path, q)
		}
		var items []string
		for _, id := range songIDs {
			items = append(items, fmt.Sprintf(`{"Id":%q,"Name":"Song","Type":"Audio"}`, id))
		}
		fmt.Fprintf(w, `{"Items":[%s],"TotalRecordCount":3}`, strings.Join(items, ","))
	}))
	defer jf.Close()
	c := jellyfin.New(jf.URL, jellyfin.Device{ID: "dev1", Name: "test"}).WithToken("tok")

	tracks, start, err := resolveMusic(context.Background(), c, userID, MusicRequest{Favorites: true, StartID: songIDs[2]})
	if err != nil || len(tracks) != 3 || start != 2 {
		t.Fatalf("from a favourite: %d tracks, start %d, %v", len(tracks), start, err)
	}
	tracks, start, err = resolveMusic(context.Background(), c, userID, MusicRequest{Favorites: true, Shuffle: true})
	if err != nil || len(tracks) != 3 || start != 0 {
		t.Fatalf("shuffled: %d tracks, start %d, %v", len(tracks), start, err)
	}
}

func TestMusicMarksFavouritesInTheQueue(t *testing.T) {
	h := newMusicHarness(t)
	if err := h.m.Play(MusicRequest{ID: albumID, StartID: songIDs[1]}); err != nil {
		t.Fatal(err)
	}
	h.waitMusic("loading", func(s MusicState) bool { return s.State == "loading" })
	h.m.MarkFavorite(songIDs[1], true)
	if st := h.waitMusic("a favourite", func(s MusicState) bool { return s.Favorite }); st.ItemID != songIDs[1] || st.State != "loading" {
		t.Errorf("after favouriting: %+v", st)
	}
	h.m.MarkFavorite(songIDs[2], true)
	h.sync()
	if q := h.m.Queue(); q[0].Favorite || !q[1].Favorite || !q[2].Favorite {
		t.Errorf("queue favourites: %v %v %v", q[0].Favorite, q[1].Favorite, q[2].Favorite)
	}
}
