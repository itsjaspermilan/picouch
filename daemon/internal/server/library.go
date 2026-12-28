package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// Library endpoints act as the active profile. The UI never sees the Jellyfin
// token or server URL: data comes back in a slim shape and images are proxied.

const ticksPerSecond = 10_000_000

type images struct {
	Poster   string `json:"poster,omitempty"`
	Thumb    string `json:"thumb,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Logo     string `json:"logo,omitempty"`
}

type card struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	SeriesID   string   `json:"seriesId,omitempty"`
	SeriesName string   `json:"seriesName,omitempty"`
	SeasonID   string   `json:"seasonId,omitempty"`
	Season     *int     `json:"season,omitempty"`
	Episode    *int     `json:"episode,omitempty"`
	EpisodeEnd *int     `json:"episodeEnd,omitempty"`
	Year       int      `json:"year,omitempty"`
	Premiere   string   `json:"premiere,omitempty"`
	EndYear    int      `json:"endYear,omitempty"`
	Status     string   `json:"status,omitempty"`
	Overview   string   `json:"overview,omitempty"`
	Tagline    string   `json:"tagline,omitempty"`
	Genres     []string `json:"genres,omitempty"`
	Rating     string   `json:"rating,omitempty"`
	Score      float64  `json:"score,omitempty"`
	Critics    float64  `json:"critics,omitempty"`
	Runtime    int64    `json:"runtime,omitempty"` // seconds
	ChildCount int      `json:"childCount,omitempty"`
	Unplayed   int      `json:"unplayed,omitempty"`
	Played     bool     `json:"played"`
	Favorite   bool     `json:"favorite"`
	Artist     string   `json:"artist,omitempty"`   // music: the album's or song's artists
	ArtistID   string   `json:"artistId,omitempty"` // music: the main artist, for their page
	Album      string   `json:"album,omitempty"`    // songs
	AlbumID    string   `json:"albumId,omitempty"`  // songs
	Track      *int     `json:"track,omitempty"`    // songs: number on the disc
	Disc       *int     `json:"disc,omitempty"`     // songs
	Progress   float64  `json:"progress,omitempty"` // 0..1
	Position   int64    `json:"position,omitempty"` // seconds
	Images     images   `json:"images"`
}

type person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Type  string `json:"type"`
	Image string `json:"image,omitempty"`
}

type mediaInfo struct {
	Video     string   `json:"video,omitempty"`
	Audio     []string `json:"audio,omitempty"`
	Subtitles []string `json:"subtitles,omitempty"`
}

type detail struct {
	card
	People   []person   `json:"people,omitempty"`
	Studios  []string   `json:"studios,omitempty"`
	Media    *mediaInfo `json:"media,omitempty"`
	Trailers []string   `json:"trailers,omitempty"`
}

func imageURL(itemID, kind, tag string) string {
	if itemID == "" || tag == "" {
		return ""
	}
	return "/api/images/" + itemID + "/" + kind + "?tag=" + url.QueryEscape(tag)
}

func firstOf(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

func orElse(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func toCard(it jellyfin.Item) card {
	c := card{
		ID: it.ID, Type: it.Type, Name: it.Name,
		SeriesID: it.SeriesID, SeriesName: it.SeriesName, SeasonID: it.SeasonID,
		Season: it.ParentIndexNumber, Episode: it.IndexNumber, EpisodeEnd: it.IndexNumberEnd,
		Year: it.ProductionYear, Premiere: it.PremiereDate, Status: it.Status,
		Overview: it.Overview, Tagline: firstOf(it.Taglines), Genres: it.Genres,
		Rating: it.OfficialRating, Score: it.CommunityRating, Critics: it.CriticRating,
		Runtime: it.RunTimeTicks / ticksPerSecond, ChildCount: it.ChildCount,
	}
	if it.EndDate != "" && len(it.EndDate) >= 4 {
		c.EndYear, _ = strconv.Atoi(it.EndDate[:4])
	}
	if it.Type != "Episode" && it.Type != "Season" {
		c.Season = nil
	}
	switch it.Type {
	case "Audio":
		c.Track, c.Disc, c.Episode, c.EpisodeEnd = it.IndexNumber, it.ParentIndexNumber, nil, nil
		c.Album, c.AlbumID = it.Album, it.AlbumID
		c.Artist = orElse(strings.Join(it.Artists, ", "), it.AlbumArtist)
	case "MusicAlbum":
		c.Artist = orElse(it.AlbumArtist, strings.Join(it.Artists, ", "))
	}
	if it.Type == "Audio" || it.Type == "MusicAlbum" {
		for _, a := range append(it.AlbumArtists, it.ArtistItems...) {
			if a.ID != "" {
				c.ArtistID = a.ID
				break
			}
		}
	}
	if ud := it.UserData; ud != nil {
		c.Played = ud.Played
		c.Favorite = ud.IsFavorite
		c.Unplayed = ud.UnplayedItemCount
		if ud.PlaybackPositionTicks > 0 && !ud.Played {
			c.Progress = ud.PlayedPercentage / 100
			c.Position = ud.PlaybackPositionTicks / ticksPerSecond
		}
	}

	tags := it.ImageTags
	own := func(kind string) string { return imageURL(it.ID, kind, tags[kind]) }
	backdrop := orElse(imageURL(it.ID, "Backdrop", firstOf(it.BackdropImageTags)),
		imageURL(it.ParentBackdropItemID, "Backdrop", firstOf(it.ParentBackdropImageTags)))
	c.Images = images{
		Backdrop: backdrop,
		Logo:     orElse(own("Logo"), imageURL(it.ParentLogoItemID, "Logo", it.ParentLogoImageTag)),
	}
	switch it.Type {
	case "Episode":
		c.Images.Poster = imageURL(it.SeriesID, "Primary", it.SeriesPrimaryImageTag)
		c.Images.Thumb = orElse(own("Primary"), imageURL(it.ParentThumbItemID, "Thumb", it.ParentThumbImageTag), backdrop)
	case "Audio":
		c.Images.Poster = orElse(imageURL(it.AlbumID, "Primary", it.AlbumPrimaryImageTag), own("Primary"))
	case "Season":
		c.Images.Poster = orElse(own("Primary"), imageURL(it.SeriesID, "Primary", it.SeriesPrimaryImageTag))
		c.Images.Thumb = orElse(imageURL(it.ParentThumbItemID, "Thumb", it.ParentThumbImageTag), backdrop)
	default:
		c.Images.Poster = own("Primary")
		c.Images.Thumb = orElse(own("Thumb"), imageURL(it.ParentThumbItemID, "Thumb", it.ParentThumbImageTag), backdrop)
	}
	return c
}

func toCards(items []jellyfin.Item) []card {
	out := make([]card, 0, len(items))
	for _, it := range items {
		out = append(out, toCard(it))
	}
	return out
}

func toDetail(it jellyfin.Item) detail {
	d := detail{card: toCard(it)}
	for _, p := range it.People {
		if p.Type != "Actor" && p.Type != "Director" && p.Type != "GuestStar" {
			continue
		}
		if len(d.People) >= 24 {
			break
		}
		d.People = append(d.People, person{ID: p.ID, Name: p.Name, Role: p.Role, Type: p.Type,
			Image: imageURL(p.ID, "Primary", p.PrimaryImageTag)})
	}
	for _, s := range it.Studios {
		d.Studios = append(d.Studios, s.Name)
	}
	for _, t := range it.RemoteTrailers {
		d.Trailers = append(d.Trailers, t.URL)
	}
	if len(it.MediaStreams) > 0 {
		m := &mediaInfo{}
		for _, ms := range it.MediaStreams {
			switch ms.Type {
			case "Video":
				if m.Video == "" {
					m.Video = describeVideo(ms)
				}
			case "Audio":
				m.Audio = append(m.Audio, describeAudio(ms))
			case "Subtitle":
				m.Subtitles = append(m.Subtitles, ms.DisplayTitle)
			}
		}
		d.Media = m
	}
	return d
}

// describeAudio gives a compact label like "EAC3 5.1 · ENG".
func describeAudio(ms jellyfin.MediaStream) string {
	label := strings.ToUpper(ms.Codec)
	switch {
	case ms.ChannelLayout != "" && ms.ChannelLayout != "stereo" && ms.ChannelLayout != "mono":
		label += " " + strings.TrimSuffix(ms.ChannelLayout, "(side)")
	case ms.Channels > 2:
		label += " " + strconv.Itoa(ms.Channels) + "ch"
	}
	if ms.Language != "" && ms.Language != "und" {
		label += " · " + strings.ToUpper(ms.Language)
	}
	return strings.TrimSpace(label)
}

func describeVideo(ms jellyfin.MediaStream) string {
	var parts []string
	switch {
	case ms.Width >= 3200 || ms.Height >= 2000:
		parts = append(parts, "4K")
	case ms.Width >= 1800 || ms.Height >= 1000:
		parts = append(parts, "1080p")
	case ms.Width >= 1200 || ms.Height >= 700:
		parts = append(parts, "720p")
	case ms.Height > 0:
		parts = append(parts, "SD")
	}
	if ms.VideoRange != "" && ms.VideoRange != "SDR" {
		parts = append(parts, ms.VideoRange)
	}
	if ms.Codec != "" {
		parts = append(parts, strings.ToUpper(ms.Codec))
	}
	return strings.Join(parts, " · ")
}

var errNotSignedIn = errors.New("not signed in")

// userClient returns a Jellyfin client and user ID for the active profile.
func (s *Server) userClient() (*jellyfin.Client, string, error) {
	st := s.Store.Get()
	if st.Server == nil {
		return nil, "", errNoServer
	}
	p, ok := st.Profiles[st.ActiveProfile]
	if !ok {
		return nil, "", errNotSignedIn
	}
	return jellyfin.New(st.Server.URL, s.device()).WithToken(p.Token), p.UserID, nil
}

// UserClient is userClient for the player, which runs outside any request.
func (s *Server) UserClient() (*jellyfin.Client, string, error) { return s.userClient() }

// withUser runs fn as the active profile and maps errors to responses.
func (s *Server) withUser(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error)) {
	jf, userID, err := s.userClient()
	if errors.Is(err, errNotSignedIn) {
		writeError(w, http.StatusUnauthorized, "Choose a profile first")
		return
	}
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, err := fn(ctx, jf, userID)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type homeRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Style string `json:"style"` // "landscape" or "poster"
	Items []card `json:"items"`
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		views, err := jf.Views(ctx, userID)
		if err != nil {
			return nil, err
		}
		var libs []jellyfin.Item
		for _, v := range views {
			if v.CollectionType == "movies" || v.CollectionType == "tvshows" {
				libs = append(libs, v)
			}
		}

		rows := make([]homeRow, 2+len(libs))
		errs := make([]error, len(rows))
		var wg sync.WaitGroup
		run := func(i int, row homeRow, load func() ([]jellyfin.Item, error)) {
			wg.Go(func() {
				items, err := load()
				row.Items = toCards(items)
				rows[i], errs[i] = row, err
			})
		}
		run(0, homeRow{ID: "resume", Title: "Continue Watching", Style: "landscape"},
			func() ([]jellyfin.Item, error) { return jf.Resume(ctx, userID, 16) })
		run(1, homeRow{ID: "nextup", Title: "Next Up", Style: "landscape"},
			func() ([]jellyfin.Item, error) { return jf.NextUp(ctx, userID, "", 16, false) })
		for i, lib := range libs {
			title := "New in " + lib.Name
			if len(libs) <= 2 {
				title = map[string]string{"movies": "Recently Added Movies", "tvshows": "Recently Added Shows"}[lib.CollectionType]
			}
			run(2+i, homeRow{ID: "latest-" + lib.ID, Title: title, Style: "poster"},
				func() ([]jellyfin.Item, error) { return jf.Latest(ctx, userID, lib.ID, 20) })
		}
		wg.Wait()

		out := []homeRow{}
		for i, row := range rows {
			if jellyfin.IsUnauthorized(errs[i]) {
				return nil, errs[i]
			}
			if len(row.Items) > 0 {
				out = append(out, row)
			}
		}
		return out, nil
	})
}

var browseTypes = map[string]string{"movies": "Movie", "shows": "Series", "albums": "MusicAlbum", "artists": "MusicArtist"}

var browseSorts = map[string][2]string{
	"added":  {"DateCreated,SortName", "Descending"},
	"name":   {"SortName", "Ascending"},
	"year":   {"ProductionYear,PremiereDate,SortName", "Descending"},
	"rating": {"CommunityRating,SortName", "Descending"},
	"recent": {"DatePlayed,SortName", "Descending"},
}

type pageResponse struct {
	Items []card `json:"items"`
	Total int    `json:"total"`
}

func queryInt(r *http.Request, key string, def, min, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return def
	}
	return clampInt(v, min, max)
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	kind, ok := browseTypes[r.PathValue("kind")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	sort, ok := browseSorts[r.URL.Query().Get("sort")]
	if !ok {
		sort = browseSorts["added"]
	}
	q := jellyfin.ItemQuery{
		Types: kind, SortBy: sort[0], SortOrder: sort[1],
		Genre: r.URL.Query().Get("genre"),
		Start: queryInt(r, "start", 0, 0, 1<<20), Limit: queryInt(r, "limit", 60, 1, 200),
	}
	if r.URL.Query().Get("unwatched") == "1" {
		q.Filters = "IsUnplayed"
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		var page *jellyfin.ItemsPage
		var err error
		if kind == "MusicArtist" {
			// Only artists with albums of their own, not every featured guest.
			page, err = jf.AlbumArtists(ctx, userID, q)
		} else {
			page, err = jf.Items(ctx, userID, q)
		}
		if err != nil {
			return nil, err
		}
		return pageResponse{Items: toCards(page.Items), Total: page.TotalRecordCount}, nil
	})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		writeJSON(w, http.StatusOK, pageResponse{Items: []card{}})
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		page, err := jf.Items(ctx, userID, jellyfin.ItemQuery{Types: "Movie,Series,Episode,MusicArtist,MusicAlbum", SearchTerm: term, Limit: 48})
		if err != nil {
			return nil, err
		}
		return pageResponse{Items: toCards(page.Items), Total: page.TotalRecordCount}, nil
	})
}

func (s *Server) personItems(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		page, err := jf.Items(ctx, userID, jellyfin.ItemQuery{Types: "Movie,Series", PersonID: id,
			SortBy: "PremiereDate,SortName", SortOrder: "Descending", Limit: 100})
		if err != nil {
			return nil, err
		}
		return pageResponse{Items: toCards(page.Items), Total: page.TotalRecordCount}, nil
	})
}

// itemID validates the {id} path value; Jellyfin IDs are 32 hex digits (optionally dashed).
func itemID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !userIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return "", false
	}
	return id, true
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		it, err := jf.Item(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		return toDetail(*it), nil
	})
}

func (s *Server) seasons(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		items, err := jf.Seasons(ctx, userID, id)
		return toCards(items), err
	})
}

func (s *Server) episodes(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	season := r.URL.Query().Get("season")
	if season != "" && !userIDPattern.MatchString(season) {
		writeError(w, http.StatusBadRequest, "invalid season")
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		items, err := jf.Episodes(ctx, userID, id, season)
		return toCards(items), err
	})
}

// nextUp returns the episode to play for a show: the one in progress, else the next unwatched.
func (s *Server) nextUp(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		items, err := jf.NextUp(ctx, userID, id, 1, true)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return map[string]any{"item": nil}, nil
		}
		return map[string]any{"item": toCard(items[0])}, nil
	})
}

func (s *Server) similar(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		items, err := jf.Similar(ctx, userID, id, 16)
		return toCards(items), err
	})
}

func (s *Server) setPlayed(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Played bool `json:"played"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		return nil, jf.SetPlayed(ctx, userID, id, body.Played)
	})
}

