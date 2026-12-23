// Package loudness measures how loud each video is (EBU R128 integrated
// loudness, the measure behind ReplayGain and broadcast levels), so the player
// can play every show and film at the same level with one fixed gain instead
// of riding the volume while it plays.
//
// The server makes a small audio-only copy of the track and mpv's ebur128
// filter measures it on this device. A 22-minute episode takes about 20 s.
// Results are cached, and what's likely to be watched next (Continue
// Watching, Next Up, recently added) is measured ahead of time.
package loudness

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

const (
	// Target is the loudness every video is brought to, in LUFS.
	Target = -20.0
	// MaxCut and MaxBoost bound the gain, in dB.
	MaxCut   = -15.0
	MaxBoost = 8.0

	// DialogueMix are the resampler options for mixing 5.1 down to stereo:
	// the centre (dialogue) channel at full level instead of -3 dB, and the
	// surrounds at -6 dB, so speech isn't buried under music and effects.
	DialogueMix = "center_mix_level=1,surround_mix_level=0.5"

	scanEvery      = 20 * time.Minute
	firstScan      = 45 * time.Second
	retryAfter     = 6 * time.Hour
	measureTimeout = 15 * time.Minute
)

// Gain is the fixed gain, in dB, that brings a track measured at lufs to Target.
func Gain(lufs float64) float64 {
	return math.Max(MaxCut, math.Min(MaxBoost, Target-lufs))
}

// Track is one audio track of one version of a video.
type Track struct {
	Item   string
	Source string
	Audio  int
}

func (t Track) key() string { return t.Item + "/" + t.Source + "/" + strconv.Itoa(t.Audio) }

type Options struct {
	// Client returns a Jellyfin client and user ID for the active profile.
	Client     func() (*jellyfin.Client, string, error)
	MPVPath    string
	CachePath  string
	RuntimeDir string
	Log        *slog.Logger
	// Measured is told about each new result.
	Measured func(t Track, lufs float64)

	measure func(ctx context.Context, url string) (float64, error)
	every   time.Duration
}

type entry struct {
	LUFS float64   `json:"lufs"`
	At   time.Time `json:"at"`
}

// Meter measures tracks one at a time in the background.
type Meter struct {
	opts Options

	mu      sync.Mutex
	cache   map[string]entry
	failed  map[string]time.Time
	urgent  []Track
	queue   []Track
	queued  map[string]bool
	unknown []string // item IDs whose default track isn't known yet
	wake    chan struct{}
}

func New(opts Options) *Meter {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MPVPath == "" {
		opts.MPVPath = "mpv"
	}
	if opts.RuntimeDir == "" {
		opts.RuntimeDir = os.TempDir()
	}
	if opts.every == 0 {
		opts.every = scanEvery
	}
	m := &Meter{
		opts:   opts,
		cache:  map[string]entry{},
		failed: map[string]time.Time{},
		queued: map[string]bool{},
		wake:   make(chan struct{}, 1),
	}
	if opts.measure == nil {
		m.opts.measure = m.runMPV
	}
	m.load()
	return m
}

// Lookup returns a track's measured loudness, if it has been measured.
func (m *Meter) Lookup(t Track) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cache[t.key()]
	return e.LUFS, ok
}

// Measure measures a track before anything else (it's playing now).
func (m *Meter) Measure(t Track) {
	m.mu.Lock()
	if _, ok := m.cache[t.key()]; ok || m.retryLater(t.key()) {
		m.mu.Unlock()
		return
	}
	for _, u := range m.urgent {
		if u == t {
			m.mu.Unlock()
			return
		}
	}
	m.urgent = append(m.urgent, t)
	m.mu.Unlock()
	m.poke()
}

// Prefetch measures the default track of each item when there's time.
func (m *Meter) Prefetch(itemIDs ...string) {
	m.mu.Lock()
	for _, id := range itemIDs {
		if id != "" && !m.queued["item:"+id] {
			m.queued["item:"+id] = true
			m.unknown = append(m.unknown, id)
		}
	}
	m.mu.Unlock()
	m.poke()
}

