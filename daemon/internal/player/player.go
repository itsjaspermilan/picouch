// Package player drives mpv for video playback: it asks Jellyfin how to play
// an item, reports progress back, and draws PiCouch's own on-screen display.
package player

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/loudness"
	"github.com/itsjaspermilan/picouch/daemon/internal/mpv"
)

const (
	maxBitrate      = 120_000_000
	osdTimeout      = 4 * time.Second
	scrubCommit     = 1200 * time.Millisecond
	reportInterval  = 10 * time.Second
	upNextCountdown = 15.0 // seconds of media time
	commandTimeout  = 5 * time.Second
)

type Options struct {
	// Client returns a Jellyfin client and user ID for the active profile.
	Client     func() (*jellyfin.Client, string, error)
	Hub        *events.Hub
	RuntimeDir string
	MPVPath    string
	Log        *slog.Logger
	// Accent returns the active profile's theme colour (#rrggbb, or "" for the default).
	Accent func() string
	// Settings holds the device-wide preferences the player reads and changes.
	Settings Settings
	// Loudness has each video's measured loudness, for evening out volume.
	Loudness Loudness
	// OriginalLanguage returns the language a movie or show was made in, or "" if unknown.
	OriginalLanguage func(ctx context.Context, jf *jellyfin.Client, userID string, item *jellyfin.Item) string

	// sinkChannels is how many channels the sound output has (0 if unknown).
	sinkChannels func() int

	launch func(ctx context.Context) (conn, error)
	now    func() time.Time
}

// Settings are the preferences saved by the daemon: device-wide, apart from TrackPrefs.
type Settings interface {
	// LevelVolume reports whether to play every video at the same loudness.
	LevelVolume() bool
	SetLevelVolume(on bool) error
	// NightMode reports whether to soften loud scenes and lift quiet ones.
	NightMode() bool
	SetNightMode(on bool) error
	// SubtitleSize is one of the SubtitleSizes names ("" means normal).
	SubtitleSize() string
	SetSubtitleSize(size string) error
	// TrackPrefs are the audio and subtitle choices of a profile (a Jellyfin user ID).
	TrackPrefs(userID string) TrackPrefs
}

// Loudness knows how loud each video's audio tracks are.
type Loudness interface {
	// Lookup returns a measured loudness in LUFS.
	Lookup(t loudness.Track) (float64, bool)
	// Measure measures a track as soon as possible.
	Measure(t loudness.Track)
	// Prefetch measures items' default tracks when there's time.
	Prefetch(itemIDs ...string)
}

// State is what the shell knows about playback.
type State struct {
	State  string `json:"state"` // idle, loading, playing, paused or error
	ItemID string `json:"itemId,omitempty"`
	Title  string `json:"title,omitempty"`
	// Type is the Jellyfin item type (Movie, Episode, …); Series, Season and Episode describe episodes.
	Type    string `json:"type,omitempty"`
	Series  string `json:"series,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	// Channel is the Live TV channel's name; Title is then what's on.
	Channel  string  `json:"channel,omitempty"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Error    string  `json:"error,omitempty"`
}

type Player struct {
	opts Options
	cmds chan func()
	quit chan struct{}

	reports chan func(context.Context) error

	smu   sync.Mutex
	state State

	pmu  sync.Mutex
	live conn

	// Everything below is owned by the Run goroutine.
	gen      int
	s        *session
	osdW     float64
	osdH     float64
	lastASS  string
	frame    <-chan time.Time // the next animation frame, if one is due
	overlays map[int]string   // overlay id → content key

	// Live TV channel changes. zapDir is the direction of the last change (0
	// when the channel was picked), so a channel that won't play is skipped.
	tuning   string // the channel being tuned or watched
	zapDir   int
	zapTries int

	lmu    sync.Mutex
	lineup lineup // Live TV channels in number order, for changing channel

	cmu     sync.Mutex
	carried *carried // tracks picked during an episode, for the show's next ones
}

type session struct {
	gen         int
	jf          *jellyfin.Client
	userID      string
	item        *jellyfin.Item
	src         jellyfin.MediaSource
	playSession string
	method      string
	url         string
	start       float64
	audio, sub  int     // Jellyfin stream indexes; -1 is none
	gain        float64 // dB that brings this audio track to loudness.Target
	gainGen     int     // bumped whenever the gain is reset, to stop a ramp in progress
	downmix     bool    // mix a surround track to stereo in our filters, before the limiter
	stereoOut   bool    // the sound output is stereo
	title, ctx  string

	// Live TV: the channel's guide (what's on now and next) and when it was fetched.
	live             bool
	programs         []jellyfin.Item
	programsAt       time.Time
	fetchingPrograms bool

	segments  []jellyfin.Segment
	next      *jellyfin.Item
	nextImage image.Image
	trick     *trickplay
	tiles     map[int]image.Image
	fetching  map[int]bool

	entryID    int64
	started    bool
	loaded     bool
	pos, dur   float64
	tickAt     time.Time // when pos was last read from mpv
	paused     bool
	buffering  bool
	lastReport time.Time

	osdUntil     time.Time
	msg          string
	msgUntil     time.Time
	scrub        *float64
	scrubPresses int
	lastScrubKey time.Time
	skipped      map[int]bool
	upNextFrom   float64 // position when the Up Next card appeared; 0 when hidden
	upNextClosed bool
	upNextFocus  int // focused Up Next button: upNextCredits or upNextPlay

	// The control row under the scrub bar and the panels it opens.
	focus   focusArea
	control int      // focused button in the control row
	panels  []*panel // open panels, innermost last
	info    []infoRow
	infoAt  time.Time

	speed, subDelay, audioDelay float64

	motion motion // what the OSD is animating

	// Is the picture on screen? See checkVideoShown.
	loadedAt   time.Time
	shown      bool
	vidResets  int
	restoreVid json.RawMessage
}

func New(opts Options) *Player {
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
	if opts.sinkChannels == nil {
		opts.sinkChannels = defaultSinkChannels
	}
	if opts.launch == nil {
		opts.launch = func(ctx context.Context) (conn, error) {
			return launchMPV(ctx, opts.MPVPath, opts.RuntimeDir, opts.Log)
		}
	}
	return &Player{
		opts:     opts,
		cmds:     make(chan func(), 64),
		quit:     make(chan struct{}),
		reports:  make(chan func(context.Context) error, 64),
		state:    State{State: "idle"},
		overlays: map[int]string{},
	}
}

