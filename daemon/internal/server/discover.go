package server

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/seerr"
)

// Discover endpoints browse TMDB through Seerr as the active profile. Every
// listing is described by a "source" string (e.g. "genre:movie:28") so the UI
// can page through any row or open it as a full wall.

// dItem is a movie, show or person in discover listings. Images are TMDB paths.
type dItem struct {
	Key       string   `json:"key"`
	ID        int      `json:"id"`
	Type      string   `json:"type"` // movie, tv or person
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	Date      string   `json:"date,omitempty"`
	Overview  string   `json:"overview,omitempty"`
	Poster    string   `json:"poster,omitempty"`
	Backdrop  string   `json:"backdrop,omitempty"`
	Score     float64  `json:"score,omitempty"`
	Genres    []string `json:"genres,omitempty"`
	Status    string   `json:"status,omitempty"`    // requested, processing, partial, available
	LibraryID string   `json:"libraryId,omitempty"` // the Jellyfin item, once available
	Role      string   `json:"role,omitempty"`      // character or job, in a person's credits
	Request   string   `json:"request,omitempty"`   // pending, approved, declined or failed (your requests)
}

type dList struct {
	Items []dItem `json:"items"`
	Page  int     `json:"page"`
	Pages int     `json:"pages"`
}

var movieGenres = map[int]string{
	28: "Action", 12: "Adventure", 16: "Animation", 35: "Comedy", 80: "Crime", 99: "Documentary",
	18: "Drama", 10751: "Family", 14: "Fantasy", 36: "History", 27: "Horror", 10402: "Music",
	9648: "Mystery", 10749: "Romance", 878: "Sci-Fi", 10770: "TV Movie", 53: "Thriller",
	10752: "War", 37: "Western",
}

var tvGenres = map[int]string{
	10759: "Action & Adventure", 16: "Animation", 35: "Comedy", 80: "Crime", 99: "Documentary",
	18: "Drama", 10751: "Family", 10762: "Kids", 9648: "Mystery", 10763: "News", 10764: "Reality",
	10765: "Sci-Fi & Fantasy", 10766: "Soap", 10767: "Talk", 10768: "War & Politics", 37: "Western",
}

