package player

import (
	"strconv"
	"strings"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// track is an audio or subtitle choice offered in the player menu.
type track struct {
	Index int // Jellyfin stream index; -1 means subtitles off
	Label string
}

func tracksOf(src jellyfin.MediaSource, kind string) []track {
	var out []track
	if kind == "Subtitle" {
		out = append(out, track{Index: -1, Label: "Off"})
	}
	for _, s := range src.MediaStreams {
		if s.Type != kind {
			continue
		}
		out = append(out, track{Index: s.Index, Label: trackLabel(s)})
	}
	return out
}

// trackLabel names a stream the way people think of it: "English · 5.1",
// "Spanish · Forced", "Commentary · English".
func trackLabel(s jellyfin.MediaStream) string {
	// With a language set, Jellyfin's DisplayTitle starts with its localised name.
	lang := ""
	if s.Language != "" && !strings.EqualFold(s.Language, "und") {
		lang, _, _ = strings.Cut(s.DisplayTitle, " - ")
		if lang == "" {
			lang = s.Language
		}
	}
	var parts []string
	if lang != "" {
		parts = append(parts, lang)
	}
	// Titles like "Commentary" or "SDH" tell tracks apart.
	title := strings.TrimSpace(s.Title)
	if title != "" && !strings.EqualFold(title, lang) {
		parts = append(parts, title)
	}
	switch s.Type {
	case "Audio":
		if title != "" && strings.ContainsAny(title, ".") {
			break // the title already describes the channels, e.g. "DTS 5.1"
		}
		switch layout := strings.ToLower(s.ChannelLayout); {
		case layout == "stereo" || (layout == "" && s.Channels == 2):
			parts = append(parts, "Stereo")
		case layout == "mono" || (layout == "" && s.Channels == 1):
			parts = append(parts, "Mono")
		case layout != "":
			parts = append(parts, strings.TrimSuffix(strings.TrimSuffix(layout, "(side)"), "(back)"))
		case s.Channels > 2:
			parts = append(parts, strconv.Itoa(s.Channels-1)+".1")
		}
	case "Subtitle":
		if s.IsForced {
			parts = append(parts, "Forced")
		}
	}
	if len(parts) == 0 {
		return s.Type + " " + strconv.Itoa(s.Index)
	}
	return strings.Join(parts, " · ")
}

// stream returns the Jellyfin stream with the given index.
func stream(src jellyfin.MediaSource, index int) (jellyfin.MediaStream, bool) {
	for _, s := range src.MediaStreams {
		if s.Index == index {
			return s, true
		}
	}
	return jellyfin.MediaStream{}, false
}

// mpvTrackID maps a Jellyfin stream index to mpv's per-type track id for a
// directly played file: embedded streams of one type keep their order, and mpv
// numbers them from 1. It returns 0 for external or unknown streams.
func mpvTrackID(src jellyfin.MediaSource, index int) int {
	target, ok := stream(src, index)
	if !ok || target.IsExternal {
		return 0
	}
	n := 0
	for _, s := range src.MediaStreams {
		if s.Type != target.Type || s.IsExternal {
			continue
		}
		n++
		if s.Index == index {
			return n
		}
	}
	return 0
}

// externalSub returns the URL of a subtitle stream that mpv must load as a
// separate file. A directly played file already contains its embedded
// subtitles; a transcode only carries the ones Jellyfin burns in or embeds.
func externalSub(src jellyfin.MediaSource, index int, direct bool) (string, bool) {
	s, ok := stream(src, index)
	if !ok || s.Type != "Subtitle" || s.DeliveryURL == "" {
		return "", false
	}
	if s.IsExternal || (!direct && s.DeliveryMethod == "External") {
		return s.DeliveryURL, true
	}
	return "", false
}