// Run owns the player until ctx ends, then stops playback and closes mpv.
func (p *Player) Run(ctx context.Context) {
	reported := make(chan struct{})
	go func() {
		p.reporter()
		close(reported)
	}()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			p.stop()
			close(p.quit)
			p.pmu.Lock()
			if p.live != nil {
				_ = p.live.Close()
			}
			p.pmu.Unlock()
			close(p.reports)
			// Let Jellyfin hear where playback stopped.
			select {
			case <-reported:
			case <-time.After(3 * time.Second):
			}
			return
		case f := <-p.cmds:
			f()
		case <-tick.C:
			p.tick()
		case <-p.frame:
			p.frame = nil
			p.redraw()
		}
	}
}

func (p *Player) post(f func()) {
	select {
	case p.cmds <- f:
	case <-p.quit:
	}
}

// State returns the current playback state.
func (p *Player) State() State {
	p.smu.Lock()
	defer p.smu.Unlock()
	return p.state
}

// Active reports whether the player owns the screen (and so the remote).
func (p *Player) Active() bool {
	return p.State().State != "idle"
}

// Play starts an item, resuming where the profile left off unless fromStart.
func (p *Player) Play(id string, fromStart bool) error {
	jf, userID, err := p.opts.Client()
	if err != nil {
		return err
	}
	p.post(func() {
		p.zapDir, p.zapTries = 0, 0
		p.begin(jf, userID, id, fromStart, nil)
	})
	return nil
}

func (p *Player) Stop() { p.post(p.stop) }

// Key handles a remote key while the player is active.
func (p *Player) Key(key string) { p.post(func() { p.key(key) }) }

// Resume continues paused playback.
func (p *Player) Resume() {
	p.post(func() {
		if s := p.s; s != nil && s.loaded && s.paused {
			p.togglePause()
			p.redraw()
		}
	})
}

// Seek jumps to position (seconds).
func (p *Player) Seek(position float64) {
	p.post(func() {
		if s := p.s; s != nil && s.loaded {
			p.seek(position)
			s.osdUntil = p.opts.now().Add(osdTimeout)
			p.redraw()
		}
	})
}

// Pause pauses playback, if anything is playing (e.g. because the TV turned off).
func (p *Player) Pause() {
	p.post(func() {
		if s := p.s; s != nil && s.loaded && !s.paused {
			p.togglePause()
			p.redraw()
		}
	})
}

// seekJump is how far (seconds) the position may drift from the clock before it counts as a seek.
const seekJump = 3

func (p *Player) setState(st State) {
	p.smu.Lock()
	changed := p.state.State != st.State || p.state.ItemID != st.ItemID || p.state.Error != st.Error ||
		math.Abs(p.state.Position-st.Position) > seekJump
	p.state = st
	p.smu.Unlock()
	if changed && p.opts.Hub != nil {
		p.opts.Hub.Publish(events.Event{Type: "player", Data: st})
	}
}

func (p *Player) cmdCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), commandTimeout)
}

func (p *Player) command(args ...any) (json.RawMessage, error) {
	c := p.conn()
	if c == nil {
		return nil, mpv.ErrClosed
	}
	ctx, cancel := p.cmdCtx()
	defer cancel()
	res, err := c.Command(ctx, args...)
	if err != nil {
		p.opts.Log.Debug("mpv command failed", "cmd", args[0], "err", err)
	}
	return res, err
}

// --- mpv process -----------------------------------------------------------

func (p *Player) conn() conn {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	return p.live
}

var observed = []string{"pause", "duration", "paused-for-cache", "osd-dimensions"}

func (p *Player) ensureMPV(ctx context.Context) (conn, error) {
	p.pmu.Lock()
	if p.live != nil {
		select {
		case <-p.live.Done():
			p.live = nil
		default:
			c := p.live
			p.pmu.Unlock()
			return c, nil
		}
	}
	c, err := p.opts.launch(ctx)
	if err == nil {
		for i, name := range observed {
			if _, err = c.Command(ctx, "observe_property", i+1, name); err != nil {
				_ = c.Close()
				break
			}
		}
	}
	if err != nil {
		p.pmu.Unlock()
		return nil, err
	}
	p.live = c
	p.pmu.Unlock()

	// Posting while holding pmu could deadlock with the loop.
	p.post(func() {
		p.osdW, p.osdH, p.lastASS = 0, 0, ""
		p.overlays = map[int]string{}
	})
	go p.forward(c)
	return c, nil
}

func (p *Player) forward(c conn) {
	for {
		select {
		case ev, ok := <-c.Events():
			if !ok { // the connection is gone and every event has been delivered
				p.post(func() { p.onExit(c) })
				return
			}
			p.post(func() {
				if p.conn() == c {
					p.onEvent(ev)
				}
			})
		case <-p.quit:
			return
		}
	}
}

func (p *Player) onExit(c conn) {
	p.pmu.Lock()
	if p.live == c {
		p.live = nil
	}
	p.pmu.Unlock()
	if p.s != nil {
		p.fail("The player stopped unexpectedly")
	}
}

// --- starting and stopping -------------------------------------------------

type restart struct {
	at                          float64
	audio, sub                  int
	speed, subDelay, audioDelay float64
}

func (p *Player) begin(jf *jellyfin.Client, userID, id string, fromStart bool, rs *restart) {
	if p.s != nil {
		p.endSession(p.s, false)
		p.s = nil
	}
	p.gen++
	gen := p.gen
	p.setState(State{State: "loading", ItemID: id})
	p.tuning = ""
	flushed := p.flushReports()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Jellyfin saves the resume point when it gets the stop report, so let any
		// pending reports land before asking where to start (Back, then Play again).
		select {
		case <-flushed:
		case <-time.After(5 * time.Second):
		}
		s, err := p.prepare(ctx, jf, userID, id, fromStart, rs)
		if err == nil {
			_, err = p.ensureMPV(ctx)
		}
		p.post(func() {
			if gen != p.gen {
				return
			}
			if err != nil {
				p.opts.Log.Warn("cannot play", "item", id, "err", err)
				if p.skipChannel(jf, userID, id) {
					return
				}
				p.fail(friendlyError(err))
				return
			}
			s.gen = gen
			p.s = s
			p.load()
		})
	}()
}

