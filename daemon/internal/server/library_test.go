package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/itsjaspermilan/picouch/daemon/internal/config"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

const (
	seriesID  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	episodeID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestEpisodeCardsFallBackToSeriesArtwork(t *testing.T) {
	c := toCard(jellyfin.Item{
		ID: episodeID, Type: "Episode", SeriesID: seriesID,
		SeriesPrimaryImageTag: "sp", ParentBackdropItemID: seriesID, ParentBackdropImageTags: []string{"sb"},
		ParentLogoItemID: seriesID, ParentLogoImageTag: "sl",
		UserData: &jellyfin.UserData{PlaybackPositionTicks: 600 * ticksPerSecond, PlayedPercentage: 25},
	})
	want := images{
		Poster:   "/api/images/" + seriesID + "/Primary?tag=sp",
		Thumb:    "/api/images/" + seriesID + "/Backdrop?tag=sb",
		Backdrop: "/api/images/" + seriesID + "/Backdrop?tag=sb",
		Logo:     "/api/images/" + seriesID + "/Logo?tag=sl",
	}
	if c.Images != want {
		t.Fatalf("images = %+v, want %+v", c.Images, want)
	}
	if c.Position != 600 || c.Progress != 0.25 {
		t.Fatalf("progress = %v at %ds", c.Progress, c.Position)
	}
}

func signedInAPI(t *testing.T, jf *httptest.Server) *testAPI {
	api := newTestAPI(t)
	_ = api.store.Update(func(st *config.State) error {
		st.Server = &config.Server{ID: "srv1", Name: "mediaserver", URL: jf.URL}
		st.Profiles = map[string]*config.Profile{jasperID: {UserID: jasperID, Name: "Jasper", Token: "tok-qc"}}
		st.ActiveProfile = jasperID
		return nil
	})
	return api
}

func TestHomeRows(t *testing.T) {
	var approved atomic.Bool
	jf := fakeJellyfin(t, &approved)
	api := signedInAPI(t, jf)

	var rows []homeRow
	if code := api.call("GET", "/api/home", "", &rows); code != 200 {
		t.Fatalf("home: %d", code)
	}
	var titles []string
	for _, r := range rows {
		titles = append(titles, r.Title)
	}
	if got := strings.Join(titles, "|"); got != "Continue Watching|Recently Added Movies" {
		t.Fatalf("rows = %s", got)
	}
	if len(rows[0].Items) != 1 || rows[0].Items[0].Name != "Pilot" {
		t.Fatalf("continue watching = %+v", rows[0].Items)
	}
}

func TestImageProxy(t *testing.T) {
	var approved atomic.Bool
	jf := fakeJellyfin(t, &approved)
	api := signedInAPI(t, jf)

	for path, want := range map[string]int{
		"/api/images/" + episodeID + "/Primary?w=300&tag=t1": 200,
		"/api/images/" + episodeID + "/Evil":                 404,
		"/api/images/..%2fSystem/Primary":                    404,
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:5555"
		rec := httptest.NewRecorder()
		api.h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
			continue
		}
		if want == 200 {
			if got := rec.Body.String(); got != "maxWidth=300&format=Webp&tag=t1" {
				t.Errorf("upstream query = %q", got)
			}
			if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
				t.Errorf("tagged image not cached: %q", rec.Header().Get("Cache-Control"))
			}
		}
	}
}