func genreName(kind string, id int) string {
	if kind == "tv" {
		return tvGenres[id]
	}
	return movieGenres[id]
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

// mediaStatus maps Seerr's availability to the UI's status names.
func mediaStatus(mi *seerr.MediaInfo) (status, libraryID string) {
	if mi == nil {
		return "", ""
	}
	switch mi.Status {
	case seerr.MediaPending:
		status = "requested"
	case seerr.MediaProcessing:
		status = "processing"
	case seerr.MediaPartial:
		status = "partial"
	case seerr.MediaAvailable:
		status = "available"
	}
	if status == "available" || status == "partial" {
		libraryID = mi.JellyfinMediaID
	}
	return status, libraryID
}

func toDItem(r seerr.Result) dItem {
	it := dItem{
		ID: r.ID, Type: r.MediaType, Title: orElse(r.Title, r.Name),
		Date: orElse(r.ReleaseDate, r.FirstAirDate), Overview: r.Overview,
		Poster: r.PosterPath, Backdrop: r.BackdropPath, Score: r.VoteAverage,
		Role: orElse(r.Character, r.Job),
	}
	if r.MediaType == "person" {
		it.Poster = r.ProfilePath
	}
	it.Key = it.Type + "-" + strconv.Itoa(it.ID)
	it.Year = yearOf(it.Date)
	for _, g := range r.GenreIDs {
		if name := genreName(r.MediaType, g); name != "" && len(it.Genres) < 3 {
			it.Genres = append(it.Genres, name)
		}
	}
	it.Status, it.LibraryID = mediaStatus(r.MediaInfo)
	return it
}

// toDList converts a page, dropping people and entries without artwork.
func toDList(p *seerr.Page, people bool) dList {
	out := dList{Items: []dItem{}, Page: p.Page, Pages: min(p.TotalPages, 500)}
	for _, r := range p.Results {
		if r.MediaType == "person" && !people {
			continue
		}
		if r.MediaType != "movie" && r.MediaType != "tv" && r.MediaType != "person" {
			continue
		}
		// Talk shows and news are noise when browsing for something to watch.
		if r.MediaType == "tv" && slices.ContainsFunc(r.GenreIDs, func(g int) bool { return g == 10767 || g == 10763 }) {
			continue
		}
		it := toDItem(r)
		if it.Poster == "" && it.Backdrop == "" {
			continue
		}
		out.Items = append(out.Items, it)
	}
	return out
}

// Curated discovery sets. Each becomes a tile that opens a full wall.

type mood struct {
	id, title, caption, kind string
	d                        seerr.Discover
}

func moods(now time.Time) []mood {
	year := strconv.Itoa(now.Year())
	today := now.Format("2006-01-02")
	return []mood{
		{"fresh", "Fresh this year", "NEW IN " + year, "movie", seerr.Discover{DateGte: year + "-01-01", DateLte: today, VoteCountGt: 100}},
		{"quick", "Quick watch", "UNDER 95 MIN · ★ 7+", "movie", seerr.Discover{RuntimeGte: 60, RuntimeLte: 95, VoteGte: 7, VoteCountGt: 500}},
		{"feelgood", "Feel-good", "COMEDY + FAMILY", "movie", seerr.Discover{Genre: "35,10751", VoteGte: 6.5, VoteCountGt: 300}},
		{"datenight", "Date night", "ROMANCE + COMEDY", "movie", seerr.Discover{Genre: "10749,35", VoteGte: 6.5, VoteCountGt: 300}},
		{"edge", "Edge of your seat", "THRILLERS · ★ 7+", "movie", seerr.Discover{Genre: "53", VoteGte: 7, VoteCountGt: 1000}},
		{"mindbending", "Mind-bending", "SCI-FI + MYSTERY", "movie", seerr.Discover{Genre: "878,9648", VoteGte: 6.8, VoteCountGt: 500}},
		{"truestory", "Based on a true story", "REAL LIFE, REAL DRAMA", "movie", seerr.Discover{Keywords: "9672", VoteGte: 7, VoteCountGt: 500}},
		{"epic", "Epic nights", "150+ MIN · ★ 7.5+", "movie", seerr.Discover{RuntimeGte: 150, VoteGte: 7.5, VoteCountGt: 1000}},
		{"binge", "Binge-worthy", "SERIES · ★ 8+", "tv", seerr.Discover{VoteGte: 8, VoteCountGt: 1000}},
		{"animated", "Animated worlds", "ANIMATION · ★ 7+", "movie", seerr.Discover{Genre: "16", VoteGte: 7, VoteCountGt: 1000}},
	}
}

var worldSets = []mood{
	{"kdrama", "Korean dramas", "한국 · KO", "tv", seerr.Discover{Language: "ko", Genre: "18", VoteCountGt: 50}},
	{"anime", "Anime", "アニメ · JA", "tv", seerr.Discover{Language: "ja", Genre: "16", VoteCountGt: 100}},
	{"bollywood", "Bollywood", "हिन्दी · HI", "movie", seerr.Discover{Language: "hi", VoteCountGt: 50}},
	{"tamil", "Tamil cinema", "தமிழ் · TA", "movie", seerr.Discover{Language: "ta", VoteCountGt: 30}},
	{"spanish", "Spanish-language series", "ESPAÑOL · ES", "tv", seerr.Discover{Language: "es", VoteCountGt: 100}},
	{"french", "French cinema", "FRANÇAIS · FR", "movie", seerr.Discover{Language: "fr", VoteCountGt: 300}},
	{"nordic", "Nordic noir", "SV · DA · NO", "tv", seerr.Discover{Language: "sv|da|no", Genre: "80", VoteCountGt: 20}},
	{"japanese", "Japanese cinema", "日本 · JA", "movie", seerr.Discover{Language: "ja", VoteCountGt: 300}},
}

func decades(now time.Time) []mood {
	var out []mood
	for y := 1970; y <= now.Year()-6; y += 10 {
		label := strconv.Itoa(y%100) + "s"
		if y >= 2000 {
			label = strconv.Itoa(y) + "s"
		}
		out = append(out, mood{"d" + strconv.Itoa(y), "The " + label, strconv.Itoa(y) + "–" + strconv.Itoa(y+9), "movie",
			seerr.Discover{DateGte: strconv.Itoa(y) + "-01-01", DateLte: strconv.Itoa(y+9) + "-12-31", VoteCountGt: 1000}})
	}
	slices.Reverse(out)
	return out
}

type brand struct {
	kind string // studio (movies) or network (shows)
	id   int
	name string
}

var brands = []brand{
	{"network", 213, "Netflix"}, {"studio", 420, "Marvel Studios"}, {"network", 49, "HBO"},
	{"studio", 3, "Pixar"}, {"network", 2552, "Apple TV+"}, {"studio", 41077, "A24"},
	{"network", 2739, "Disney+"}, {"studio", 10342, "Studio Ghibli"}, {"network", 1024, "Prime Video"},
	{"studio", 1, "Lucasfilm"}, {"network", 453, "Hulu"}, {"studio", 521, "DreamWorks Animation"},
	{"network", 88, "FX"}, {"studio", 3172, "Blumhouse"}, {"network", 4, "BBC One"},
	{"studio", 174, "Warner Bros. Pictures"},
}

func findMood(set []mood, id string) (mood, bool) {
	for _, m := range set {
		if m.id == id {
			return m, true
		}
	}
	return mood{}, false
}

func validKind(k string) bool { return k == "movie" || k == "tv" }

// applySort lets walls re-sort discover-based sources: popular, top or new.
func applySort(d seerr.Discover, kind, sortBy string, now time.Time) seerr.Discover {
	switch sortBy {
	case "top":
		d.SortBy = "vote_average.desc"
		d.VoteCountGt = max(d.VoteCountGt, 1000)
	case "new":
		if kind == "tv" {
			d.SortBy = "first_air_date.desc"
		} else {
			d.SortBy = "primary_release_date.desc"
		}
		if d.DateLte == "" {
			d.DateLte = now.Format("2006-01-02")
		}
	default:
		if d.SortBy == "" {
			d.SortBy = "popularity.desc"
		}
	}
	return d
}

// sourceLoader returns a page of a source. sortBy only affects discover-based sources.
type sourceLoader func(ctx context.Context, sess *seerrSession, page int, sortBy string) (dList, error)

func (s *Server) resolveSource(src string) (sourceLoader, bool) {
	parts := strings.Split(src, ":")
	now := time.Now()
	discover := func(kind string, d seerr.Discover) sourceLoader {
		return func(ctx context.Context, sess *seerrSession, page int, sortBy string) (dList, error) {
			d := applySort(d, kind, sortBy, now)
			d.Page = page
			p, err := sess.Discover(ctx, kind, d)
			if err != nil {
				return dList{}, err
			}
			return toDList(p, false), nil
		}
	}
	page := func(load func(ctx context.Context, sess *seerrSession, page int) (*seerr.Page, error)) sourceLoader {
		return func(ctx context.Context, sess *seerrSession, pg int, _ string) (dList, error) {
			p, err := load(ctx, sess, pg)
			if err != nil {
				return dList{}, err
			}
			return toDList(p, false), nil
		}
	}
	arg := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	num := func(i int) int {
		n, err := strconv.Atoi(arg(i))
		if err != nil || n <= 0 {
			return 0
		}
		return n
	}

	switch kind := arg(1); parts[0] {
	case "trending":
		mt, window := "all", "day"
		if validKind(kind) {
			mt, window = kind, "week"
		}
		return page(func(ctx context.Context, sess *seerrSession, pg int) (*seerr.Page, error) {
			return sess.Trending(ctx, pg, mt, window)
		}), true
	case "requests":
		return func(ctx context.Context, sess *seerrSession, _ int, _ string) (dList, error) {
			return s.myRequests(ctx, sess)
		}, true
	case "popular":
		if validKind(kind) {
			return discover(kind, seerr.Discover{VoteCountGt: 150}), true
		}
	case "upcoming":
		if validKind(kind) {
			return page(func(ctx context.Context, sess *seerrSession, pg int) (*seerr.Page, error) {
				return sess.Upcoming(ctx, kind, pg)
			}), true
		}
	case "top":
		if validKind(kind) {
			votes := 3000
			if kind == "tv" {
				votes = 1500
			}
			return discover(kind, seerr.Discover{SortBy: "vote_average.desc", VoteCountGt: votes}), true
		}
	case "gems":
		if validKind(kind) {
			// Well loved by the people who saw it, but few did.
			released := now.AddDate(0, -3, 0).Format("2006-01-02")
			return discover(kind, seerr.Discover{VoteGte: 7.3, VoteCountGt: 300, VoteCountLt: 2500, DateLte: released}), true
		}
	case "genre":
		ids := arg(2)
		if validKind(kind) && ids != "" && strings.Trim(ids, "0123456789,|") == "" {
			return discover(kind, seerr.Discover{Genre: ids, VoteCountGt: 50}), true
		}
	case "studio":
		if id := num(1); id > 0 {
			return discover("movie", seerr.Discover{Studio: id}), true
		}
	case "network":
		if id := num(1); id > 0 {
			return discover("tv", seerr.Discover{Network: id}), true
		}
	case "mood", "world", "decade":
		set := map[string][]mood{"mood": moods(now), "world": worldSets, "decade": decades(now)}[parts[0]]
		if m, ok := findMood(set, kind); ok {
			return discover(m.kind, m.d), true
		}
	case "recs", "similar":
		id := num(2)
		if validKind(kind) && id > 0 {
			return page(func(ctx context.Context, sess *seerrSession, pg int) (*seerr.Page, error) {
				if parts[0] == "recs" {
					return sess.Recommendations(ctx, kind, id, pg)
				}
				return sess.Similar(ctx, kind, id, pg)
			}), true
		}
	}
	return nil, false
}

// discoverList returns a page of a source: GET /api/discover/list?src=…&page=…&sort=…
func (s *Server) discoverList(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("src")
	load, ok := s.resolveSource(src)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown source")
		return
	}
	pg := queryInt(r, "page", 1, 1, 500)
	sortBy := r.URL.Query().Get("sort")
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		if src == "requests" {
			return load(ctx, sess, pg, sortBy)
		}
		key := "list:" + sess.profile.UserID + ":" + src + ":" + sortBy + ":" + strconv.Itoa(pg)
		return s.seerr.cache.get(ctx, key, 3*time.Minute, func(ctx context.Context) (any, error) {
			return load(ctx, sess, pg, sortBy)
		})
	})
}

type dRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Style string `json:"style"` // ranked, poster, landscape, tiles or brands
	Src   string `json:"src"`
}

// discoverRows is the layout of the Discover tab; rows load their items separately as they scroll in.
func (s *Server) discoverRows(w http.ResponseWriter, r *http.Request) {
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		rows := []dRow{
			{"trending", "Top 10 today", "ranked", "trending"},
			{"requests", "Your requests", "landscape", "requests"},
		}
		rows = append(rows, s.becauseRows(ctx)...)
		rows = append(rows,
			dRow{"popular-movies", "Popular movies", "poster", "popular:movie"},
			dRow{"genres-movie", "Movie genres", "tiles", "tiles:genres:movie"},
			dRow{"popular-tv", "Popular shows", "poster", "trending:tv"},
			dRow{"upcoming-movie", "Coming soon to theatres", "landscape", "upcoming:movie"},
			dRow{"brands", "Studios & networks", "brands", "tiles:brands"},
			dRow{"gems", "Hidden gems", "poster", "gems:movie"},
			dRow{"moods", "What are you in the mood for?", "tiles", "tiles:moods"},
			dRow{"trending-movie", "Trending movies this week", "poster", "trending:movie"},
			dRow{"world", "Around the world", "tiles", "tiles:world"},
			dRow{"genres-tv", "Show genres", "tiles", "tiles:genres:tv"},
			dRow{"upcoming-tv", "New series on the way", "landscape", "upcoming:tv"},
			dRow{"decades", "Through the decades", "tiles", "tiles:decades"},
			dRow{"top-movie", "All-time greats", "poster", "top:movie"},
			dRow{"top-tv", "Acclaimed series", "poster", "top:tv"},
		)
		return rows, nil
	})
}