func (p *Player) prepare(ctx context.Context, jf *jellyfin.Client, userID, id string, fromStart bool, rs *restart) (*session, error) {
	item, err := jf.ItemWithFields(ctx, userID, id, jellyfin.PlayFields)
	if err != nil {
		return nil, err
	}
	if item.Type == "TvChannel" {
		return p.prepareLive(ctx, jf, userID, item)
	}
	start := 0.0
	switch {
	case rs != nil:
		start = rs.at
	case !fromStart && item.UserData != nil && !item.UserData.Played:
		start = float64(item.UserData.PlaybackPositionTicks) / 1e7
	}
	req := jellyfin.PlaybackInfoRequest{
		UserID:               userID,
		MaxStreamingBitrate:  maxBitrate,
		StartTimeTicks:       int64(start * 1e7),
		DeviceProfile:        jellyfin.PiProfile(maxBitrate),
		EnableDirectPlay:     true,
		EnableDirectStream:   true,
		EnableTranscoding:    true,
		AllowVideoStreamCopy: true,
		AllowAudioStreamCopy: true,
		AutoOpenLiveStream:   true,
	}
	if rs != nil {
		req.AudioStreamIndex = &rs.audio
		req.SubtitleStreamIndex = &rs.sub
	}
	info, err := jf.PlaybackInfo(ctx, id, req)
	if err != nil {
		return nil, err
	}
	switch info.ErrorCode {
	case "":
	case "NotAllowed":
		return nil, userError("You're not allowed to play this")
	case "NoCompatibleStream":
		return nil, userError("This video can't be played on this device")
	default:
		return nil, userError("Jellyfin can't play this right now (" + info.ErrorCode + ")")
	}
	if len(info.MediaSources) == 0 {
		return nil, userError("There's nothing to play")
	}
	src := info.MediaSources[0]
	var audio, sub int
	if rs != nil {
		audio, sub = rs.audio, rs.sub
	} else {
		prefs := p.trackPrefs(userID, item)
		var original string
		if prefs.OriginalAudio && p.opts.OriginalLanguage != nil {
			lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			original = p.opts.OriginalLanguage(lctx, jf, userID, item)
			cancel()
		}
		audio, sub = pickTracks(src, prefs, original)
		defAudio, defSub := intOr(src.DefaultAudioStreamIndex, -1), intOr(src.DefaultSubtitleStreamIndex, -1)
		// A transcode is made with Jellyfin's default tracks, so ask again for the chosen ones.
		if !src.SupportsDirectPlay && src.TranscodingURL != "" && (audio != defAudio || sub != defSub) {
			req.AudioStreamIndex, req.SubtitleStreamIndex = &audio, &sub
			again, err := jf.PlaybackInfo(ctx, id, req)
			if err == nil && again.ErrorCode == "" && len(again.MediaSources) > 0 {
				info, src = again, again.MediaSources[0]
			} else {
				audio, sub = defAudio, defSub
			}
		}
	}
	s := &session{
		jf: jf, userID: userID, item: item, src: src,
		playSession: info.PlaySessionID, start: start,
		audio: -1, sub: -1, speed: 1,
		tiles: map[int]image.Image{}, fetching: map[int]bool{}, skipped: map[int]bool{},
		dur: float64(item.RunTimeTicks) / 1e7,
	}
	switch {
	case src.SupportsDirectPlay:
		s.method = "DirectPlay"
		s.url = jf.StreamURL(id, src, info.PlaySessionID)
	case src.TranscodingURL != "":
		s.method = "Transcode"
		s.url = jf.ServerURL(src.TranscodingURL)
	default:
		return nil, userError("This video can't be played on this device")
	}
	s.audio, s.sub = audio, sub
	if rs != nil {
		s.speed, s.subDelay, s.audioDelay = rs.speed, rs.subDelay, rs.audioDelay
	}
	s.trick = pickTrickplay(item, src.ID)
	s.title, s.ctx = describe(item)
	s.stereoOut = p.opts.sinkChannels() == 2
	p.tuneAudio(s)
	return s, nil
}

func describe(it *jellyfin.Item) (title, context string) {
	if it.Type == "Episode" {
		parts := []string{}
		if it.SeriesName != "" {
			parts = append(parts, it.SeriesName)
		}
		if code := episodeCode(it); code != "" {
			parts = append(parts, code)
		}
		return it.Name, strings.Join(parts, " · ")
	}
	var parts []string
	if it.ProductionYear > 0 {
		parts = append(parts, strconv.Itoa(it.ProductionYear))
	}
	if it.OfficialRating != "" {
		parts = append(parts, it.OfficialRating)
	}
	return it.Name, strings.Join(parts, " · ")
}

func episodeCode(it *jellyfin.Item) string {
	var parts []string
	if it.ParentIndexNumber != nil {
		parts = append(parts, "S"+strconv.Itoa(*it.ParentIndexNumber))
	}
	if it.IndexNumber != nil {
		parts = append(parts, "E"+strconv.Itoa(*it.IndexNumber))
	}
	return strings.Join(parts, " · ")
}

// load hands the prepared session to mpv.
func (p *Player) load() {
	s := p.s
	// mpv keeps pause across files: a video paused before Back would start the next one paused.
	opts := []string{"start=" + strconv.FormatFloat(s.start, 'f', 3, 64), "pause=no"}
	if s.live {
		// A live stream starts where the broadcast is, not at its oldest segment.
		opts[0] = "start=none"
		s.osdUntil = p.opts.now().Add(osdTimeout)
	}
	if s.method == "DirectPlay" {
		if id := mpvTrackID(s.src, s.audio); id > 0 {
			opts = append(opts, "aid="+strconv.Itoa(id))
		}
		if id := mpvTrackID(s.src, s.sub); id > 0 {
			opts = append(opts, "sid="+strconv.Itoa(id))
		} else {
			opts = append(opts, "sid=no")
		}
	}
	opts = append(opts, "force-media-title="+optValue(s.title))
	// Options given to loadfile only last for this file, even when changed while it plays.
	opts = append(opts,
		"speed="+fmtFloat(s.speed),
		"sub-delay="+fmtFloat(s.subDelay),
		"audio-delay="+fmtFloat(s.audioDelay),
		"sub-scale="+fmtFloat(p.subtitleScale()))
	// Always per file, so a chain changed while this plays can't carry its gain to the next video.
	opts = append(opts, "af="+optValue(p.audioFilter(s)))
	res, err := p.command("loadfile", s.url, "replace", -1, strings.Join(opts, ","))
	if err != nil {
		p.fail("The player couldn't open this video")
		return
	}
	var r struct {
		EntryID int64 `json:"playlist_entry_id"`
	}
	_ = json.Unmarshal(res, &r)
	s.entryID = r.EntryID
	if s.live {
		p.tuning = s.item.ID
		p.redraw()
		return
	}
	go p.fetchExtras(s)
}

