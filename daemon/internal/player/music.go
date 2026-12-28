package player

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/mpv"
)

const (
	maxQueue       = 1000
	shuffleAllSize = 200
	// Previous restarts the track unless it has only just begun.
	restartAfter = 3.0
)

// MusicOptions configure the music player.
type MusicOptions struct {
	Client     func() (*jellyfin.Client, string, error)
	Hub        *events.Hub
	RuntimeDir string
	MPVPath    string
	Log        *slog.Logger
	// Settings says whether to even out loudness (Jellyfin's per-track normalisation gain).
	Settings interface{ LevelVolume() bool }

	launch func(ctx context.Context) (conn, error)
	now    func() time.Time
}

// Track is one song in the queue.
type Track struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Artist   string  `json:"artist,omitempty"`
	Album    string  `json:"album,omitempty"`
	AlbumID  string  `json:"albumId,omitempty"`
	Image    string  `json:"image,omitempty"`
	Duration float64 `json:"duration"`
	Favorite bool    `json:"favorite"`

	imageID string
	gain    *float64
	session string
}

// MusicState is what the shell and Home Assistant know about music. It looks
// like the video State, so remotes can show either the same way.
type MusicState struct {
	State    string  `json:"state"` // idle, loading, playing, paused or error
	ItemID   string  `json:"itemId,omitempty"`
	Title    string  `json:"title,omitempty"`
	Type     string  `json:"type,omitempty"` // "Audio"
	Artist   string  `json:"artist,omitempty"`
	Album    string  `json:"album,omitempty"`
	AlbumID  string  `json:"albumId,omitempty"`
	Image    string  `json:"image,omitempty"`
	ImageID  string  `json:"imageId,omitempty"` // the item whose Primary image is the artwork
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Index    int     `json:"index"`
	Count    int     `json:"count"`
	// Favorite is whether the song is one of the profile's favourites.
	Favorite bool `json:"favorite"`
	// QueueID changes whenever a new queue starts, so followers know to refetch it.
	QueueID int    `json:"queueId"`
	Error   string `json:"error,omitempty"`
}

// MusicRequest says what to play.
type MusicRequest struct {
	// ID is an album, artist, playlist or track; empty (with Shuffle) is the whole library.
	ID string `json:"id"`
	// StartID is the track to begin with; a track ID alone plays its album from there.
	StartID string `json:"startId"`
	Shuffle bool   `json:"shuffle"`
	// Favorites plays the profile's favourite songs instead of ID.
	Favorites bool `json:"favorites"`
}

// FavoritesOrder is the order favourite songs are listed and played in.
const FavoritesOrder = "AlbumArtist,Album,ParentIndexNumber,IndexNumber,SortName"

// ErrNothingToPlay means the request matched no tracks.
var ErrNothingToPlay = errors.New("there's no music here to play")

// Music plays albums, artists and playlists in a second, windowless mpv.
type Music struct {
	opts    MusicOptions
	cmds    chan func()
	quit    chan struct{}
	reports chan func(context.Context) error

	smu   sync.Mutex
	state MusicState
	queue []Track

	pmu  sync.Mutex
	live conn

	// Owned by the Run goroutine.
	jf         *jellyfin.Client
	tracks     []Track
	entries    map[int64]int // mpv playlist entry → queue index
	cur        int
	started    bool // the current track was reported to Jellyfin
	loaded     bool
	anyLoaded  bool
	pos        float64
	tickAt     time.Time
	paused     bool
	lastReport time.Time
	queueID    int
}

func NewMusic(opts MusicOptions) *Music {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MPVPath == "" {
		opts.MPVPath = "mpv"
	}
	if opts.RuntimeDir == "" {
		opts.RuntimeDir = os.TempDir()
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	if opts.launch == nil {
		opts.launch = func(ctx context.Context) (conn, error) {
			return launchMusicMPV(ctx, opts.MPVPath, opts.RuntimeDir, opts.Log)
		}
	}
	return &Music{
		opts:    opts,
		cmds:    make(chan func(), 64),
		quit:    make(chan struct{}),
		reports: make(chan func(context.Context) error, 64),
		state:   MusicState{State: "idle"},
		cur:     -1,
	}
}

// Run owns the music player until ctx ends.
func (m *Music) Run(ctx context.Context) {
	reported := make(chan struct{})
	go func() {
		for f := range m.reports {
			rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := f(rctx); err != nil {
				m.opts.Log.Warn("music report failed", "err", err)
			}
			cancel()
		}
		close(reported)
	}()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			m.stop()
			close(m.quit)
			m.pmu.Lock()
			if m.live != nil {
				_ = m.live.Close()
			}
			m.pmu.Unlock()
			close(m.reports)
			select {
			case <-reported:
			case <-time.After(3 * time.Second):
			}
			return
		case f := <-m.cmds:
			f()
		case <-tick.C:
			m.tick()
		}
	}
}

