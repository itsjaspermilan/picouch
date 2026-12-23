package player

import (
	"context"
	"image"
	"strings"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// Live TV plays a channel's own stream straight from its source: asking
// Jellyfin to open the stream first takes several seconds per channel change.
// Up and Down (or the remote's channel and skip buttons) change channel, and a
// channel that won't play is skipped.

const (
	lineupTTL      = 10 * time.Minute
	programsTTL    = 15 * time.Minute
	programsRetry  = time.Minute
	maxZapSkips    = 5
	guideLookahead = 6 * time.Hour
)

type lineup struct {
	user     string
	at       time.Time
	channels []jellyfin.Item
}

// channels returns the user's channels in number order, from a short-lived cache.
func (p *Player) channels(ctx context.Context, jf *jellyfin.Client, userID string) ([]jellyfin.Item, error) {
	p.lmu.Lock()
	l := p.lineup
	p.lmu.Unlock()
	if l.user == userID && p.opts.now().Sub(l.at) < lineupTTL && len(l.channels) > 0 {
		return l.channels, nil
	}
	chs, err := jf.LiveChannels(ctx, userID)
	if err != nil {
		return nil, err
	}
	p.lmu.Lock()
	p.lineup = lineup{user: userID, at: p.opts.now(), channels: chs}
	p.lmu.Unlock()
	return chs, nil
}

func (p *Player) cachedChannels(userID string) []jellyfin.Item {
	p.lmu.Lock()
	defer p.lmu.Unlock()
	if p.lineup.user != userID {
		return nil
	}
	return p.lineup.channels
}

func (p *Player) prepareLive(ctx context.Context, jf *jellyfin.Client, userID string, item *jellyfin.Item) (*session, error) {
	req := jellyfin.PlaybackInfoRequest{
		UserID:               userID,
		MaxStreamingBitrate:  maxBitrate,
		DeviceProfile:        jellyfin.PiProfile(maxBitrate),
		EnableDirectPlay:     true,
		EnableDirectStream:   true,
		EnableTranscoding:    true,
		AllowVideoStreamCopy: true,
		AllowAudioStreamCopy: true,
	}
	info, err := jf.PlaybackInfo(ctx, item.ID, req)
	if err != nil {
		return nil, err
	}
	if info.ErrorCode != "" || len(info.MediaSources) == 0 {
		return nil, userError(item.Name + " isn't available right now")
	}
	src := info.MediaSources[0]
	s := &session{
		jf: jf, userID: userID, item: item, src: src, playSession: info.PlaySessionID,
		audio: -1, sub: -1, speed: 1, live: true,
		tiles: map[int]image.Image{}, fetching: map[int]bool{}, skipped: map[int]bool{},
	}
	if isWebURL(src.Path) {
		s.method, s.url = "DirectPlay", src.Path
	} else {
		// A tuner Jellyfin has to open itself (an antenna, say): play its copy.
		req.AutoOpenLiveStream = true
		if info, err = jf.PlaybackInfo(ctx, item.ID, req); err != nil {
			return nil, err
		}
		if len(info.MediaSources) == 0 || info.MediaSources[0].TranscodingURL == "" {
			return nil, userError(item.Name + " isn't available right now")
		}
		s.src, s.playSession = info.MediaSources[0], info.PlaySessionID
		s.method, s.url = "Transcode", jf.ServerURL(s.src.TranscodingURL)
	}
	if _, err := p.channels(ctx, jf, userID); err != nil {
		p.opts.Log.Debug("no channel lineup", "err", err)
	}
	s.programs, _ = fetchPrograms(ctx, jf, userID, item.ID, p.opts.now())
	s.programsAt = p.opts.now()
	s.title, s.ctx = describeLive(item, s.programs, p.opts.now())
	s.stereoOut = p.opts.sinkChannels() == 2
	p.tuneAudio(s)
	return s, nil
}

func isWebURL(u string) bool {
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func fetchPrograms(ctx context.Context, jf *jellyfin.Client, userID, channelID string, now time.Time) ([]jellyfin.Item, error) {
	progs, err := jf.Programs(ctx, userID, []string{channelID}, now, now.Add(guideLookahead))
	if len(progs) > 4 {
		progs = progs[:4]
	}
	return progs, err
}

// onNow returns the programme airing at now and the one after it, if the guide knows them.
func onNow(progs []jellyfin.Item, now time.Time) (cur, next *jellyfin.Item) {
	for i := range progs {
		start, ok1 := jellyfin.ParseTime(progs[i].StartDate)
		end, ok2 := jellyfin.ParseTime(progs[i].EndDate)
		if !ok1 || !ok2 || !end.After(now) {
			continue
		}
		if start.After(now) {
			if cur == nil && next == nil {
				next = &progs[i]
			}
			break
		}
		cur = &progs[i]
		if i+1 < len(progs) {
			next = &progs[i+1]
		}
		break
	}
	return cur, next
}

// describeLive titles a channel by what's on, with the channel underneath.
func describeLive(ch *jellyfin.Item, progs []jellyfin.Item, now time.Time) (title, context string) {
	context = ch.Name
	if ch.ChannelNumber != "" {
		context = ch.ChannelNumber + "  " + ch.Name
	}
	if cur, _ := onNow(progs, now); cur != nil {
		title = cur.Name
		if cur.EpisodeTitle != "" && cur.EpisodeTitle != cur.Name {
			title += " · " + cur.EpisodeTitle
		}
		return title, context
	}
	return ch.Name, context
}

// updateProgramme moves the title on when a programme ends, and keeps the guide fresh.
func (p *Player) updateProgramme(s *session, now time.Time) {
	title, ctx := describeLive(s.item, s.programs, now)
	if title != s.title || ctx != s.ctx {
		s.title, s.ctx = title, ctx
		p.publishPlaying()
	}
	cur, next := onNow(s.programs, now)
	stale := now.Sub(s.programsAt) > programsTTL || (cur == nil || next == nil) && now.Sub(s.programsAt) > programsRetry
	if !stale || s.fetchingPrograms {
		return
	}
	s.fetchingPrograms = true
	jf, userID, id := s.jf, s.userID, s.item.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		progs, err := fetchPrograms(ctx, jf, userID, id, now)
		p.post(func() {
			s.fetchingPrograms = false
			s.programsAt = p.opts.now()
			if err == nil {
				s.programs = progs
			}
		})
	}()
}

// zap changes channel: dir is +1 for the next channel up, -1 for down.
func (p *Player) zap(dir int) {
	s := p.s
	if s == nil {
		return
	}
	p.zapDir, p.zapTries = dir, 0
	if !p.zapFrom(s.jf, s.userID, s.item.ID, dir) {
		p.flash("No other channels")
		p.redraw()
	}
}

func (p *Player) zapFrom(jf *jellyfin.Client, userID, id string, dir int) bool {
	chs := p.cachedChannels(userID)
	at := -1
	for i := range chs {
		if chs[i].ID == id {
			at = i
			break
		}
	}
	if at < 0 || len(chs) < 2 {
		return false
	}
	next := chs[(at+dir+len(chs))%len(chs)]
	p.begin(jf, userID, next.ID, false, nil)
	p.tuning = next.ID
	return true
}

// skipChannel moves past a channel that won't play while changing channels.
// It reports whether it did.
func (p *Player) skipChannel(jf *jellyfin.Client, userID, id string) bool {
	if p.zapDir == 0 || p.zapTries >= maxZapSkips {
		return false
	}
	p.zapTries++
	p.opts.Log.Info("skipping a channel that won't play", "channel", id)
	return p.zapFrom(jf, userID, id, p.zapDir)
}

// liveKey handles a key while a channel tunes (there's no session yet, or it
// hasn't loaded): only changing channel and leaving make sense.
func (p *Player) liveKey(k string) bool {
	dir := zapKeys[k]
	if dir == 0 || p.tuning == "" {
		return false
	}
	jf, userID, err := p.opts.Client()
	if err != nil {
		return false
	}
	p.zapDir, p.zapTries = dir, 0
	return p.zapFrom(jf, userID, p.tuning, dir)
}

// zapKeys are the keys that change channel, and which way.
var zapKeys = map[string]int{"up": 1, "next": 1, "down": -1, "previous": -1}

func liveBanner(progs []jellyfin.Item, now time.Time) *liveView {
	lv := &liveView{}
	cur, next := onNow(progs, now)
	if cur != nil {
		lv.Start, _ = jellyfin.ParseTime(cur.StartDate)
		lv.End, _ = jellyfin.ParseTime(cur.EndDate)
	}
	if next != nil {
		if at, ok := jellyfin.ParseTime(next.StartDate); ok {
			lv.Next = at.Local().Format("3:04 PM") + "  " + next.Name
		}
	}
	return lv
}