// becauseRows suggests titles like the last couple of things this profile watched.
func (s *Server) becauseRows(ctx context.Context) []dRow {
	jf, userID, err := s.userClient()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	recent, err := jf.RecentlyWatched(ctx, userID, 8)
	if err != nil {
		return nil
	}
	var rows []dRow
	for _, it := range recent {
		id, err := strconv.Atoi(it.ProviderIDs["Tmdb"])
		if err != nil || id <= 0 {
			continue
		}
		kind := "movie"
		if it.Type == "Series" {
			kind = "tv"
		}
		src := "recs:" + kind + ":" + strconv.Itoa(id)
		rows = append(rows, dRow{"because-" + kind + "-" + strconv.Itoa(id), "Because you watched " + it.Name, "poster", src})
		if len(rows) == 2 {
			break
		}
	}
	return rows
}

type tile struct {
	Src     string `json:"src"` // the source the tile opens; "surprise" for Surprise me
	Title   string `json:"title"`
	Caption string `json:"caption,omitempty"`
	Image   string `json:"image,omitempty"` // TMDB backdrop path
	Logo    string `json:"logo,omitempty"`  // TMDB logo path
	Hue     int    `json:"hue"`             // tint, 0–359
}

// hueFor gives each tile a stable colour.
func hueFor(s string) int {
	h := 0
	for _, c := range s {
		h = (h*31 + int(c)) % 360
	}
	return h
}

func (s *Server) discoverTiles(w http.ResponseWriter, r *http.Request) {
	set := r.PathValue("set")
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		return s.seerr.cache.get(ctx, "tiles:"+sess.profile.UserID+":"+set, 6*time.Hour, func(ctx context.Context) (any, error) {
			return s.loadTiles(ctx, sess, set)
		})
	})
}