func (m *Music) post(f func()) {
	select {
	case m.cmds <- f:
	case <-m.quit:
	}
}

// State returns what is playing.
func (m *Music) State() MusicState {
	m.smu.Lock()
	defer m.smu.Unlock()
	return m.state
}

// Queue returns the tracks of the current queue.
func (m *Music) Queue() []Track {
	m.smu.Lock()
	defer m.smu.Unlock()
	return append([]Track(nil), m.queue...)
}

// MarkFavorite updates a song in the queue after it was added to or removed
// from the profile's favourites.
func (m *Music) MarkFavorite(id string, fav bool) {
	m.post(func() {
		found := false
		for i := range m.tracks {
			if m.tracks[i].ID == id {
				m.tracks[i].Favorite, found = fav, true
			}
		}
		if !found {
			return
		}
		m.smu.Lock()
		m.queue = append([]Track(nil), m.tracks...)
		m.smu.Unlock()
		if m.cur >= 0 && m.tracks[m.cur].ID == id && m.State().State != "idle" {
			m.publish(m.State().State)
		}
	})
}

// Active reports whether music is loaded (playing or paused).
func (m *Music) Active() bool { return m.State().State != "idle" }

// Play replaces the queue and starts playing.
func (m *Music) Play(req MusicRequest) error {
	jf, userID, err := m.opts.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tracks, start, err := resolveMusic(ctx, jf, userID, req)
	if err != nil {
		return err
	}
	if _, err := m.ensureMPV(ctx); err != nil {
		return err
	}
	m.post(func() { m.begin(jf, tracks, start) })
	return nil
}

func (m *Music) Stop() { m.post(m.stop) }

// Key handles a remote key meant for music: playpause, next, previous or stop.
func (m *Music) Key(key string) {
	m.post(func() {
		if m.cur < 0 {
			return
		}
		switch key {
		case "playpause", "select":
			m.command("set_property", "pause", !m.paused)
		case "next":
			m.skip(1)
		case "previous":
			if m.pos > restartAfter || m.cur == 0 {
				m.seek(0)
			} else {
				m.skip(-1)
			}
		case "stop":
			m.stop()
		case "right":
			m.seek(m.pos + 10)
		case "left":
			m.seek(m.pos - 10)
		}
	})
}

func (m *Music) Pause()  { m.post(func() { m.command("set_property", "pause", true) }) }
func (m *Music) Resume() { m.post(func() { m.command("set_property", "pause", false) }) }
func (m *Music) Seek(position float64) {
	m.post(func() {
		if m.cur >= 0 {
			m.seek(position)
		}
	})
}

// PlayIndex jumps to a track in the queue.
func (m *Music) PlayIndex(i int) {
	m.post(func() {
		if m.cur >= 0 && i >= 0 && i < len(m.tracks) {
			m.command("playlist-play-index", i)
			m.command("set_property", "pause", false)
		}
	})
}

// ApplySettings applies a changed loudness setting to the track that is playing.
func (m *Music) ApplySettings() {
	m.post(func() {
		if m.cur >= 0 {
			m.command("set_property", "volume-gain", m.gain(m.tracks[m.cur]))
		}
	})
}

// --- mpv ---------------------------------------------------------------------

func (m *Music) conn() conn {
	m.pmu.Lock()
	defer m.pmu.Unlock()
	return m.live
}

