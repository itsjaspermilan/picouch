package seerr

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Media availability (MediaInfo.Status and season statuses).
const (
	MediaUnknown    = 1
	MediaPending    = 2
	MediaProcessing = 3
	MediaPartial    = 4
	MediaAvailable  = 5
	MediaDeleted    = 6
)

// Request approval states (Request.Status).
const (
	RequestPending  = 1
	RequestApproved = 2
	RequestDeclined = 3
	RequestFailed   = 4
)

// MediaInfo is Seerr's record of a title: whether it's in the library or requested.
type MediaInfo struct {
	ID              int              `json:"id"`
	TmdbID          int              `json:"tmdbId"`
	MediaType       string           `json:"mediaType"`
	Status          int              `json:"status"`
	JellyfinMediaID string           `json:"jellyfinMediaId"`
	Seasons         []SeasonStatus   `json:"seasons"`
	Requests        []Request        `json:"requests"`
	DownloadStatus  []DownloadStatus `json:"downloadStatus"`
}

type SeasonStatus struct {
	SeasonNumber int `json:"seasonNumber"`
	Status       int `json:"status"`
}

// DownloadStatus is an item in the download client's queue.
type DownloadStatus struct {
	Size                    int64  `json:"size"`
	SizeLeft                int64  `json:"sizeLeft"`
	TimeLeft                string `json:"timeLeft"`
	EstimatedCompletionTime string `json:"estimatedCompletionTime"`
	Status                  string `json:"status"`
	Title                   string `json:"title"`
}

// Result is a movie, show or person in discover and search listings.
type Result struct {
	ID               int        `json:"id"`
	MediaType        string     `json:"mediaType"` // "movie", "tv" or "person"
	Title            string     `json:"title"`
	Name             string     `json:"name"`
	ReleaseDate      string     `json:"releaseDate"`
	FirstAirDate     string     `json:"firstAirDate"`
	Overview         string     `json:"overview"`
	PosterPath       string     `json:"posterPath"`
	BackdropPath     string     `json:"backdropPath"`
	ProfilePath      string     `json:"profilePath"`
	VoteAverage      float64    `json:"voteAverage"`
	VoteCount        int        `json:"voteCount"`
	Popularity       float64    `json:"popularity"`
	GenreIDs         []int      `json:"genreIds"`
	OriginalLanguage string     `json:"originalLanguage"`
	Character        string     `json:"character"`
	Job              string     `json:"job"`
	MediaInfo        *MediaInfo `json:"mediaInfo"`
}

type Page struct {
	Page         int      `json:"page"`
	TotalPages   int      `json:"totalPages"`
	TotalResults int      `json:"totalResults"`
	Results      []Result `json:"results"`
}

// withType fills in MediaType for endpoints that list a single kind.
func (p *Page) withType(kind string) *Page {
	for i := range p.Results {
		if p.Results[i].MediaType == "" {
			p.Results[i].MediaType = kind
		}
	}
	return p
}

// Trending lists what's popular right now; mediaType is "all", "movie" or "tv", window "day" or "week".
func (c *Client) Trending(ctx context.Context, page int, mediaType, window string) (*Page, error) {
	q := pageQuery(page)
	if mediaType != "" {
		q.Set("mediaType", mediaType)
	}
	if window != "" {
		q.Set("timeWindow", window)
	}
	var p Page
	err := c.get(ctx, "/discover/trending", q, &p)
	return &p, err
}

// Discover filters TMDB's catalogue. Zero values are left out.
type Discover struct {
	Page        int
	Genre       string // TMDB genre ids; "," means all of, "|" any of
	Studio      int    // movies only
	Network     int    // shows only
	Keywords    string
	SortBy      string // e.g. "popularity.desc", "vote_average.desc"
	DateGte     string // YYYY-MM-DD (release date for movies, first air date for shows)
	DateLte     string
	RuntimeGte  int
	RuntimeLte  int
	VoteGte     float64
	VoteCountGt int
	VoteCountLt int
	Language    string // original language, ISO 639-1
}

func (d Discover) values(kind string) url.Values {
	q := pageQuery(d.Page)
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	num := func(k string, v int) {
		if v > 0 {
			q.Set(k, strconv.Itoa(v))
		}
	}
	set("genre", d.Genre)
	set("keywords", d.Keywords)
	set("sortBy", d.SortBy)
	set("language", d.Language)
	if kind == "movie" {
		num("studio", d.Studio)
		set("primaryReleaseDateGte", d.DateGte)
		set("primaryReleaseDateLte", d.DateLte)
	} else {
		num("network", d.Network)
		set("firstAirDateGte", d.DateGte)
		set("firstAirDateLte", d.DateLte)
	}
	num("withRuntimeGte", d.RuntimeGte)
	num("withRuntimeLte", d.RuntimeLte)
	num("voteCountGte", d.VoteCountGt)
	num("voteCountLte", d.VoteCountLt)
	if d.VoteGte > 0 {
		q.Set("voteAverageGte", strconv.FormatFloat(d.VoteGte, 'f', 1, 64))
	}
	return q
}