var errUnknownSet = errors.New("unknown tile set")

func (s *Server) loadTiles(ctx context.Context, sess *seerrSession, set string) ([]tile, error) {
	now := time.Now()
	switch set {
	case "genres:movie", "genres:tv":
		kind := strings.TrimPrefix(set, "genres:")
		slides, err := sess.GenreSlider(ctx, kind)
		if err != nil {
			return nil, err
		}
		out := []tile{}
		for _, g := range slides {
			if len(g.Backdrops) == 0 || g.ID == 10770 || g.ID == 10763 || g.ID == 10767 || g.ID == 10766 {
				continue // skip TV Movie, News, Talk, Soap
			}
			name := orElse(genreName(kind, g.ID), g.Name)
			out = append(out, tile{Src: "genre:" + kind + ":" + strconv.Itoa(g.ID), Title: name, Image: g.Backdrops[0], Hue: hueFor(name)})
		}
		// Most loved genres first rather than alphabetical.
		order := map[string]int{"Action": 1, "Comedy": 2, "Sci-Fi": 3, "Horror": 4, "Animation": 5, "Drama": 6, "Thriller": 7,
			"Sci-Fi & Fantasy": 1, "Action & Adventure": 2, "Crime": 8, "Kids": 9}
		sort.SliceStable(out, func(i, j int) bool {
			oi, oj := order[out[i].Title], order[out[j].Title]
			if oi == 0 {
				oi = 99
			}
			if oj == 0 {
				oj = 99
			}
			return oi < oj
		})
		return out, nil
	case "brands":
		out := make([]tile, len(brands))
		var wg sync.WaitGroup
		for i, b := range brands {
			wg.Go(func() {
				t := tile{Src: b.kind + ":" + strconv.Itoa(b.id), Title: b.name, Caption: map[string]string{"studio": "MOVIES", "network": "SERIES"}[b.kind], Hue: hueFor(b.name)}
				v, err := s.seerr.cache.get(ctx, "brand:"+t.Src, 7*24*time.Hour, func(ctx context.Context) (any, error) {
					if b.kind == "studio" {
						return sess.Studio(ctx, b.id)
					}
					return sess.Network(ctx, b.id)
				})
				if err == nil {
					t.Logo = v.(*seerr.Company).LogoPath
				}
				out[i] = t
			})
		}
		wg.Wait()
		return out, nil
	case "moods", "world", "decades":
		prefix, list := "mood", moods(now)
		if set == "world" {
			prefix, list = "world", worldSets
		} else if set == "decades" {
			prefix, list = "decade", decades(now)
		}
		out := make([]tile, len(list))
		var wg sync.WaitGroup
		for i, m := range list {
			wg.Go(func() {
				t := tile{Src: prefix + ":" + m.id, Title: m.title, Caption: m.caption, Hue: hueFor(m.id)}
				d := applySort(m.d, m.kind, "", now)
				if p, err := sess.Discover(ctx, m.kind, d); err == nil {
					// A different title each day, from the top few.
					var picks []string
					for _, r := range p.Results {
						if r.BackdropPath != "" && len(picks) < 5 {
							picks = append(picks, r.BackdropPath)
						}
					}
					if len(picks) > 0 {
						t.Image = picks[now.YearDay()%len(picks)]
					}
				}
				out[i] = t
			})
		}
		wg.Wait()
		if set == "moods" {
			out = append([]tile{{Src: "surprise", Title: "Surprise me", Caption: "ROLL THE DICE", Hue: 38}}, out...)
		}
		return out, nil
	}
	return nil, errUnknownSet
}

// myRequests lists the profile's own requests with their artwork.
func (s *Server) myRequests(ctx context.Context, sess *seerrSession) (dList, error) {
	if sess.userID == 0 {
		if u, err := s.seerrUser(ctx, sess); err == nil {
			sess.userID = u.ID
		}
	}
	page, err := sess.Requests(ctx, 20, sess.userID)
	if err != nil {
		return dList{}, err
	}
	items := make([]*dItem, len(page.Results))
	var wg sync.WaitGroup
	for i, req := range page.Results {
		if req.Media == nil || !validKind(req.Type) {
			continue
		}
		wg.Go(func() {
			it, err := s.titleSummary(ctx, sess, req.Type, req.Media.TmdbID)
			if err != nil {
				return
			}
			it.Status, it.LibraryID = mediaStatus(req.Media)
			it.Request = map[int]string{seerr.RequestPending: "pending", seerr.RequestApproved: "approved",
				seerr.RequestDeclined: "declined", seerr.RequestFailed: "failed"}[req.Status]
			items[i] = &it
		})
	}
	wg.Wait()
	out := dList{Items: []dItem{}, Page: 1, Pages: 1}
	seen := map[string]bool{}
	for _, it := range items {
		if it != nil && !seen[it.Key] {
			seen[it.Key] = true
			out.Items = append(out.Items, *it)
		}
	}
	return out, nil
}