func (m *Music) command(args ...any) (json.RawMessage, error) {
	c := m.conn()
	if c == nil {
		return nil, mpv.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	res, err := c.Command(ctx, args...)
	if err != nil {
		m.opts.Log.Debug("music mpv command failed", "cmd", args[0], "err", err)
	}
	return res, err
}

func (m *Music) ensureMPV(ctx context.Context) (conn, error) {
	m.pmu.Lock()
	defer m.pmu.Unlock()
	if m.live != nil {
		select {
		case <-m.live.Done():
			m.live = nil
		default:
			return m.live, nil
		}
	}
	c, err := m.opts.launch(ctx)
	if err != nil {
		return nil, err
	}
	for i, name := range []string{"pause", "duration"} {
		if _, err := c.Command(ctx, "observe_property", i+1, name); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	m.live = c
	go m.forward(c)
	return c, nil
}

func (m *Music) forward(c conn) {
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok {
				m.post(func() {
					m.pmu.Lock()
					if m.live == c {
						m.live = nil
					}
					m.pmu.Unlock()
					if m.cur >= 0 {
						m.fail("The music player stopped unexpectedly")
					}
				})
				return
			}
			m.post(func() {
				if m.conn() == c {
					m.onEvent(ev)
				}
			})
		case <-m.quit:
			return
		}
	}
}

// --- queue -------------------------------------------------------------------

func (m *Music) begin(jf *jellyfin.Client, tracks []Track, start int) {
	m.stop()
	m.jf, m.tracks, m.entries = jf, tracks, map[int64]int{}
	m.queueID++
	m.anyLoaded = false
	for i := range m.tracks {
		m.tracks[i].session = newSessionID()
		res, err := m.command("loadfile", jf.AudioURL(m.tracks[i].ID, m.tracks[i].session), "append")
		if err != nil {
			m.fail("The music player couldn't start")
			return
		}
		var r struct {
			EntryID int64 `json:"playlist_entry_id"`
		}
		_ = json.Unmarshal(res, &r)
		m.entries[r.EntryID] = i
	}
	m.smu.Lock()
	m.queue = append([]Track(nil), m.tracks...)
	m.smu.Unlock()
	m.cur, m.pos, m.paused = start, 0, false
	m.command("set_property", "pause", false)
	m.command("playlist-play-index", start)
	m.publish("loading")
}

func (m *Music) skip(dir int) {
	next := m.cur + dir
	switch {
	case next >= len(m.tracks):
		m.stop()
	case next >= 0:
		m.command("playlist-play-index", next)
		m.command("set_property", "pause", false)
	}
}

func (m *Music) seek(to float64) {
	to = math.Max(0, to)
	if d := m.tracks[m.cur].Duration; d > 0 {
		to = math.Min(to, d-1)
	}
	m.command("seek", to, "absolute")
	m.pos, m.tickAt = to, m.opts.now()
	m.publish("")
	m.lastReport = time.Time{}
}

// stop ends the queue, reporting where the current track got to.
func (m *Music) stop() {
	if m.cur < 0 && m.State().State == "idle" {
		return
	}
	m.reportStopped()
	m.command("stop")
	m.clear()
	m.publishIdle("")
}

func (m *Music) fail(msg string) {
	m.reportStopped()
	m.command("stop")
	m.clear()
	m.publishIdle(msg)
}

func (m *Music) clear() {
	m.cur, m.tracks, m.entries = -1, nil, nil
	m.started, m.loaded, m.paused = false, false, false
	m.smu.Lock()
	m.queue = nil
	m.smu.Unlock()
}

// --- events ------------------------------------------------------------------

