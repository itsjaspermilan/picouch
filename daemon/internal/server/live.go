package server

import (
	"context"
	"net/http"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

type liveProgram struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Episode  string `json:"episode,omitempty"`
	Overview string `json:"overview,omitempty"`
	Start    string `json:"start"` // RFC 3339
	End      string `json:"end"`
	Image    string `json:"image,omitempty"`
}

type liveChannel struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Number     string        `json:"number,omitempty"`
	Logo       string        `json:"logo,omitempty"`
	Favorite   bool          `json:"favorite"`
	LastPlayed string        `json:"lastPlayed,omitempty"`
	Programs   []liveProgram `json:"programs"`
}

type liveGuide struct {
	// The guide covers programmes that end after Start and begin before End.
	Start    string        `json:"start"`
	End      string        `json:"end"`
	Channels []liveChannel `json:"channels"`
}

// guideSlot is what the guide's columns line up to.
const guideSlot = 30 * time.Minute

func toProgram(it jellyfin.Item) (liveProgram, bool) {
	start, ok1 := jellyfin.ParseTime(it.StartDate)
	end, ok2 := jellyfin.ParseTime(it.EndDate)
	if !ok1 || !ok2 || !end.After(start) {
		return liveProgram{}, false
	}
	p := liveProgram{
		ID: it.ID, Title: it.Name, Episode: it.EpisodeTitle, Overview: it.Overview,
		Start: start.UTC().Format(time.RFC3339), End: end.UTC().Format(time.RFC3339),
		Image: imageURL(it.ID, "Primary", it.ImageTags["Primary"]),
	}
	if p.Episode == p.Title {
		p.Episode = ""
	}
	return p, true
}

// liveTV lists the Live TV channels in number order with the guide for the
// next `hours` hours (0: just what's on now), starting at the current half hour.
func (s *Server) liveTV(w http.ResponseWriter, r *http.Request) {
	hours := queryInt(r, "hours", 3, 0, 12)
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		chs, err := jf.LiveChannels(ctx, userID)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		from := now.Truncate(guideSlot)
		to := from.Add(time.Duration(hours) * time.Hour)
		if hours == 0 {
			from, to = now, now
		}
		byChannel := map[string][]liveProgram{}
		if hours > 0 && len(chs) > 0 {
			progs, err := jf.Programs(ctx, userID, nil, from, to)
			if err != nil {
				return nil, err
			}
			for _, it := range progs {
				if p, ok := toProgram(it); ok {
					byChannel[it.ChannelID] = append(byChannel[it.ChannelID], p)
				}
			}
		}
		out := liveGuide{Start: from.UTC().Format(time.RFC3339), End: to.UTC().Format(time.RFC3339), Channels: []liveChannel{}}
		for _, c := range chs {
			lc := liveChannel{ID: c.ID, Name: c.Name, Number: c.ChannelNumber,
				Logo: imageURL(c.ID, "Primary", c.ImageTags["Primary"]), Programs: byChannel[c.ID]}
			if c.UserData != nil {
				lc.Favorite, lc.LastPlayed = c.UserData.IsFavorite, c.UserData.LastPlayedDate
			}
			if lc.Programs == nil {
				lc.Programs = []liveProgram{}
				if c.CurrentProgram != nil {
					if p, ok := toProgram(*c.CurrentProgram); ok {
						lc.Programs = append(lc.Programs, p)
					}
				}
			}
			out.Channels = append(out.Channels, lc)
		}
		return out, nil
	})
}