// titleSummary is a cached card for a title, without live status.
func (s *Server) titleSummary(ctx context.Context, sess *seerrSession, kind string, id int) (dItem, error) {
	v, err := s.seerr.cache.get(ctx, "summary:"+kind+":"+strconv.Itoa(id), time.Hour, func(ctx context.Context) (any, error) {
		if kind == "tv" {
			t, err := sess.TV(ctx, id)
			if err != nil {
				return nil, err
			}
			return toDItem(seerr.Result{ID: t.ID, MediaType: "tv", Name: t.Name, FirstAirDate: t.FirstAirDate, Overview: t.Overview,
				PosterPath: t.PosterPath, BackdropPath: t.BackdropPath, VoteAverage: t.VoteAverage, GenreIDs: genreIDs(t.Genres)}), nil
		}
		m, err := sess.Movie(ctx, id)
		if err != nil {
			return nil, err
		}
		return toDItem(seerr.Result{ID: m.ID, MediaType: "movie", Title: m.Title, ReleaseDate: m.ReleaseDate, Overview: m.Overview,
			PosterPath: m.PosterPath, BackdropPath: m.BackdropPath, VoteAverage: m.VoteAverage, GenreIDs: genreIDs(m.Genres)}), nil
	})
	if err != nil {
		return dItem{}, err
	}
	return v.(dItem), nil
}

func genreIDs(gs []seerr.Genre) []int {
	out := make([]int, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.ID)
	}
	return out
}

type dPerson struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Image string `json:"image,omitempty"`
}

type dSeason struct {
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Episodes int    `json:"episodes"`
	Year     int    `json:"year,omitempty"`
	Status   string `json:"status,omitempty"`
}

type dDownload struct {
	Progress float64 `json:"progress"`      // 0..1
	ETA      string  `json:"eta,omitempty"` // RFC 3339
}

type dTitle struct {
	dItem
	Tagline       string     `json:"tagline,omitempty"`
	Certification string     `json:"certification,omitempty"`
	Runtime       int        `json:"runtime,omitempty"` // minutes
	SeasonCount   int        `json:"seasonCount,omitempty"`
	ShowStatus    string     `json:"showStatus,omitempty"`
	Company       string     `json:"company,omitempty"` // studio or network
	Credit        string     `json:"credit,omitempty"`  // "Directed by …" / "Created by …"
	Cast          []dPerson  `json:"cast,omitempty"`
	Seasons       []dSeason  `json:"seasons,omitempty"`
	Trailer       string     `json:"trailer,omitempty"` // YouTube video id
	Download      *dDownload `json:"download,omitempty"`
	RequestedBy   string     `json:"requestedBy,omitempty"`
	CanRequest    bool       `json:"canRequest"`
	AutoApprove   bool       `json:"autoApprove"`
	// PartialSeasons means seasons can be requested one by one.
	PartialSeasons bool `json:"partialSeasons"`
}

func pathKind(r *http.Request) (string, int, bool) {
	kind := r.PathValue("type")
	id, err := strconv.Atoi(r.PathValue("id"))
	return kind, id, validKind(kind) && err == nil && id > 0
}

func (s *Server) discoverTitle(w http.ResponseWriter, r *http.Request) {
	kind, id, ok := pathKind(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		return s.loadTitle(ctx, sess, kind, id)
	})
}