func (m *Music) onEvent(ev mpv.Event) {
	switch ev.Event {
	case "property-change":
		switch ev.Name {
		case "pause":
			var v bool
			_ = json.Unmarshal(ev.Data, &v)
			if v == m.paused || m.cur < 0 {
				return
			}
			m.paused = v
			if m.loaded {
				m.publish("")
				m.reportProgress(map[bool]string{true: "Pause", false: "Unpause"}[v])
			}
		case "duration":
			var v float64
			if json.Unmarshal(ev.Data, &v) == nil && v > 0 && m.cur >= 0 {
				m.tracks[m.cur].Duration = v
			}
		}
	case "start-file":
		i, ok := m.entries[ev.EntryID]
		if !ok {
			return
		}
		if i != m.cur || m.started {
			m.reportStopped()
		}
		m.cur, m.pos, m.tickAt, m.started, m.loaded = i, 0, m.opts.now(), false, false
		m.command("set_property", "volume-gain", m.gain(m.tracks[i]))
		if m.anyLoaded {
			// Gapless: go straight to the next song instead of flashing "loading".
			m.publish("")
		}
	case "file-loaded":
		if m.cur < 0 || m.loaded {
			return
		}
		m.loaded, m.anyLoaded, m.started = true, true, true
		m.publish("")
		r := m.reportBody()
		jf := m.jf
		m.report(func(ctx context.Context) error { return jf.ReportStart(ctx, r) })
		m.lastReport = m.opts.now()
	case "end-file":
		i, ok := m.entries[ev.EntryID]
		if !ok || i != m.cur {
			return
		}
		switch ev.Reason {
		case "eof":
			m.pos = m.tracks[i].Duration
		case "error":
			m.opts.Log.Warn("track failed", "item", m.tracks[i].ID, "err", ev.FileError)
		default:
			return
		}
		if i == len(m.tracks)-1 {
			if ev.Reason == "error" && !m.anyLoaded {
				m.fail("This music couldn't be played")
				return
			}
			m.stop()
		}
	}
}

func (m *Music) tick() {
	if m.cur < 0 || !m.loaded {
		return
	}
	now := m.opts.now()
	var pos float64
	if res, err := m.command("get_property", "time-pos"); err == nil && json.Unmarshal(res, &pos) == nil {
		expected := m.pos
		if !m.paused && !m.tickAt.IsZero() {
			expected += now.Sub(m.tickAt).Seconds()
		}
		m.pos, m.tickAt = pos, now
		if math.Abs(pos-expected) > seekJump {
			m.publish("")
		} else {
			m.smu.Lock()
			m.state.Position, m.state.Duration = pos, m.tracks[m.cur].Duration
			m.smu.Unlock()
		}
	}
	if now.Sub(m.lastReport) >= reportInterval {
		m.reportProgress("TimeUpdate")
	}
}

func (m *Music) gain(t Track) float64 {
	if t.gain == nil || m.opts.Settings == nil || !m.opts.Settings.LevelVolume() {
		return 0
	}
	return *t.gain
}

// --- state and reports -------------------------------------------------------

// publish shares the current track; state "" derives playing or paused.
func (m *Music) publish(state string) {
	if m.cur < 0 {
		return
	}
	if state == "" {
		state = "playing"
		if m.paused {
			state = "paused"
		}
		if !m.loaded && !m.anyLoaded {
			state = "loading"
		}
	}
	t := m.tracks[m.cur]
	st := MusicState{
		State: state, ItemID: t.ID, Title: t.Name, Type: "Audio",
		Artist: t.Artist, Album: t.Album, AlbumID: t.AlbumID, Image: t.Image, ImageID: t.imageID,
		Position: m.pos, Duration: t.Duration,
		Index: m.cur, Count: len(m.tracks), Favorite: t.Favorite, QueueID: m.queueID,
	}
	m.setState(st)
}

func (m *Music) publishIdle(errMsg string) {
	st := MusicState{State: "idle", QueueID: m.queueID, Error: errMsg}
	m.setState(st)
}

func (m *Music) setState(st MusicState) {
	m.smu.Lock()
	m.state = st
	m.smu.Unlock()
	if m.opts.Hub != nil {
		m.opts.Hub.Publish(events.Event{Type: "music", Data: st})
	}
}

func (m *Music) reportBody() jellyfin.PlaybackReport {
	t := m.tracks[m.cur]
	return jellyfin.PlaybackReport{
		ItemID: t.ID, MediaSourceID: t.ID, PlaySessionID: t.session,
		PositionTicks: int64(m.pos * 1e7), IsPaused: m.paused, CanSeek: true, PlayMethod: "DirectPlay",
	}
}

func (m *Music) reportProgress(event string) {
	if m.cur < 0 || !m.started {
		return
	}
	r := m.reportBody()
	r.EventName = event
	jf := m.jf
	m.lastReport = m.opts.now()
	m.report(func(ctx context.Context) error { return jf.ReportProgress(ctx, r) })
}

func (m *Music) reportStopped() {
	if m.cur < 0 || !m.started {
		return
	}
	m.started = false
	r := m.reportBody()
	jf := m.jf
	m.report(func(ctx context.Context) error { return jf.ReportStopped(ctx, r) })
}

