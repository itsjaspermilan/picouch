package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
	"github.com/itsjaspermilan/picouch/daemon/internal/player"
)

// Music plays music in the background while the shell stays on screen;
// *player.Music implements it.
type Music interface {
	Play(req player.MusicRequest) error
	Stop()
	Key(key string)
	Pause()
	Resume()
	Seek(position float64)
	PlayIndex(i int)
	State() player.MusicState
	Queue() []player.Track
	Active() bool
	ApplySettings()
	// MarkFavorite tells the queue a song was added to or removed from the favourites.
	MarkFavorite(id string, fav bool)
}

// musicKeys are the remote keys music takes while the shell is on screen;
// everything else keeps moving around the shell.
var musicKeys = map[string]bool{"playpause": true, "next": true, "previous": true, "stop": true}

func (s *Server) musicActive() bool { return s.Music != nil && s.Music.Active() }

// stopMusic makes way for a video or YouTube.
func (s *Server) stopMusic() {
	if s.musicActive() {
		s.Music.Stop()
	}
}

func (s *Server) musicState(w http.ResponseWriter, r *http.Request) {
	if s.Music == nil {
		writeJSON(w, http.StatusOK, player.MusicState{State: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, s.Music.State())
}

func (s *Server) musicQueue(w http.ResponseWriter, r *http.Request) {
	resp := struct {
		player.MusicState
		Tracks []player.Track `json:"tracks"`
	}{MusicState: player.MusicState{State: "idle"}, Tracks: []player.Track{}}
	if s.Music != nil {
		resp.MusicState = s.Music.State()
		if q := s.Music.Queue(); q != nil {
			resp.Tracks = q
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) musicPlay(w http.ResponseWriter, r *http.Request) {
	var req player.MusicRequest
	if err := readJSON(r, &req); err != nil ||
		(req.ID != "" && !userIDPattern.MatchString(req.ID)) ||
		(req.StartID != "" && !userIDPattern.MatchString(req.StartID)) ||
		(req.Favorites && req.ID != "") || (req.ID == "" && !req.Shuffle && !req.Favorites) {
		writeError(w, http.StatusBadRequest, "invalid music")
		return
	}
	if s.Music == nil {
		writeError(w, http.StatusServiceUnavailable, "music is not available")
		return
	}
	if s.Player != nil && s.Player.Active() {
		s.Player.Stop()
	}
	if s.YouTube != nil {
		s.YouTube.Hide()
	}
	if err := s.Music.Play(req); err != nil {
		switch {
		case errors.Is(err, errNotSignedIn):
			writeError(w, http.StatusUnauthorized, "Choose a profile first")
		case errors.Is(err, player.ErrNothingToPlay) && req.Favorites:
			writeError(w, http.StatusNotFound, "You haven't got any favourite songs yet")
		case errors.Is(err, player.ErrNothingToPlay):
			writeError(w, http.StatusNotFound, "There's no music here to play")
		default:
			writeUpstreamError(w, err)
		}
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// musicCommand controls music: {"command": "play"|"pause"|"playpause"|"stop"|"next"|"previous"|"seek"|"index", "position": s, "index": n}.
func (s *Server) musicCommand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command  string   `json:"command"`
		Position *float64 `json:"position"`
		Index    *int     `json:"index"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid command")
		return
	}
	if !s.musicActive() {
		writeError(w, http.StatusConflict, "no music is playing")
		return
	}
	if !s.musicCommandDo(req.Command, req.Position, req.Index) {
		writeError(w, http.StatusBadRequest, "invalid command")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) musicCommandDo(command string, position *float64, index *int) bool {
	switch command {
	case "play":
		s.Music.Resume()
	case "pause":
		s.Music.Pause()
	case "playpause", "next", "previous", "stop":
		s.Music.Key(command)
	case "seek":
		if position == nil || *position < 0 {
			return false
		}
		s.Music.Seek(*position)
	case "index":
		if index == nil || *index < 0 {
			return false
		}
		s.Music.PlayIndex(*index)
	default:
		return false
	}
	return true
}

// albumTracks lists an album's songs in disc and track order.
func (s *Server) albumTracks(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		page, err := jf.Items(ctx, userID, jellyfin.ItemQuery{Types: "Audio", ParentID: id,
			SortBy: "ParentIndexNumber,IndexNumber,SortName", SortOrder: "Ascending", Limit: 500})
		if err != nil {
			return nil, err
		}
		return toCards(page.Items), nil
	})
}

// favoriteSongs lists the profile's favourite songs in the order they play.
func (s *Server) favoriteSongs(w http.ResponseWriter, r *http.Request) {
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		page, err := jf.Items(ctx, userID, jellyfin.ItemQuery{Types: "Audio", Filters: "IsFavorite",
			SortBy: player.FavoritesOrder, SortOrder: "Ascending", Limit: 1000})
		if err != nil {
			return nil, err
		}
		return toCards(page.Items), nil
	})
}

// lyricLine is a line of lyrics; At (seconds) is missing when the lyrics have no timings.
type lyricLine struct {
	Text string   `json:"text"`
	At   *float64 `json:"at,omitempty"`
}

// lyrics returns a song's lyrics, which are synced when every line has a time.
func (s *Server) lyrics(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, _ string) (any, error) {
		lines, err := jf.Lyrics(ctx, id)
		if err != nil {
			return nil, err
		}
		out := struct {
			Synced bool        `json:"synced"`
			Lines  []lyricLine `json:"lines"`
		}{Synced: len(lines) > 0, Lines: make([]lyricLine, 0, len(lines))}
		for _, l := range lines {
			line := lyricLine{Text: l.Text}
			if l.Start != nil {
				at := float64(*l.Start) / ticksPerSecond
				line.At = &at
			} else {
				out.Synced = false
			}
			out.Lines = append(out.Lines, line)
		}
		if !out.Synced {
			for i := range out.Lines {
				out.Lines[i].At = nil
			}
		}
		return out, nil
	})
}

// artistAlbums lists an artist's albums, newest first; guest appearances follow if they have none.
func (s *Server) artistAlbums(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		q := jellyfin.ItemQuery{Types: "MusicAlbum", AlbumArtistID: id,
			SortBy: "ProductionYear,PremiereDate,SortName", SortOrder: "Descending", Limit: 200}
		page, err := jf.Items(ctx, userID, q)
		if err == nil && len(page.Items) == 0 {
			q.AlbumArtistID, q.ArtistID = "", id
			page, err = jf.Items(ctx, userID, q)
		}
		if err != nil {
			return nil, err
		}
		return toCards(page.Items), nil
	})
}