// nightFilter is Night mode: a gentle compressor that softens loud scenes by
// up to a third above -26 dBFS and lifts everything 6 dB, so dialogue and
// explosions end up closer together.
const nightFilter = "acompressor=threshold=0.05:ratio=3:attack=10:release=300:knee=4:makeup=2"

// limiter keeps boosted audio from clipping. It only acts on peaks.
const limiter = "alimiter=limit=0.94:attack=5:release=80:level=disabled"

// gainFilter is the label of our lavfi filter in mpv's af chain, so its gain
// can change without rebuilding the chain (which would drop a little audio).
const gainFilter = "picouch"

func (p *Player) levelVolume() bool {
	return p.opts.Settings != nil && p.opts.Settings.LevelVolume()
}

func (p *Player) nightMode() bool {
	return p.opts.Settings != nil && p.opts.Settings.NightMode()
}

// tuneAudio works out the gain and mixing for the session's audio track.
func (p *Player) tuneAudio(s *session) {
	t := loudness.Track{Item: s.item.ID, Source: s.src.ID, Audio: s.audio}
	s.gain = 0
	s.gainGen++
	if p.opts.Loudness != nil && s.audio >= 0 {
		if lufs, ok := p.opts.Loudness.Lookup(t); ok {
			s.gain = loudness.Gain(lufs)
		} else {
			p.opts.Loudness.Measure(t)
		}
	}
	s.downmix = s.stereoOut && audioChannels(s.src, s.audio) > 2
}

func audioChannels(src jellyfin.MediaSource, index int) int {
	for _, st := range src.MediaStreams {
		if st.Index == index && st.Type == "Audio" {
			return st.Channels
		}
	}
	return 0
}

// audioFilter is mpv's af chain for the session: mixing surround down to
// stereo with clear dialogue, the fixed gain from the track's measured
// loudness, Night mode, and a limiter whenever any of those raise the level.
func (p *Player) audioFilter(s *session) string {
	var chain, graph []string
	if s.downmix {
		chain = append(chain, "format=channels=stereo")
	}
	level, night := p.levelVolume(), p.nightMode()
	if level {
		graph = append(graph, "volume=volume="+gainArg(s.gain)+":precision=float")
	}
	if night {
		graph = append(graph, nightFilter)
	}
	if level || night {
		graph = append(graph, limiter)
		chain = append(chain, "@"+gainFilter+":lavfi=["+strings.Join(graph, ",")+"]")
	}
	return strings.Join(chain, ",")
}

func gainArg(db float64) string { return strconv.FormatFloat(db, 'f', 2, 64) + "dB" }

// LoudnessMeasured applies a measurement that arrived while its track is
// playing, easing the volume to the new level over a couple of seconds.
func (p *Player) LoudnessMeasured(t loudness.Track, lufs float64) {
	p.post(func() {
		s := p.s
		if s == nil || s.item.ID != t.Item || s.src.ID != t.Source || s.audio != t.Audio {
			return
		}
		from, to := s.gain, loudness.Gain(lufs)
		s.gain = to
		s.gainGen++
		gen := s.gainGen
		if !p.levelVolume() || math.Abs(to-from) < 0.1 {
			return
		}
		go func() {
			const steps = 20
			for i := 1; i <= steps; i++ {
				time.Sleep(100 * time.Millisecond)
				v := from + (to-from)*float64(i)/steps
				p.post(func() {
					if p.s == s && s.gainGen == gen && p.levelVolume() {
						_, _ = p.command("af-command", gainFilter, "volume", gainArg(v), "volume")
					}
				})
			}
		}()
	})
}

// defaultSinkChannels asks PipeWire how many channels the sound output has.
func defaultSinkChannels() int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wpctl", "inspect", "@DEFAULT_AUDIO_SINK@").Output()
	if err != nil {
		return 0
	}
	m := sinkChannelsRe.FindSubmatch(out)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

var sinkChannelsRe = regexp.MustCompile(`audio\.channels = "(\d+)"`)

func (p *Player) subtitleScale() float64 {
	if p.opts.Settings == nil {
		return 1
	}
	return subtitleScale(p.opts.Settings.SubtitleSize())
}

// ApplySettings applies changed device settings to the video that is playing.
func (p *Player) ApplySettings() {
	p.post(func() {
		if p.s == nil {
			return
		}
		p.applyAudioFilter()
		_, _ = p.command("set_property", "sub-scale", p.subtitleScale())
	})
}

func (p *Player) applyAudioFilter() {
	_, _ = p.command("set_property", "af", p.audioFilter(p.s))
}

func fmtFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// optValue quotes a loadfile option value so commas can't split it.
func optValue(v string) string {
	return "%" + strconv.Itoa(len(v)) + "%" + v
}

// fetchExtras loads what playback can start without: segments and Up Next.
func (p *Player) fetchExtras(s *session) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	segs, err := s.jf.Segments(ctx, s.item.ID)
	if err != nil {
		p.opts.Log.Debug("no media segments", "err", err)
	}
	var next *jellyfin.Item
	var img image.Image
	if s.item.Type == "Episode" && s.item.SeriesID != "" {
		next, err = s.jf.NextEpisode(ctx, s.userID, s.item.SeriesID, s.item.ID)
		if next != nil && p.opts.Loudness != nil {
			p.opts.Loudness.Prefetch(next.ID)
		}
		if err != nil {
			p.opts.Log.Debug("no next episode", "err", err)
		}
		if next != nil {
			if data, err := s.jf.ImageJPEG(ctx, next.ID, "Primary", 480, 270); err == nil {
				img, _ = decodeJPEG(data)
			}
		}
	}
	p.post(func() {
		s.segments, s.next, s.nextImage = segs, next, img
	})
}