// libraryRoutes adds the library endpoints used above to the fake Jellyfin.
func libraryRoutes(mux *http.ServeMux) {
	write := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
	}
	mux.HandleFunc("GET /UserViews", write(`{"Items":[{"Id":"m1","Name":"Movies","CollectionType":"movies"},{"Id":"mu","Name":"Music","CollectionType":"music"}]}`))
	mux.HandleFunc("GET /UserItems/Resume", write(`{"Items":[{"Id":"`+episodeID+`","Name":"Pilot","Type":"Episode"}]}`))
	mux.HandleFunc("GET /Shows/NextUp", write(`{"Items":[]}`))
	mux.HandleFunc("GET /Items/Latest", write(`[{"Id":"c1","Name":"Clayface","Type":"Movie"}]`))
	mux.HandleFunc("GET /LiveTv/Channels", write(`{"Items":[
		{"Id":"ch2","Name":"CBC News","ChannelNumber":"2","ImageTags":{"Primary":"t2"},"UserData":{"IsFavorite":true},
		 "CurrentProgram":{"Id":"p0","Name":"The National","StartDate":"2026-12-22T23:00:00Z","EndDate":"2026-12-23T00:00:00Z"}},
		{"Id":"ch5","Name":"Pluto Comedy","ChannelNumber":"5"}]}`))
	mux.HandleFunc("GET /LiveTv/Programs", write(`{"Items":[
		{"Id":"p1","Name":"The National","ChannelId":"ch2","StartDate":"2026-12-22T23:00:00.0000000Z","EndDate":"2026-12-23T00:00:00.0000000Z"},
		{"Id":"p2","Name":"Standup","EpisodeTitle":"Standup","ChannelId":"ch5","StartDate":"2026-12-22T23:30:00Z","EndDate":"2026-12-23T00:30:00Z"},
		{"Id":"p3","Name":"Broken","ChannelId":"ch5","StartDate":"2026-12-23T01:00:00Z","EndDate":"2026-12-23T01:00:00Z"}]}`))
	mux.HandleFunc("GET /Items/{id}/Images/{kind}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "image/webp")
		_, _ = w.Write([]byte("maxWidth=" + q.Get("maxWidth") + "&format=" + q.Get("format") + "&tag=" + q.Get("tag")))
	})
}

func TestFavouritingASongUpdatesTheMusicQueue(t *testing.T) {
	var got string
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer jf.Close()
	api := signedInAPI(t, jf)
	fm := &fakeMusic{}
	api.srv.Music = fm

	if code := api.call("PUT", "/api/items/"+episodeID+"/favorite", `{"favorite":true}`, nil); code/100 != 2 {
		t.Fatalf("favourite: %d", code)
	}
	if got != "POST /UserFavoriteItems/"+episodeID || len(fm.cmds) != 1 || fm.cmds[0] != "favorite "+episodeID+" true" {
		t.Errorf("Jellyfin got %q, music got %v", got, fm.cmds)
	}
}

func TestLyrics(t *testing.T) {
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Audio/" + seriesID + "/Lyrics":
			_, _ = w.Write([]byte(`{"Metadata":{},"Lyrics":[{"Text":"","Start":0},{"Text":"Take off my disguise","Start":115500000}]}`))
		case "/Audio/" + episodeID + "/Lyrics":
			_, _ = w.Write([]byte(`{"Metadata":{},"Lyrics":[{"Text":"Line one"},{"Text":"Line two"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer jf.Close()
	api := signedInAPI(t, jf)

	type lyrics struct {
		Synced bool        `json:"synced"`
		Lines  []lyricLine `json:"lines"`
	}
	var got lyrics
	if code := api.call("GET", "/api/music/lyrics/"+seriesID, "", &got); code != 200 {
		t.Fatalf("synced: %d", code)
	}
	if !got.Synced || len(got.Lines) != 2 || *got.Lines[0].At != 0 || *got.Lines[1].At != 11.55 {
		t.Errorf("synced = %+v", got)
	}
	got = lyrics{}
	if code := api.call("GET", "/api/music/lyrics/"+episodeID, "", &got); code != 200 {
		t.Fatalf("plain: %d", code)
	}
	if got.Synced || len(got.Lines) != 2 || got.Lines[1].Text != "Line two" || got.Lines[1].At != nil {
		t.Errorf("plain = %+v", got)
	}
	got = lyrics{Synced: true}
	if code := api.call("GET", "/api/music/lyrics/cccccccccccccccccccccccccccccccc", "", &got); code != 200 {
		t.Fatalf("none: %d", code)
	}
	if got.Synced || len(got.Lines) != 0 {
		t.Errorf("none = %+v", got)
	}
}