func (s *Server) loadTitle(ctx context.Context, sess *seerrSession, kind string, id int) (*dTitle, error) {
	var t dTitle
	var mi *seerr.MediaInfo
	var credits seerr.Credits
	var videos []seerr.Video
	if kind == "tv" {
		tv, err := sess.TV(ctx, id)
		if err != nil {
			return nil, err
		}
		t.dItem = toDItem(seerr.Result{ID: tv.ID, MediaType: "tv", Name: tv.Name, FirstAirDate: tv.FirstAirDate, Overview: tv.Overview,
			PosterPath: tv.PosterPath, BackdropPath: tv.BackdropPath, VoteAverage: tv.VoteAverage, GenreIDs: genreIDs(tv.Genres), MediaInfo: tv.MediaInfo})
		t.Tagline, t.Certification, t.SeasonCount = tv.Tagline, tv.Certification("US"), tv.NumberOfSeasons
		t.ShowStatus = tv.Status
		if len(tv.EpisodeRunTime) > 0 {
			t.Runtime = tv.EpisodeRunTime[0]
		}
		if len(tv.Networks) > 0 {
			t.Company = tv.Networks[0].Name
		}
		if len(tv.CreatedBy) > 0 {
			var names []string
			for _, c := range tv.CreatedBy[:min(2, len(tv.CreatedBy))] {
				names = append(names, c.Name)
			}
			t.Credit = "Created by " + strings.Join(names, " & ")
		}
		mi, credits, videos = tv.MediaInfo, tv.Credits, tv.RelatedVideos
		t.Seasons = seasonStatuses(tv.Seasons, mi)
	} else {
		m, err := sess.Movie(ctx, id)
		if err != nil {
			return nil, err
		}
		t.dItem = toDItem(seerr.Result{ID: m.ID, MediaType: "movie", Title: m.Title, ReleaseDate: m.ReleaseDate, Overview: m.Overview,
			PosterPath: m.PosterPath, BackdropPath: m.BackdropPath, VoteAverage: m.VoteAverage, GenreIDs: genreIDs(m.Genres), MediaInfo: m.MediaInfo})
		t.Tagline, t.Certification, t.Runtime = m.Tagline, m.Certification("US"), m.Runtime
		if len(m.Companies) > 0 {
			t.Company = m.Companies[0].Name
		}
		var directors []string
		for _, c := range m.Credits.Crew {
			if c.Job == "Director" && len(directors) < 2 {
				directors = append(directors, c.Name)
			}
		}
		if len(directors) > 0 {
			t.Credit = "Directed by " + strings.Join(directors, " & ")
		}
		mi, credits, videos = m.MediaInfo, m.Credits, m.RelatedVideos
	}
	for _, c := range credits.Cast {
		if len(t.Cast) == 20 {
			break
		}
		t.Cast = append(t.Cast, dPerson{ID: c.ID, Name: c.Name, Role: c.Character, Image: c.ProfilePath})
	}
	for _, v := range videos {
		if v.Site == "YouTube" && v.Type == "Trailer" {
			t.Trailer = v.Key
			break
		}
	}
	if mi != nil {
		t.Download = downloadProgress(mi.DownloadStatus)
		for _, req := range mi.Requests {
			if req.Status != seerr.RequestDeclined && req.RequestedBy != nil {
				t.RequestedBy = req.RequestedBy.DisplayName
				break
			}
		}
	}
	if u, err := s.seerrUser(ctx, sess); err == nil {
		t.CanRequest, t.AutoApprove = u.CanRequest(kind), u.AutoApproved(kind)
	}
	if ps, err := s.seerrSettings(ctx, sess.BaseURL); err == nil {
		t.PartialSeasons = ps.PartialRequestsEnabled
		if !ps.EnableSpecialEpisodes && len(t.Seasons) > 0 && t.Seasons[0].Number == 0 {
			t.Seasons = t.Seasons[1:]
		}
	}
	return &t, nil
}

// seasonStatuses merges availability with open requests for each season.
func seasonStatuses(seasons []seerr.Season, mi *seerr.MediaInfo) []dSeason {
	avail := map[int]int{}
	requested := map[int]int{}
	if mi != nil {
		for _, ss := range mi.Seasons {
			avail[ss.SeasonNumber] = ss.Status
		}
		for _, req := range mi.Requests {
			if req.Status == seerr.RequestDeclined || req.Status == seerr.RequestFailed {
				continue
			}
			for _, ss := range req.Seasons {
				if req.Status == seerr.RequestApproved || requested[ss.SeasonNumber] == 0 {
					requested[ss.SeasonNumber] = req.Status
				}
			}
		}
	}
	out := []dSeason{}
	for _, se := range seasons {
		ds := dSeason{Number: se.SeasonNumber, Name: se.Name, Episodes: se.EpisodeCount, Year: yearOf(se.AirDate)}
		switch avail[se.SeasonNumber] {
		case seerr.MediaAvailable:
			ds.Status = "available"
		case seerr.MediaPartial:
			ds.Status = "partial"
		case seerr.MediaProcessing:
			ds.Status = "processing"
		case seerr.MediaPending:
			ds.Status = "requested"
		}
		if ds.Status == "" {
			switch requested[se.SeasonNumber] {
			case seerr.RequestPending:
				ds.Status = "requested"
			case seerr.RequestApproved:
				ds.Status = "processing"
			}
		}
		out = append(out, ds)
	}
	return out
}