// DiscoverMovies or DiscoverTV, by kind ("movie" or "tv").
func (c *Client) Discover(ctx context.Context, kind string, d Discover) (*Page, error) {
	path := "/discover/movies"
	if kind == "tv" {
		path = "/discover/tv"
	}
	var p Page
	err := c.get(ctx, path, d.values(kind), &p)
	return p.withType(kind), err
}

// Upcoming lists movies or shows coming out soon.
func (c *Client) Upcoming(ctx context.Context, kind string, page int) (*Page, error) {
	path := "/discover/movies/upcoming"
	if kind == "tv" {
		path = "/discover/tv/upcoming"
	}
	var p Page
	err := c.get(ctx, path, pageQuery(page), &p)
	return p.withType(kind), err
}

// GenreSlide is a genre with backdrops of popular titles in it.
type GenreSlide struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Backdrops []string `json:"backdrops"`
}

func (c *Client) GenreSlider(ctx context.Context, kind string) ([]GenreSlide, error) {
	var out []GenreSlide
	err := c.get(ctx, "/discover/genreslider/"+kind, nil, &out)
	return out, err
}

// Company is a studio or TV network.
type Company struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	LogoPath string `json:"logoPath"`
}

func (c *Client) Studio(ctx context.Context, id int) (*Company, error) {
	var co Company
	err := c.get(ctx, "/studio/"+strconv.Itoa(id), nil, &co)
	return &co, err
}

func (c *Client) Network(ctx context.Context, id int) (*Company, error) {
	var co Company
	err := c.get(ctx, "/network/"+strconv.Itoa(id), nil, &co)
	return &co, err
}

// Search finds movies, shows and people.
func (c *Client) Search(ctx context.Context, query string, page int) (*Page, error) {
	q := pageQuery(page)
	q.Set("query", query)
	var p Page
	err := c.get(ctx, "/search", q, &p)
	return &p, err
}

// Recommendations lists titles people who liked this also liked.
func (c *Client) Recommendations(ctx context.Context, kind string, id, page int) (*Page, error) {
	var p Page
	err := c.get(ctx, "/"+kind+"/"+strconv.Itoa(id)+"/recommendations", pageQuery(page), &p)
	return p.withType(kind), err
}

// Similar lists titles with similar genres and keywords.
func (c *Client) Similar(ctx context.Context, kind string, id, page int) (*Page, error) {
	var p Page
	err := c.get(ctx, "/"+kind+"/"+strconv.Itoa(id)+"/similar", pageQuery(page), &p)
	return p.withType(kind), err
}

type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Cast struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profilePath"`
}

type Crew struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	ProfilePath string `json:"profilePath"`
}

type Credits struct {
	Cast []Cast `json:"cast"`
	Crew []Crew `json:"crew"`
}

type Video struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Site string `json:"site"`
	Type string `json:"type"` // "Trailer", "Teaser", "Featurette", …
	URL  string `json:"url"`
}

