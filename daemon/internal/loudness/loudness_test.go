package loudness

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

func TestParseLogReadsTheSummary(t *testing.T) {
	log := []byte(`[  8.300][d][ffmpeg] Parsed_ebur128_0: t: 1325.9  TARGET:-23 LUFS    M: -40.1 S: -33.0     I: -16.7 LUFS
[  8.357][v][ffmpeg] Parsed_ebur128_0: Summary:
[  8.357][v][ffmpeg]   Integrated loudness:
[  8.357][v][ffmpeg]     I:         -16.8 LUFS
[  8.357][v][ffmpeg]     Threshold: -27.2 LUFS
`)
	if v, err := parseLog(log); err != nil || v != -16.8 {
		t.Errorf("parseLog = %v, %v", v, err)
	}
	if _, err := parseLog([]byte("  Integrated loudness:\n    I:         -70.0 LUFS\n")); err == nil {
		t.Error("silence should not count as a measurement")
	}
	if _, err := parseLog([]byte("[cplayer] error")); err == nil {
		t.Error("no summary should be an error")
	}
}

func TestGainIsBounded(t *testing.T) {
	for lufs, want := range map[float64]float64{-26: 6, -14: -6, -45: MaxBoost, 0: MaxCut} {
		if got := Gain(lufs); got != want {
			t.Errorf("Gain(%v) = %v, want %v", lufs, got, want)
		}
	}
}

// fakeJellyfin lists items with one media source each.
func fakeJellyfin(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /Items", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fields") != "MediaSources" {
			t.Errorf("items asked without media sources: %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"Items":[
			{"Id":"a","MediaSources":[{"Id":"a","DefaultAudioStreamIndex":1}]},
			{"Id":"b","MediaSources":[{"Id":"b","MediaStreams":[{"Index":0,"Type":"Video"},{"Index":3,"Type":"Audio"}]}]},
			{"Id":"c","MediaSources":[{"Id":"c","MediaStreams":[{"Index":0,"Type":"Video"}]}]}]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

type recorder struct {
	mu   sync.Mutex
	done []string // item/audio in measuring order
	fail map[string]bool
	got  chan Track
}

func newMeter(t *testing.T, srv *httptest.Server, cache string, rec *recorder) *Meter {
	jf := jellyfin.New(srv.URL, jellyfin.Device{ID: "dev"}).WithToken("tok")
	return New(Options{
		Client:    func() (*jellyfin.Client, string, error) { return jf, "u", nil },
		CachePath: cache,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Measured:  func(tr Track, lufs float64) { rec.got <- tr },
		every:     time.Hour,
		measure: func(ctx context.Context, raw string) (float64, error) {
			u, _ := url.Parse(raw)
			id := filepath.Base(filepath.Dir(u.Path))
			key := id + "/" + u.Query().Get("audioStreamIndex")
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rec.done = append(rec.done, key)
			if rec.fail[id] {
				return 0, errors.New("server said no")
			}
			return -23, nil
		},
	})
}

func run(t *testing.T, m *Meter) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func wait(t *testing.T, rec *recorder, n int) {
	t.Helper()
	for range n {
		select {
		case <-rec.got:
		case <-time.After(3 * time.Second):
			t.Fatalf("measured only %v", rec.done)
		}
	}
}

func TestMeterMeasuresPlayingFirstAndRemembers(t *testing.T) {
	srv := fakeJellyfin(t)
	cache := filepath.Join(t.TempDir(), "loudness.json")
	rec := &recorder{got: make(chan Track, 10)}
	m := newMeter(t, srv, cache, rec)
	playing := Track{Item: "p", Source: "p", Audio: 2}
	m.Prefetch("a", "b", "c")
	m.Measure(playing)
	run(t, m)
	wait(t, rec, 3)
	rec.mu.Lock()
	order := rec.done
	rec.mu.Unlock()
	if want := []string{"p/2", "a/1", "b/3"}; len(order) != 3 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] {
		t.Errorf("measured %v, want %v (playing first, items without audio skipped)", order, want)
	}
	if v, ok := m.Lookup(Track{Item: "a", Source: "a", Audio: 1}); !ok || v != -23 {
		t.Errorf("Lookup = %v, %v", v, ok)
	}

	// A new meter reads the cache and doesn't measure again.
	rec2 := &recorder{got: make(chan Track, 10)}
	m2 := newMeter(t, srv, cache, rec2)
	if _, ok := m2.Lookup(playing); !ok {
		t.Fatal("cache wasn't saved")
	}
	m2.Measure(playing)
	m2.Prefetch("a")
	run(t, m2)
	time.Sleep(100 * time.Millisecond)
	rec2.mu.Lock()
	defer rec2.mu.Unlock()
	if len(rec2.done) != 0 {
		t.Errorf("measured again: %v", rec2.done)
	}
}

func TestMeterDoesNotRetryFailuresStraightAway(t *testing.T) {
	srv := fakeJellyfin(t)
	rec := &recorder{got: make(chan Track, 10), fail: map[string]bool{"x": true}}
	m := newMeter(t, srv, "", rec)
	run(t, m)
	bad := Track{Item: "x", Source: "x", Audio: 1}
	m.Measure(bad)
	m.Measure(Track{Item: "ok", Source: "ok", Audio: 1})
	wait(t, rec, 1)
	m.Measure(bad)
	m.Measure(Track{Item: "ok2", Source: "ok2", Audio: 1})
	wait(t, rec, 1)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.done) != 3 || rec.done[0] != "x/1" || rec.done[2] != "ok2/1" {
		t.Errorf("measured %v, want the failed track tried once", rec.done)
	}
}