func downloadProgress(ds []seerr.DownloadStatus) *dDownload {
	var size, left int64
	var eta string
	for _, d := range ds {
		size += d.Size
		left += d.SizeLeft
		if d.EstimatedCompletionTime != "" && (eta == "" || d.EstimatedCompletionTime > eta) {
			eta = d.EstimatedCompletionTime
		}
	}
	if size <= 0 || left <= 0 {
		return nil
	}
	return &dDownload{Progress: float64(size-left) / float64(size), ETA: eta}
}

func (s *Server) discoverRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type    string `json:"type"`
		ID      int    `json:"id"`
		Seasons []int  `json:"seasons"`
	}
	if err := readJSON(r, &body); err != nil || !validKind(body.Type) || body.ID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		nr := seerr.NewRequest{MediaType: body.Type, MediaID: body.ID}
		if body.Type == "tv" && len(body.Seasons) > 0 {
			nr.Seasons = body.Seasons
		}
		if _, err := sess.CreateRequest(ctx, nr); err != nil {
			return nil, err
		}
		// Statuses changed: listings must show the new badge.
		s.seerr.cache.clear()
		s.notifyRequestsChanged()
		return s.loadTitle(ctx, sess, body.Type, body.ID)
	})
}

type dPersonDetail struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	Biography  string  `json:"biography,omitempty"`
	Born       string  `json:"born,omitempty"`
	Died       string  `json:"died,omitempty"`
	Place      string  `json:"place,omitempty"`
	Image      string  `json:"image,omitempty"`
	Department string  `json:"department,omitempty"`
	Credits    []dItem `json:"credits"`
}

func (s *Server) discoverPerson(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		p, err := sess.Person(ctx, id)
		if err != nil {
			return nil, err
		}
		pc, err := sess.PersonCredits(ctx, id)
		if err != nil {
			return nil, err
		}
		out := dPersonDetail{ID: p.ID, Name: p.Name, Biography: p.Biography, Born: p.Birthday, Died: p.Deathday,
			Place: p.PlaceOfBirth, Image: p.ProfilePath, Department: p.KnownForDepartment, Credits: []dItem{}}
		// Best known work first: the most voted-on titles.
		all := append(pc.Cast, pc.Crew...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].VoteCount > all[j].VoteCount })
		seen := map[string]bool{}
		for _, c := range all {
			it := toDItem(c)
			if !validKind(it.Type) || it.Poster == "" || seen[it.Key] {
				continue
			}
			// Talk-show and award-show appearances drown out real roles.
			if slices.ContainsFunc(c.GenreIDs, func(g int) bool { return g == 10767 || g == 10763 }) {
				continue
			}
			seen[it.Key] = true
			out.Credits = append(out.Credits, it)
			if len(out.Credits) == 60 {
				break
			}
		}
		return out, nil
	})
}

func (s *Server) discoverSearch(w http.ResponseWriter, r *http.Request) {
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		writeJSON(w, http.StatusOK, dList{Items: []dItem{}})
		return
	}
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		p, err := sess.Search(ctx, term, 1)
		if err != nil {
			return nil, err
		}
		return toDList(p, true), nil
	})
}

var surpriseGenres = map[string][]int{
	"movie": {28, 12, 16, 35, 80, 18, 14, 27, 9648, 10749, 878, 53},
	"tv":    {10759, 16, 35, 80, 18, 9648, 10765},
}

// discoverSurprise picks a well-liked title you don't have yet.
func (s *Server) discoverSurprise(w http.ResponseWriter, r *http.Request) {
	s.withSeerr(w, r, func(ctx context.Context, sess *seerrSession) (any, error) {
		for range 3 {
			kind := "movie"
			if rand.IntN(10) < 3 {
				kind = "tv"
			}
			gs := surpriseGenres[kind]
			p, err := sess.Discover(ctx, kind, seerr.Discover{
				Genre: strconv.Itoa(gs[rand.IntN(len(gs))]), VoteGte: 7.2, VoteCountGt: 800,
				SortBy: "popularity.desc", Page: 1 + rand.IntN(5),
			})
			if err != nil {
				return nil, err
			}
			var picks []dItem
			for _, it := range toDList(p, false).Items {
				if it.Status != "available" && it.Backdrop != "" {
					picks = append(picks, it)
				}
			}
			if len(picks) > 0 {
				return picks[rand.IntN(len(picks))], nil
			}
		}
		return nil, &seerr.APIError{Status: http.StatusNotFound, Message: "nothing found"}
	})
}