type Movie struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	// OriginalLanguage is the ISO 639-1 code of the language it was made in.
	OriginalLanguage string    `json:"originalLanguage"`
	Tagline          string    `json:"tagline"`
	Overview         string    `json:"overview"`
	ReleaseDate      string    `json:"releaseDate"`
	Runtime          int       `json:"runtime"` // minutes
	Status           string    `json:"status"`
	VoteAverage      float64   `json:"voteAverage"`
	Genres           []Genre   `json:"genres"`
	PosterPath       string    `json:"posterPath"`
	BackdropPath     string    `json:"backdropPath"`
	Credits          Credits   `json:"credits"`
	RelatedVideos    []Video   `json:"relatedVideos"`
	Companies        []Company `json:"productionCompanies"`
	Releases         struct {
		Results []struct {
			Country      string `json:"iso_3166_1"`
			ReleaseDates []struct {
				Certification string `json:"certification"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"releases"`
	Collection *struct {
		ID           int    `json:"id"`
		Name         string `json:"name"`
		PosterPath   string `json:"posterPath"`
		BackdropPath string `json:"backdropPath"`
	} `json:"collection"`
	MediaInfo *MediaInfo `json:"mediaInfo"`
}

// Certification returns the rating (e.g. "PG-13") for a country, falling back to the US.
func (m *Movie) Certification(country string) string {
	find := func(cc string) string {
		for _, r := range m.Releases.Results {
			if r.Country != cc {
				continue
			}
			for _, d := range r.ReleaseDates {
				if d.Certification != "" {
					return d.Certification
				}
			}
		}
		return ""
	}
	if c := find(country); c != "" {
		return c
	}
	return find("US")
}

type Season struct {
	ID           int    `json:"id"`
	SeasonNumber int    `json:"seasonNumber"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episodeCount"`
	AirDate      string `json:"airDate"`
	PosterPath   string `json:"posterPath"`
}

type TV struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// OriginalLanguage is the ISO 639-1 code of the language it was made in.
	OriginalLanguage string    `json:"originalLanguage"`
	Tagline          string    `json:"tagline"`
	Overview         string    `json:"overview"`
	FirstAirDate     string    `json:"firstAirDate"`
	LastAirDate      string    `json:"lastAirDate"`
	EpisodeRunTime   []int     `json:"episodeRunTime"`
	NumberOfSeasons  int       `json:"numberOfSeasons"`
	NumberOfEpisodes int       `json:"numberOfEpisodes"`
	Status           string    `json:"status"` // "Returning Series", "Ended", …
	InProduction     bool      `json:"inProduction"`
	VoteAverage      float64   `json:"voteAverage"`
	Genres           []Genre   `json:"genres"`
	PosterPath       string    `json:"posterPath"`
	BackdropPath     string    `json:"backdropPath"`
	Seasons          []Season  `json:"seasons"`
	Networks         []Company `json:"networks"`
	CreatedBy        []Crew    `json:"createdBy"`
	Credits          Credits   `json:"credits"`
	RelatedVideos    []Video   `json:"relatedVideos"`
	ContentRatings   struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"contentRatings"`
	MediaInfo *MediaInfo `json:"mediaInfo"`
}

// Certification returns the rating (e.g. "TV-MA") for a country, falling back to the US.
func (t *TV) Certification(country string) string {
	var us string
	for _, r := range t.ContentRatings.Results {
		if r.Country == country && r.Rating != "" {
			return r.Rating
		}
		if r.Country == "US" && us == "" {
			us = r.Rating
		}
	}
	return us
}

func (c *Client) Movie(ctx context.Context, id int) (*Movie, error) {
	var m Movie
	err := c.get(ctx, "/movie/"+strconv.Itoa(id), nil, &m)
	return &m, err
}

func (c *Client) TV(ctx context.Context, id int) (*TV, error) {
	var t TV
	err := c.get(ctx, "/tv/"+strconv.Itoa(id), nil, &t)
	return &t, err
}

type Person struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	Biography          string `json:"biography"`
	Birthday           string `json:"birthday"`
	Deathday           string `json:"deathday"`
	PlaceOfBirth       string `json:"placeOfBirth"`
	ProfilePath        string `json:"profilePath"`
	KnownForDepartment string `json:"knownForDepartment"`
}

type PersonCredits struct {
	Cast []Result `json:"cast"`
	Crew []Result `json:"crew"`
}

func (c *Client) Person(ctx context.Context, id int) (*Person, error) {
	var p Person
	err := c.get(ctx, "/person/"+strconv.Itoa(id), nil, &p)
	return &p, err
}

func (c *Client) PersonCredits(ctx context.Context, id int) (*PersonCredits, error) {
	var pc PersonCredits
	err := c.get(ctx, "/person/"+strconv.Itoa(id)+"/combined_credits", nil, &pc)
	return &pc, err
}

type Request struct {
	ID          int            `json:"id"`
	Status      int            `json:"status"`
	Type        string         `json:"type"`
	CreatedAt   string         `json:"createdAt"`
	UpdatedAt   string         `json:"updatedAt"`
	Media       *MediaInfo     `json:"media"`
	Seasons     []SeasonStatus `json:"seasons"`
	RequestedBy *User          `json:"requestedBy"`
}

type RequestPage struct {
	PageInfo struct {
		Pages   int `json:"pages"`
		Results int `json:"results"`
	} `json:"pageInfo"`
	Results []Request `json:"results"`
}

// Requests lists requests, newest activity first. requestedBy limits it to one user (0 = everyone visible).
func (c *Client) Requests(ctx context.Context, take, requestedBy int) (*RequestPage, error) {
	q := url.Values{"take": {strconv.Itoa(take)}, "sort": {"modified"}, "filter": {"all"}}
	if requestedBy > 0 {
		q.Set("requestedBy", strconv.Itoa(requestedBy))
	}
	var p RequestPage
	err := c.get(ctx, "/request", q, &p)
	return &p, err
}

// NewRequest asks for a movie, or for seasons of a show (nil Seasons means all).
type NewRequest struct {
	MediaType string `json:"mediaType"`
	MediaID   int    `json:"mediaId"`
	Seasons   any    `json:"seasons,omitempty"`
}

func (c *Client) CreateRequest(ctx context.Context, nr NewRequest) (*Request, error) {
	if nr.MediaType == "tv" && nr.Seasons == nil {
		nr.Seasons = "all"
	}
	var r Request
	_, err := c.do(ctx, http.MethodPost, "/request", nil, nr, &r)
	return &r, err
}