func (s *Server) setFavorite(w http.ResponseWriter, r *http.Request) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Favorite bool `json:"favorite"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withUser(w, r, func(ctx context.Context, jf *jellyfin.Client, userID string) (any, error) {
		err := jf.SetFavorite(ctx, userID, id, body.Favorite)
		if err == nil && s.Music != nil {
			s.Music.MarkFavorite(id, body.Favorite)
		}
		return nil, err
	})
}

var imageKinds = map[string]bool{"Primary": true, "Backdrop": true, "Thumb": true, "Logo": true}

// image proxies artwork from Jellyfin. Tagged URLs never change, so they're cached for a long time.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	id, kind := r.PathValue("id"), r.PathValue("kind")
	if !userIDPattern.MatchString(id) || !imageKinds[kind] {
		http.NotFound(w, r)
		return
	}
	jf, err := s.jellyfinClient()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	q := url.Values{"quality": {"90"}}
	if tag := r.URL.Query().Get("tag"); tag != "" {
		q.Set("tag", tag)
	}
	if width := queryInt(r, "w", 0, 32, 3840); width > 0 {
		q.Set("maxWidth", strconv.Itoa(width))
	}
	if kind != "Logo" {
		q.Set("format", "Webp")
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		jf.BaseURL+"/Items/"+id+"/Images/"+kind+"?"+q.Encode(), nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	resp, err := jf.HTTP.Do(req)
	if err != nil {
		http.Error(w, "image unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	if r.URL.Query().Get("tag") != "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "max-age=3600")
	}
	_, _ = io.Copy(w, resp.Body)
}