// endSession reports the end of playback to Jellyfin and clears the OSD.
func (p *Player) endSession(s *session, failed bool) {
	p.expireCarried()
	if s.loaded {
		r := p.reportBody(s)
		r.Failed = failed
		p.report(func(ctx context.Context) error { return s.jf.ReportStopped(ctx, r) })
		// Jellyfin has the resume point only now; screens that refreshed when
		// playback went idle (Home, say) fetch it again.
		p.report(func(context.Context) error {
			if p.opts.Hub != nil {
				p.opts.Hub.Publish(events.Event{Type: "progress"})
			}
			return nil
		})
	}
	if s.method == "Transcode" {
		id := s.playSession
		p.report(func(ctx context.Context) error { return s.jf.StopEncoding(ctx, id) })
	}
	p.clearOSD()
}

func (p *Player) stop() {
	p.gen++
	p.tuning = ""
	last := p.State().ItemID
	if s := p.s; s != nil {
		p.endSession(s, false)
		p.s = nil
	}
	if p.conn() != nil {
		_, _ = p.command("stop")
	}
	p.setState(State{State: "idle", ItemID: last})
}

func (p *Player) fail(msg string) {
	p.gen++
	last := p.State().ItemID
	if s := p.s; s != nil {
		p.endSession(s, true)
		p.s = nil
	}
	if p.conn() != nil {
		_, _ = p.command("stop")
	}
	p.setState(State{State: "error", ItemID: last, Error: msg})
}

type userError string

func (e userError) Error() string { return string(e) }

func friendlyError(err error) string {
	var ue userError
	if errors.As(err, &ue) {
		return string(ue)
	}
	if jellyfin.IsUnauthorized(err) {
		return "Jellyfin signed this profile out. Choose the profile again."
	}
	var api *jellyfin.APIError
	if errors.As(err, &api) {
		return "Jellyfin couldn't start this video"
	}
	if strings.Contains(err.Error(), "mpv") {
		return "The video player couldn't start"
	}
	return "Couldn't reach Jellyfin"
}

// --- mpv events ------------------------------------------------------------

func (p *Player) onEvent(ev mpv.Event) {
	s := p.s
	switch ev.Event {
	case "property-change":
		p.onProperty(ev)
	case "client-message":
		if len(ev.Args) == 2 && ev.Args[0] == "picouch-key" {
			p.key(ev.Args[1])
		}
	case "start-file":
		if s != nil && ev.EntryID == s.entryID {
			s.started = true
		}
	case "file-loaded":
		if s == nil || !s.started || s.loaded {
			return
		}
		s.loaded = true
		s.loadedAt = p.opts.now()
		s.pos = s.start
		s.osdUntil = p.opts.now().Add(osdTimeout)
		p.zapTries = 0
		p.publishPlaying()
		r := p.reportBody(s)
		p.report(func(ctx context.Context) error { return s.jf.ReportStart(ctx, r) })
		s.lastReport = p.opts.now()
		if url, ok := externalSub(s.src, s.sub, s.method == "DirectPlay"); ok {
			p.addExternalSub(url)
		}
		p.redraw()
	case "end-file":
		if s == nil || ev.EntryID != s.entryID {
			return
		}
		switch ev.Reason {
		case "eof":
			p.onEOF()
		case "error":
			p.opts.Log.Warn("playback failed", "item", s.item.ID, "err", ev.FileError)
			if s.live {
				p.endSession(s, true)
				p.s = nil
				if p.skipChannel(s.jf, s.userID, s.item.ID) {
					return
				}
				p.fail(s.item.Name + " isn't available right now")
				return
			}
			p.fail("This video couldn't be played")
		}
	}
}

func (p *Player) onProperty(ev mpv.Event) {
	s := p.s
	switch ev.Name {
	case "osd-dimensions":
		var d struct{ W, H float64 }
		if json.Unmarshal(ev.Data, &d) == nil && d.W > 0 && d.H > 0 && (d.W != p.osdW || d.H != p.osdH) {
			p.osdW, p.osdH = d.W, d.H
			p.overlays = map[int]string{}
			p.removeOverlays()
			p.redraw()
		}
	case "pause":
		if s == nil {
			return
		}
		var v bool
		_ = json.Unmarshal(ev.Data, &v)
		if v == s.paused {
			return
		}
		s.paused = v
		if s.loaded {
			s.motion.pulseAt, s.motion.pulsePaused = p.opts.now(), v
			p.publishPlaying()
			name := "Unpause"
			if v {
				name = "Pause"
			}
			p.reportProgress(name)
			p.redraw()
		}
	case "duration":
		if s == nil {
			return
		}
		var v float64
		if json.Unmarshal(ev.Data, &v) == nil && v > 0 && !s.live {
			s.dur = v
		}
	case "paused-for-cache":
		if s == nil {
			return
		}
		var v bool
		_ = json.Unmarshal(ev.Data, &v)
		s.buffering = v
		p.redraw()
	}
}

func (p *Player) publishPlaying() {
	s := p.s
	st := "playing"
	if s.paused {
		st = "paused"
	}
	it := s.item
	ps := State{State: st, ItemID: it.ID, Title: s.title, Type: it.Type, Position: s.pos, Duration: s.dur}
	if s.live {
		ps.Channel, ps.Position = it.Name, 0
	}
	if it.Type == "Episode" {
		ps.Series = it.SeriesName
		if it.ParentIndexNumber != nil {
			ps.Season = *it.ParentIndexNumber
		}
		if it.IndexNumber != nil {
			ps.Episode = *it.IndexNumber
		}
	}
	p.setState(ps)
}

func (p *Player) onEOF() {
	s := p.s
	if s.next != nil && !s.upNextClosed {
		p.playNext()
		return
	}
	p.stop()
}

func (p *Player) playNext() {
	s := p.s
	p.begin(s.jf, s.userID, s.next.ID, false, nil)
}

// --- periodic work ---------------------------------------------------------

// Sometimes sway never puts mpv's new window on screen: the sound plays over a
// still "Starting…" screen. mpv can tell, as its window then isn't on any display.
var (
	videoShownWait = 1500 * time.Millisecond
	videoWatchFor  = 15 * time.Second
	maxVideoResets = 3
)

