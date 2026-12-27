package player

import (
	"strings"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// TrackPrefs are a profile's choices for the audio and subtitles a video starts with.
type TrackPrefs struct {
	// OriginalAudio plays the language the title was made in when the video has it.
	OriginalAudio bool
	// AudioLanguage is an ISO 639-2 code used otherwise; when the video doesn't have
	// it either (or it's ""), the track Jellyfin marks as the default plays.
	AudioLanguage string
	// Subtitles shows subtitles in SubtitleLanguage. Without them, only forced subtitles in
	// the audio's language show (signs and foreign dialogue).
	Subtitles        bool
	SubtitleLanguage string
}

// langAliases maps ISO 639-1 and 639-2/T codes to the 639-2/B codes Jellyfin mostly uses.
var langAliases = map[string]string{
	"en": "eng", "ta": "tam", "hi": "hin", "te": "tel", "ml": "mal", "kn": "kan",
	"es": "spa", "fr": "fre", "fra": "fre", "de": "ger", "deu": "ger", "it": "ita",
	"pt": "por", "ja": "jpn", "ko": "kor", "zh": "chi", "zho": "chi", "ru": "rus", "ar": "ara",
	"cn": "chi", // TMDB's code for Cantonese
	"nl": "dut", "nld": "dut", "sv": "swe", "da": "dan", "no": "nor", "nb": "nor", "fi": "fin",
	"pl": "pol", "cs": "cze", "ces": "cze", "el": "gre", "ell": "gre", "hu": "hun", "tr": "tur",
	"uk": "ukr", "he": "heb", "fa": "per", "fas": "per", "th": "tha", "vi": "vie", "id": "ind",
	"bn": "ben", "mr": "mar", "pa": "pan", "ur": "urd", "gu": "guj", "si": "sin",
}

// langKey normalises a stream language ("en", "en-US", "ENG") for comparison.
func langKey(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	l, _, _ = strings.Cut(l, "-")
	l, _, _ = strings.Cut(l, "_")
	if a, ok := langAliases[l]; ok {
		return a
	}
	return l
}

func isCommentary(s jellyfin.MediaStream) bool {
	return strings.Contains(strings.ToLower(s.Title+" "+s.DisplayTitle), "commentary")
}

// best returns the index of the stream of kind in lang with the lowest rank
// (the first one on a tie), or -1 if none is in that language.
func best(src jellyfin.MediaSource, kind, lang string, rank func(jellyfin.MediaStream) int) int {
	found, bestRank := -1, 0
	for _, s := range src.MediaStreams {
		if s.Type != kind || langKey(s.Language) != lang {
			continue
		}
		if r := rank(s); found == -1 || r < bestRank {
			found, bestRank = s.Index, r
		}
	}
	return found
}

// pickTracks chooses the audio and subtitle streams (-1 for none) a video starts with.
// original is the language the title was made in ("" if unknown).
func pickTracks(src jellyfin.MediaSource, prefs TrackPrefs, original string) (audio, sub int) {
	audio = -1
	if src.DefaultAudioStreamIndex != nil {
		audio = *src.DefaultAudioStreamIndex
	} else if a := tracksOf(src, "Audio"); len(a) > 0 {
		audio = a[0].Index
	}
	if !prefs.OriginalAudio {
		original = ""
	}
	for _, lang := range []string{original, prefs.AudioLanguage} {
		if lang == "" {
			continue
		}
		if i := best(src, "Audio", langKey(lang), func(s jellyfin.MediaStream) int {
			r := 0
			if isCommentary(s) {
				r += 2
			}
			if !s.IsDefault {
				r++
			}
			return r
		}); i >= 0 {
			audio = i
			break
		}
	}

	sub = -1
	if prefs.Subtitles && prefs.SubtitleLanguage != "" {
		sub = best(src, "Subtitle", langKey(prefs.SubtitleLanguage), func(s jellyfin.MediaStream) int {
			r := 0
			if s.IsForced {
				r += 2
			}
			if !s.IsDefault {
				r++
			}
			return r
		})
	}
	if sub == -1 {
		if a, ok := stream(src, audio); ok && langKey(a.Language) != "" {
			sub = best(src, "Subtitle", langKey(a.Language), func(s jellyfin.MediaStream) int {
				if s.IsForced {
					return 0
				}
				return 1
			})
			if s, ok := stream(src, sub); !ok || !s.IsForced {
				sub = -1
			}
		}
	}
	return audio, sub
}

// carryFor is how long tracks picked during an episode stay in use for the
// show's next episodes after playback stops.
const carryFor = 3 * time.Hour

// carried are the tracks someone picked in the player during an episode. The
// show's next episodes start with them instead of the profile's TrackPrefs.
type carried struct {
	userID, seriesID string
	prefs            TrackPrefs
	until            time.Time // set when playback stops; zero until then
}

// trackPrefs are the choices it starts with: the tracks carried over from an
// earlier episode of the same show, else the profile's.
func (p *Player) trackPrefs(userID string, item *jellyfin.Item) TrackPrefs {
	p.cmu.Lock()
	c := p.carried
	if c != nil && (c.userID != userID || c.seriesID != item.SeriesID || (!c.until.IsZero() && p.opts.now().After(c.until))) {
		p.carried, c = nil, nil
	}
	p.cmu.Unlock()
	if c != nil {
		return c.prefs
	}
	if p.opts.Settings == nil {
		return TrackPrefs{}
	}
	return p.opts.Settings.TrackPrefs(userID)
}

// carryTracks remembers the session's tracks, after someone changed them, for
// the show's next episodes.
func (p *Player) carryTracks(s *session) {
	if s.item.SeriesID == "" {
		return
	}
	prefs := p.trackPrefs(s.userID, s.item)
	if a, ok := stream(s.src, s.audio); ok {
		prefs.OriginalAudio, prefs.AudioLanguage = false, langKey(a.Language)
	}
	prefs.Subtitles = false
	if sub, ok := stream(s.src, s.sub); ok && !sub.IsForced {
		prefs.Subtitles = true
		if l := langKey(sub.Language); l != "" {
			prefs.SubtitleLanguage = l
		}
	}
	p.cmu.Lock()
	p.carried = &carried{userID: s.userID, seriesID: s.item.SeriesID, prefs: prefs}
	p.cmu.Unlock()
}

// expireCarried starts the countdown on carried tracks once their show stops playing.
func (p *Player) expireCarried() {
	p.cmu.Lock()
	if p.carried != nil {
		p.carried.until = p.opts.now().Add(carryFor)
	}
	p.cmu.Unlock()
}

func intOr(v *int, def int) int {
	if v == nil {
		return def
	}
	return *v
}