func (m *Meter) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// retryLater reports whether a track failed recently. Callers hold mu.
func (m *Meter) retryLater(key string) bool {
	at, ok := m.failed[key]
	return ok && time.Since(at) < retryAfter
}

// Run measures until ctx ends.
func (m *Meter) Run(ctx context.Context) {
	scan := time.NewTimer(firstScan)
	defer scan.Stop()
	for {
		if !m.step(ctx) {
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
			case <-scan.C:
				m.scan(ctx)
				scan.Reset(m.opts.every)
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// step does one piece of work and reports whether there was any.
func (m *Meter) step(ctx context.Context) bool {
	m.mu.Lock()
	var t Track
	switch {
	case len(m.urgent) > 0:
		t, m.urgent = m.urgent[0], m.urgent[1:]
	case len(m.unknown) > 0:
		ids := m.unknown
		m.unknown = nil
		m.mu.Unlock()
		tracks := m.resolve(ctx, ids)
		m.mu.Lock()
		for _, id := range ids {
			delete(m.queued, "item:"+id)
		}
		m.mu.Unlock()
		m.enqueue(tracks)
		return true
	case len(m.queue) > 0:
		t, m.queue = m.queue[0], m.queue[1:]
	default:
		m.mu.Unlock()
		return false
	}
	_, done := m.cache[t.key()]
	skip := done || m.retryLater(t.key())
	m.mu.Unlock()
	if !skip {
		m.measureTrack(ctx, t)
	}
	return true
}

func (m *Meter) enqueue(tracks []Track) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range tracks {
		k := t.key()
		if _, ok := m.cache[k]; ok || m.queued[k] || m.retryLater(k) {
			continue
		}
		m.queued[k] = true
		m.queue = append(m.queue, t)
	}
}

// scan queues what's likely to be watched soon.
func (m *Meter) scan(ctx context.Context) {
	jf, userID, err := m.opts.Client()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var ids []string
	if items, err := jf.Resume(ctx, userID, 12); err == nil {
		ids = appendIDs(ids, items)
	}
	if items, err := jf.NextUp(ctx, userID, "", 12, false); err == nil {
		ids = appendIDs(ids, items)
	}
	if page, err := jf.Items(ctx, userID, jellyfin.ItemQuery{
		Types: "Movie,Episode", SortBy: "DateCreated", SortOrder: "Descending",
		Filters: "IsUnplayed", Limit: 30, Fields: "MediaSources",
	}); err == nil {
		ids = appendIDs(ids, page.Items)
	}
	m.Prefetch(ids...)
}

func appendIDs(ids []string, items []jellyfin.Item) []string {
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

// resolve finds the default audio track of each item.
func (m *Meter) resolve(ctx context.Context, ids []string) []Track {
	jf, userID, err := m.opts.Client()
	if err != nil {
		return nil
	}
	var out []Track
	for len(ids) > 0 {
		n := min(len(ids), 50)
		batch := ids[:n]
		ids = ids[n:]
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		page, err := jf.Items(rctx, userID, jellyfin.ItemQuery{IDs: strings.Join(batch, ","), Fields: "MediaSources", Limit: n})
		cancel()
		if err != nil {
			m.opts.Log.Warn("loudness: cannot look up items", "err", err)
			continue
		}
		for _, it := range page.Items {
			if t, ok := DefaultTrack(it); ok {
				out = append(out, t)
			}
		}
	}
	return out
}

// DefaultTrack is the audio track an item plays with unless someone picks another.
func DefaultTrack(it jellyfin.Item) (Track, bool) {
	if len(it.MediaSources) == 0 {
		return Track{}, false
	}
	src := it.MediaSources[0]
	if src.DefaultAudioStreamIndex != nil {
		return Track{Item: it.ID, Source: src.ID, Audio: *src.DefaultAudioStreamIndex}, true
	}
	for _, st := range src.MediaStreams {
		if st.Type == "Audio" {
			return Track{Item: it.ID, Source: src.ID, Audio: st.Index}, true
		}
	}
	return Track{}, false
}

func (m *Meter) measureTrack(ctx context.Context, t Track) {
	jf, _, err := m.opts.Client()
	if err != nil {
		m.requeue(t)
		return
	}
	mctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()
	started := time.Now()
	lufs, err := m.opts.measure(mctx, jf.LoudnessURL(t.Item, t.Source, t.Audio, randomID()))
	m.mu.Lock()
	delete(m.queued, t.key())
	if err != nil {
		if ctx.Err() == nil { // not shutting down
			m.failed[t.key()] = time.Now()
		}
		m.mu.Unlock()
		if ctx.Err() == nil {
			m.opts.Log.Warn("loudness: cannot measure", "item", t.Item, "err", err)
		}
		return
	}
	delete(m.failed, t.key())
	m.cache[t.key()] = entry{LUFS: lufs, At: time.Now().UTC()}
	m.mu.Unlock()
	m.opts.Log.Info("loudness measured", "item", t.Item, "lufs", lufs, "took", time.Since(started).Round(time.Second))
	m.save()
	if m.opts.Measured != nil {
		m.opts.Measured(t, lufs)
	}
}

// requeue forgets a track that couldn't be tried (no profile signed in), so a later scan or play queues it again.
func (m *Meter) requeue(t Track) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.queued, t.key())
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// integrated finds ebur128's summary in mpv's log.
var integrated = regexp.MustCompile(`(?s)Integrated loudness:.*?I:\s+(-?[0-9.]+|-inf) LUFS`)

// runMPV measures a URL with mpv: decoded as fast as possible, mixed to stereo
// the way the player mixes it, and passed through ebur128.
func (m *Meter) runMPV(ctx context.Context, url string) (float64, error) {
	f, err := os.CreateTemp(m.opts.RuntimeDir, "loudness-*.log")
	if err != nil {
		return 0, err
	}
	logPath := f.Name()
	f.Close()
	defer os.Remove(logPath)
	cmd := exec.CommandContext(ctx, m.opts.MPVPath,
		"--no-config", "--no-terminal", "--idle=no",
		"--vo=null", "--video=no", "--ao=null", "--ao-null-untimed=yes",
		"--cache=yes", "--network-timeout=60", "--ytdl=no",
		"--audio-swresample-o="+DialogueMix,
		"--af=format=channels=stereo,lavfi=[ebur128]",
		"--msg-level=all=warn,ffmpeg=v",
		"--log-file="+logPath,
		url)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	// Stay out of the way of playback and the shell.
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 19)
	if err := cmd.Wait(); err != nil {
		return 0, fmt.Errorf("mpv: %w", err)
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		return 0, err
	}
	return parseLog(b)
}

func parseLog(b []byte) (float64, error) {
	all := integrated.FindAllSubmatch(b, -1)
	if len(all) == 0 {
		return 0, errors.New("no loudness in mpv's log")
	}
	v, err := strconv.ParseFloat(string(all[len(all)-1][1]), 64)
	if err != nil || v <= -69 {
		return 0, errors.New("the track is silent")
	}
	return v, nil
}

// --- cache -------------------------------------------------------------------

func (m *Meter) load() {
	if m.opts.CachePath == "" {
		return
	}
	b, err := os.ReadFile(m.opts.CachePath)
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, &m.cache); err != nil {
		m.opts.Log.Warn("loudness: ignoring unreadable cache", "err", err)
		m.cache = map[string]entry{}
	}
}

func (m *Meter) save() {
	if m.opts.CachePath == "" {
		return
	}
	m.mu.Lock()
	b, err := json.Marshal(m.cache)
	m.mu.Unlock()
	if err != nil {
		return
	}
	tmp := m.opts.CachePath + ".tmp"
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(tmp, b, 0o644); err == nil {
		err = os.Rename(tmp, m.opts.CachePath)
		if err != nil {
			m.opts.Log.Warn("loudness: cannot save cache", "err", err)
		}
	}
}