// checkVideoShown rebuilds mpv's video output when its picture isn't on screen.
func (p *Player) checkVideoShown(s *session, now time.Time) {
	c := p.conn()
	if c == nil || s.shown {
		return
	}
	ctx, cancel := p.cmdCtx()
	defer cancel()
	if s.restoreVid != nil {
		_, _ = c.Command(ctx, "set_property", "vid", s.restoreVid)
		s.restoreVid = nil
		s.loadedAt = now
		return
	}
	waited := now.Sub(s.loadedAt)
	if waited < videoShownWait {
		return
	}
	if waited > videoWatchFor {
		s.shown = true // no video (music, say) or nothing to fix
		return
	}
	var configured bool
	if res, err := c.Command(ctx, "get_property", "vo-configured"); err != nil || json.Unmarshal(res, &configured) != nil || !configured {
		return
	}
	var displays []string
	if res, err := c.Command(ctx, "get_property", "display-names"); err != nil || json.Unmarshal(res, &displays) != nil || displays == nil {
		return
	}
	if len(displays) > 0 {
		s.shown = true
		return
	}
	if s.vidResets >= maxVideoResets {
		s.shown = true
		p.opts.Log.Warn("the video still isn't on screen; giving up")
		return
	}
	vid, err := c.Command(ctx, "get_property", "vid")
	if err != nil {
		return
	}
	s.vidResets++
	p.opts.Log.Warn("the video isn't on screen; restarting mpv's video output",
		"mpv", p.videoDiagnostics(ctx, c))
	_, _ = c.Command(ctx, "print-text", "PICOUCH: video not on screen; resetting vid")
	go logSwayTree(p.opts.Log)
	if _, err := c.Command(ctx, "set_property", "vid", "no"); err == nil {
		s.restoreVid = vid
	}
}

func (p *Player) tick() {
	s := p.s
	if s == nil || !s.loaded {
		return
	}
	now := p.opts.now()
	var pos float64
	jumped := false
	if c := p.conn(); c != nil {
		ctx, cancel := p.cmdCtx()
		if res, err := c.Command(ctx, "get_property", "time-pos"); err == nil && json.Unmarshal(res, &pos) == nil {
			expected := s.pos
			if !s.paused && !s.tickAt.IsZero() {
				expected += now.Sub(s.tickAt).Seconds()
			}
			jumped = math.Abs(pos-expected) > seekJump
			s.pos, s.tickAt = pos, now
		}
		cancel()
	}
	p.checkVideoShown(s, now)
	if jumped && !s.live {
		// Seeks (from the remote, scrubbing or Home Assistant) are news to anyone following along.
		p.publishPlaying()
	} else {
		p.smu.Lock()
		if !s.live { // a live stream's clock means nothing to anyone watching
			p.state.Position, p.state.Duration = s.pos, s.dur
		}
		p.smu.Unlock()
	}

	if s.live {
		p.updateProgramme(s, now)
	}
	if s.scrub != nil && now.Sub(s.lastScrubKey) >= scrubCommit {
		p.commitScrub()
	}
	if now.Sub(s.lastReport) >= reportInterval {
		p.reportProgress("TimeUpdate")
	}
	if p.updateUpNext() {
		return
	}
	if n := len(s.panels); n > 0 && s.panels[n-1].title == "Info" && now.Sub(s.infoAt) >= time.Second {
		p.refreshInfo()
	}
	p.redraw()
}

// upNextAt is the position where the Up Next card appears.
// outroAt is where Jellyfin says the credits start, if it knows.
func (s *session) outroAt() (float64, bool) {
	for _, seg := range s.segments {
		if seg.Type == "Outro" {
			if at := float64(seg.StartTicks) / 1e7; at > s.dur*0.5 {
				return at, true
			}
		}
	}
	return 0, false
}

func (s *session) upNextAt() float64 {
	if at, ok := s.outroAt(); ok {
		return at
	}
	if s.dur > 600 {
		return s.dur - 30
	}
	return s.dur - 15
}

// updateUpNext shows, hides and fires the Up Next countdown. It reports
// whether the next episode was started.
func (p *Player) updateUpNext() bool {
	s := p.s
	if s.next == nil || s.upNextClosed || s.dur <= 0 {
		s.upNextFrom = 0
		return false
	}
	at := s.upNextAt()
	switch {
	case s.pos < at-1:
		s.upNextFrom = 0
	case s.upNextFrom == 0 && s.pos >= at:
		s.upNextFrom = s.pos
		s.upNextFocus = upNextPlay
	}
	if s.upNextFrom > 0 && s.scrub == nil && len(s.panels) == 0 && s.pos >= s.upNextDeadline()-0.25 && s.upNextDeadline() < s.dur-0.5 {
		p.playNext()
		return true
	}
	return false
}

// upNextDeadline is when the next episode starts. Over known credits that is a
// short countdown; without them the episode plays to its end, since the last
// seconds may still be the show (a scene after the credits).
func (s *session) upNextDeadline() float64 {
	if _, ok := s.outroAt(); !ok {
		return s.dur
	}
	return math.Min(s.upNextFrom+upNextCountdown, s.dur)
}

// skipSegment returns the segment the viewer can skip right now.
func (s *session) skipSegment() (int, string) {
	for i, seg := range s.segments {
		label := ""
		switch seg.Type {
		case "Intro":
			label = "Skip Intro"
		case "Recap":
			label = "Skip Recap"
		case "Preview":
			label = "Skip Preview"
		case "Commercial":
			label = "Skip Ad"
		case "Outro":
			if s.next == nil {
				label = "Skip Credits"
			}
		}
		start, end := float64(seg.StartTicks)/1e7, float64(seg.EndTicks)/1e7
		if label != "" && !s.skipped[i] && s.pos >= start && s.pos < end-1 {
			return i, label
		}
	}
	return -1, ""
}

// --- reporting -------------------------------------------------------------

func (p *Player) reportBody(s *session) jellyfin.PlaybackReport {
	r := jellyfin.PlaybackReport{
		ItemID:        s.item.ID,
		MediaSourceID: s.src.ID,
		PlaySessionID: s.playSession,
		LiveStreamID:  s.src.LiveStreamID,
		PositionTicks: int64(s.pos * 1e7),
		IsPaused:      s.paused,
		CanSeek:       !s.live,
		PlayMethod:    s.method,
	}
	if s.live {
		r.PositionTicks = 0
	}
	sub := s.sub
	r.SubtitleStreamIndex = &sub
	if s.audio >= 0 {
		audio := s.audio
		r.AudioStreamIndex = &audio
	}
	return r
}