func (m *Music) report(f func(context.Context) error) {
	select {
	case m.reports <- f:
	default:
		m.opts.Log.Warn("dropping a Jellyfin music report")
	}
}

// --- resolving what to play --------------------------------------------------

func resolveMusic(ctx context.Context, jf *jellyfin.Client, userID string, req MusicRequest) ([]Track, int, error) {
	var items []jellyfin.Item
	byTrack := "ParentIndexNumber,IndexNumber,SortName"
	query := func(q jellyfin.ItemQuery) error {
		q.Types = "Audio"
		if q.Limit == 0 {
			q.Limit = maxQueue
		}
		page, err := jf.Items(ctx, userID, q)
		if err == nil {
			items = page.Items
		}
		return err
	}
	startID := req.StartID
	if req.Favorites {
		if err := query(jellyfin.ItemQuery{Filters: "IsFavorite", SortBy: FavoritesOrder, SortOrder: "Ascending"}); err != nil {
			return nil, 0, err
		}
	} else if req.ID == "" {
		if err := query(jellyfin.ItemQuery{SortBy: "Random", Limit: shuffleAllSize}); err != nil {
			return nil, 0, err
		}
	} else {
		it, err := jf.ItemWithFields(ctx, userID, req.ID, "")
		if err != nil {
			return nil, 0, err
		}
		switch it.Type {
		case "MusicAlbum":
			err = query(jellyfin.ItemQuery{ParentID: it.ID, SortBy: byTrack, SortOrder: "Ascending"})
		case "MusicArtist":
			sort := "ProductionYear,Album," + byTrack
			err = query(jellyfin.ItemQuery{AlbumArtistID: it.ID, SortBy: sort, SortOrder: "Ascending"})
			if err == nil && len(items) == 0 {
				// Only on albums shared with others: play what they appear on.
				err = query(jellyfin.ItemQuery{ArtistID: it.ID, SortBy: sort, SortOrder: "Ascending"})
			}
		case "Playlist":
			err = query(jellyfin.ItemQuery{ParentID: it.ID})
		case "Audio":
			if startID == "" {
				startID = it.ID
			}
			if it.AlbumID != "" {
				err = query(jellyfin.ItemQuery{ParentID: it.AlbumID, SortBy: byTrack, SortOrder: "Ascending"})
			} else {
				items = []jellyfin.Item{*it}
			}
		default:
			return nil, 0, ErrNothingToPlay
		}
		if err != nil {
			return nil, 0, err
		}
	}
	tracks := make([]Track, 0, len(items))
	for _, it := range items {
		if it.Type == "Audio" {
			tracks = append(tracks, toTrack(it))
		}
	}
	if len(tracks) == 0 {
		return nil, 0, ErrNothingToPlay
	}
	start := 0
	for i, t := range tracks {
		if t.ID == startID {
			start = i
		}
	}
	if req.Shuffle {
		// The chosen song (if any) goes first; the rest follow in a random order.
		if startID != "" {
			tracks[0], tracks[start] = tracks[start], tracks[0]
			rest := tracks[1:]
			rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		} else {
			rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
		}
		start = 0
	}
	return tracks, start, nil
}

func toTrack(it jellyfin.Item) Track {
	t := Track{
		ID: it.ID, Name: it.Name, Album: it.Album, AlbumID: it.AlbumID,
		Artist:   strings.Join(it.Artists, ", "),
		Duration: float64(it.RunTimeTicks) / 1e7,
		gain:     it.NormalizationGain,
		Favorite: it.UserData != nil && it.UserData.IsFavorite,
	}
	if t.Artist == "" {
		t.Artist = it.AlbumArtist
	}
	switch {
	case it.AlbumPrimaryImageTag != "" && it.AlbumID != "":
		t.imageID = it.AlbumID
		t.Image = "/api/images/" + it.AlbumID + "/Primary?tag=" + url.QueryEscape(it.AlbumPrimaryImageTag)
	case it.ImageTags["Primary"] != "":
		t.imageID = it.ID
		t.Image = "/api/images/" + it.ID + "/Primary?tag=" + url.QueryEscape(it.ImageTags["Primary"])
	}
	return t
}

// newSessionID names one track's play session for Jellyfin.
func newSessionID() string {
	b := make([]byte, 16)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}