func (p *Player) reportProgress(event string) {
	s := p.s
	if s == nil || !s.loaded {
		return
	}
	r := p.reportBody(s)
	r.EventName = event
	s.lastReport = p.opts.now()
	p.report(func(ctx context.Context) error { return s.jf.ReportProgress(ctx, r) })
}

func (p *Player) report(f func(context.Context) error) {
	select {
	case p.reports <- f:
	default:
		p.opts.Log.Warn("dropping a Jellyfin playback report")
	}
}

// flushReports returns a channel that closes once every report queued so far has been sent.
func (p *Player) flushReports() <-chan struct{} {
	done := make(chan struct{})
	p.report(func(context.Context) error { close(done); return nil })
	return done
}

// reporter sends reports one at a time so Jellyfin sees them in order.
func (p *Player) reporter() {
	for f := range p.reports {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := f(ctx); err != nil {
			p.opts.Log.Warn("playback report failed", "err", err)
		}
		cancel()
	}
}

func (p *Player) publishHome() {
	if p.opts.Hub != nil {
		p.opts.Hub.Publish(events.Event{Type: "input", Key: "home"})
	}
}

func (p *Player) togglePause() {
	s := p.s
	_, _ = p.command("set_property", "pause", !s.paused)
	s.osdUntil = p.opts.now().Add(osdTimeout)
}

func (p *Player) seek(to float64) {
	s := p.s
	if s.live {
		return
	}
	to = math.Max(0, to)
	if s.dur > 0 {
		to = math.Min(to, s.dur)
	}
	_, _ = p.command("seek", to, "absolute")
	s.pos = to
	s.lastReport = time.Time{} // report the new position on the next tick
}

func (p *Player) scrubBy(dir float64) {
	s := p.s
	now := p.opts.now()
	if s.scrub == nil {
		v := s.pos
		s.scrub = &v
		s.scrubPresses = 0
	}
	if now.Sub(s.lastScrubKey) > 700*time.Millisecond {
		s.scrubPresses = 0
	}
	s.scrubPresses++
	s.lastScrubKey = now
	v := *s.scrub + dir*scrubStep(s.scrubPresses)
	v = math.Max(0, v)
	if s.dur > 0 {
		v = math.Min(v, math.Max(0, s.dur-1))
	}
	s.scrub = &v
}

// scrubStep accelerates while a direction is held or pressed repeatedly.
func scrubStep(presses int) float64 {
	switch {
	case presses > 12:
		return 60
	case presses > 4:
		return 30
	default:
		return 10
	}
}

func (p *Player) commitScrub() {
	s := p.s
	to := *s.scrub
	s.scrub = nil
	p.seek(to)
	s.osdUntil = p.opts.now().Add(osdTimeout)
}

func (p *Player) flash(msg string) {
	s := p.s
	now := p.opts.now()
	if !now.Before(s.msgUntil) {
		s.motion.msgAt = now
	}
	s.msg, s.msgUntil = msg, now.Add(2500*time.Millisecond)
}

func (p *Player) setAudio(t track) {
	s := p.s
	if t.Index == s.audio {
		return
	}
	s.audio = t.Index
	p.carryTracks(s)
	p.flash("Audio: " + t.Label)
	if s.method != "DirectPlay" {
		p.restart()
		return
	}
	if id := mpvTrackID(s.src, t.Index); id > 0 {
		_, _ = p.command("set_property", "aid", id)
	}
	p.tuneAudio(s)
	p.applyAudioFilter()
	p.reportProgress("AudioTrackChange")
}

func (p *Player) setSub(t track) {
	s := p.s
	if t.Index == s.sub {
		return
	}
	s.sub = t.Index
	p.carryTracks(s)
	if t.Index < 0 {
		p.flash("Subtitles off")
		_, _ = p.command("set_property", "sid", "no")
		p.reportProgress("SubtitleTrackChange")
		return
	}
	p.flash("Subtitles: " + t.Label)
	direct := s.method == "DirectPlay"
	switch url, ext := externalSub(s.src, t.Index, direct); {
	case ext:
		p.addExternalSub(url)
	case direct:
		if id := mpvTrackID(s.src, t.Index); id > 0 {
			_, _ = p.command("set_property", "sid", id)
		}
	default:
		p.restart()
		return
	}
	p.reportProgress("SubtitleTrackChange")
}

// restart reopens a transcode with new stream choices at the current position.
func (p *Player) restart() {
	s := p.s
	rs := &restart{at: s.pos, audio: s.audio, sub: s.sub, speed: s.speed, subDelay: s.subDelay, audioDelay: s.audioDelay}
	p.begin(s.jf, s.userID, s.item.ID, false, rs)
}

// addExternalSub selects a subtitle file, loading it into mpv the first time.
func (p *Player) addExternalSub(rel string) {
	s := p.s
	url := s.jf.ServerURL(rel)
	c := p.conn()
	if c == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var tracks []struct {
			ID       int    `json:"id"`
			Type     string `json:"type"`
			External string `json:"external-filename"`
		}
		if res, err := c.Command(ctx, "get_property", "track-list"); err == nil {
			_ = json.Unmarshal(res, &tracks)
		}
		for _, t := range tracks {
			if t.Type == "sub" && t.External == url {
				_, _ = c.Command(ctx, "set_property", "sid", t.ID)
				return
			}
		}
		if _, err := c.Command(ctx, "sub-add", url, "select"); err != nil {
			p.opts.Log.Warn("cannot load subtitles", "err", err)
		}
	}()
}

// --- drawing ---------------------------------------------------------------

func (p *Player) view() view {
	s := p.s
	now := p.opts.now()
	shown := s.controlsShown(now)
	v := view{
		Title: s.title, Context: s.ctx,
		Pos: s.pos, Dur: s.dur, Paused: s.paused, Loading: s.buffering,
		ShowBar: shown,
		Scrub:   s.scrub, Now: now,
		Control: -1,
	}
	if p.opts.Accent != nil {
		v.Accent = p.opts.Accent()
	}
	if s.live {
		v.Live = liveBanner(s.programs, now)
		v.Loading = s.buffering || !s.loaded
	}
	if _, label := s.skipSegment(); label != "" {
		v.Skip = label
		v.SkipFocused = !(shown && s.focus == focusRow)
	}
	if s.upNextFrom > 0 && s.next != nil {
		title, _ := describe(s.next)
		secs := int(math.Ceil(s.upNextDeadline() - s.pos))
		u := &upNextView{Title: title, Context: episodeCode(s.next), Seconds: max(secs, 0), Image: s.nextImage != nil, Focus: -1}
		if span := s.upNextDeadline() - s.upNextFrom; span > 0 {
			u.Progress = math.Max(0, math.Min(1, (s.pos-s.upNextFrom)/span))
		}
		if s.upNextFocused(now) {
			u.Focus = s.upNextFocus
		}
		v.UpNext = u
	}
	if n := len(s.panels); n > 0 {
		pn := s.panels[n-1]
		pv := &panelView{Title: pn.title, Items: pn.items(), Row: pn.row}
		var path []string
		for _, q := range s.panels[:n-1] {
			path = append(path, q.title)
		}
		pv.Path = strings.Join(path, " › ")
		if pn.row >= 0 && pn.row < len(pv.Items) {
			pv.Hint = pv.Items[pn.row].hint
		}
		v.Panel = pv
	}
	if now.Before(s.msgUntil) {
		v.Message = s.msg
	}
	v.animating = s.animate(&v, shown || s.scrub != nil, now)
	// The row stays drawn while the bar fades out.
	if s.scrub == nil && (shown || v.Bar > 0) {
		for _, c := range s.controls() {
			v.Controls = append(v.Controls, c.label)
		}
		if shown && s.focus == focusRow {
			v.Control = max(0, min(s.control, len(v.Controls)-1))
		}
	}
	if s.scrub != nil && s.trick != nil {
		tile, _ := s.trick.locate(*s.scrub)
		_, v.Thumb = s.tiles[tile]
		if !v.Thumb {
			p.fetchTile(s, tile)
		}
	}
	return v
}

func (p *Player) redraw() {
	s := p.s
	if s == nil || (!s.loaded && !s.live) || p.conn() == nil {
		return
	}
	v := p.view()
	if v.animating && p.frame == nil {
		p.frame = time.After(frameInterval)
	}
	ass, lay := render(v)
	if ass != p.lastASS {
		p.lastASS = ass
		if ass == "" {
			_, _ = p.command("osd-overlay", 1, "none", "")
		} else {
			_, _ = p.command("osd-overlay", 1, "ass-events", ass, canvasW, canvasH, 0, false)
		}
	}
	p.placeThumb(s, lay.Thumb)
	p.placeUpNext(s, lay.UpNext)
}

func (p *Player) scale() (float64, float64) {
	if p.osdW <= 0 || p.osdH <= 0 {
		return 1, 1
	}
	return p.osdW / canvasW, p.osdH / canvasH
}

func (p *Player) placeThumb(s *session, r *rect) {
	if r == nil || s.scrub == nil || s.trick == nil {
		p.removeOverlay(overlayThumb)
		return
	}
	tile, crop := s.trick.locate(*s.scrub)
	img := s.tiles[tile]
	if img == nil {
		p.removeOverlay(overlayThumb)
		return
	}
	crop = crop.Add(img.Bounds().Min).Intersect(img.Bounds())
	key := fmt.Sprintf("%s/%d/%v/%v/%.0fx%.0f", s.item.ID, tile, crop, *r, p.osdW, p.osdH)
	p.placeImage(overlayThumb, key, img, crop, *r, 10)
}

func (p *Player) placeUpNext(s *session, r *rect) {
	if r == nil || s.nextImage == nil {
		p.removeOverlay(overlayUpNext)
		return
	}
	key := fmt.Sprintf("%s/%v/%.0fx%.0f", s.next.ID, *r, p.osdW, p.osdH)
	p.placeImage(overlayUpNext, key, s.nextImage, s.nextImage.Bounds(), *r, 12)
}

func (p *Player) placeImage(id int, key string, img image.Image, crop image.Rectangle, r rect, radius float64) {
	if p.overlays[id] == key {
		return
	}
	sx, sy := p.scale()
	w, h := int(math.Round(r.W*sx)), int(math.Round(r.H*sy))
	if w <= 0 || h <= 0 {
		return
	}
	bm := toBitmap(img, crop, w, h, radius*sx)
	path, err := writeBitmap(filepath.Join(p.opts.RuntimeDir, "picouch"), id, bm)
	if err != nil {
		p.opts.Log.Warn("cannot write overlay", "err", err)
		return
	}
	x, y := int(math.Round(r.X*sx)), int(math.Round(r.Y*sy))
	if _, err := p.command("overlay-add", id, x, y, path, 0, "bgra", w, h, w*4); err == nil {
		p.overlays[id] = key
	}
}

func (p *Player) removeOverlay(id int) {
	if _, ok := p.overlays[id]; !ok {
		return
	}
	delete(p.overlays, id)
	_, _ = p.command("overlay-remove", id)
}

func (p *Player) removeOverlays() {
	for _, id := range []int{overlayThumb, overlayUpNext} {
		_, _ = p.command("overlay-remove", id)
	}
}

func (p *Player) clearOSD() {
	if p.conn() == nil {
		return
	}
	if p.lastASS != "" {
		_, _ = p.command("osd-overlay", 1, "none", "")
		p.lastASS = ""
	}
	p.removeOverlay(overlayThumb)
	p.removeOverlay(overlayUpNext)
}

const maxTiles = 4

func (p *Player) fetchTile(s *session, tile int) {
	if s.fetching[tile] {
		return
	}
	s.fetching[tile] = true
	info := s.trick.Info
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		data, err := s.jf.TrickplayTile(ctx, s.item.ID, s.src.ID, info.Width, tile)
		var img image.Image
		if err == nil {
			img, err = decodeJPEG(data)
		}
		p.post(func() {
			if err != nil {
				// Leave it marked as fetching so a broken tile isn't retried every tick.
				p.opts.Log.Debug("trickplay tile failed", "tile", tile, "err", err)
				return
			}
			delete(s.fetching, tile)
			if len(s.tiles) >= maxTiles {
				for k := range s.tiles {
					delete(s.tiles, k)
					break
				}
			}
			s.tiles[tile] = img
			if p.s == s {
				p.redraw()
			}
		})
	}()
}
