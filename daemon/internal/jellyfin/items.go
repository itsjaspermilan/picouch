package jellyfin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Item is the subset of Jellyfin's BaseItemDto that PiCouch uses.
type Item struct {
	ID                      string                              `json:"Id"`
	Name                    string                              `json:"Name"`
	Type                    string                              `json:"Type"`
	CollectionType          string                              `json:"CollectionType"`
	Overview                string                              `json:"Overview"`
	Taglines                []string                            `json:"Taglines"`
	Genres                  []string                            `json:"Genres"`
	ProductionYear          int                                 `json:"ProductionYear"`
	PremiereDate            string                              `json:"PremiereDate"`
	EndDate                 string                              `json:"EndDate"`
	Status                  string                              `json:"Status"`
	OfficialRating          string                              `json:"OfficialRating"`
	CommunityRating         float64                             `json:"CommunityRating"`
	CriticRating            float64                             `json:"CriticRating"`
	RunTimeTicks            int64                               `json:"RunTimeTicks"`
	IndexNumber             *int                                `json:"IndexNumber"`
	IndexNumberEnd          *int                                `json:"IndexNumberEnd"`
	ParentIndexNumber       *int                                `json:"ParentIndexNumber"`
	SeriesID                string                              `json:"SeriesId"`
	SeriesName              string                              `json:"SeriesName"`
	SeasonID                string                              `json:"SeasonId"`
	SeriesPrimaryImageTag   string                              `json:"SeriesPrimaryImageTag"`
	ChildCount              int                                 `json:"ChildCount"`
	ImageTags               map[string]string                   `json:"ImageTags"`
	BackdropImageTags       []string                            `json:"BackdropImageTags"`
	ParentBackdropItemID    string                              `json:"ParentBackdropItemId"`
	ParentBackdropImageTags []string                            `json:"ParentBackdropImageTags"`
	ParentLogoItemID        string                              `json:"ParentLogoItemId"`
	ParentLogoImageTag      string                              `json:"ParentLogoImageTag"`
	ParentThumbItemID       string                              `json:"ParentThumbItemId"`
	ParentThumbImageTag     string                              `json:"ParentThumbImageTag"`
	Album                   string                              `json:"Album"`
	AlbumID                 string                              `json:"AlbumId"`
	AlbumArtist             string                              `json:"AlbumArtist"`
	AlbumPrimaryImageTag    string                              `json:"AlbumPrimaryImageTag"`
	Artists                 []string                            `json:"Artists"`
	ArtistItems             []NameID                            `json:"ArtistItems"`
	AlbumArtists            []NameID                            `json:"AlbumArtists"`
	NormalizationGain       *float64                            `json:"NormalizationGain"`
	UserData                *UserData                           `json:"UserData"`
	People                  []Person                            `json:"People"`
	Studios                 []NameID                            `json:"Studios"`
	MediaStreams            []MediaStream                       `json:"MediaStreams"`
	MediaSources            []MediaSource                       `json:"MediaSources"`
	Trickplay               map[string]map[string]TrickplayInfo `json:"Trickplay"`
	ProviderIDs             map[string]string                   `json:"ProviderIds"`
	// Live TV: a channel's number and what's on now; a programme's channel and times.
	ChannelNumber  string `json:"ChannelNumber"`
	ChannelID      string `json:"ChannelId"`
	StartDate      string `json:"StartDate"`
	EpisodeTitle   string `json:"EpisodeTitle"`
	CurrentProgram *Item  `json:"CurrentProgram"`
	RemoteTrailers []struct {
		URL string `json:"Url"`
	} `json:"RemoteTrailers"`
}

type UserData struct {
	PlayedPercentage      float64 `json:"PlayedPercentage"`
	PlaybackPositionTicks int64   `json:"PlaybackPositionTicks"`
	UnplayedItemCount     int     `json:"UnplayedItemCount"`
	Played                bool    `json:"Played"`
	IsFavorite            bool    `json:"IsFavorite"`
	LastPlayedDate        string  `json:"LastPlayedDate"`
}

type Person struct {
	ID              string `json:"Id"`
	Name            string `json:"Name"`
	Role            string `json:"Role"`
	Type            string `json:"Type"`
	PrimaryImageTag string `json:"PrimaryImageTag"`
}

type NameID struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
}

type MediaStream struct {
	Index                int    `json:"Index"`
	Type                 string `json:"Type"`
	Title                string `json:"Title"`
	DeliveryMethod       string `json:"DeliveryMethod"`
	DeliveryURL          string `json:"DeliveryUrl"`
	IsTextSubtitleStream bool   `json:"IsTextSubtitleStream"`
	Codec                string `json:"Codec"`
	Language             string `json:"Language"`
	DisplayTitle         string `json:"DisplayTitle"`
	Width                int    `json:"Width"`
	Height               int    `json:"Height"`
	Channels             int    `json:"Channels"`
	VideoRange           string `json:"VideoRange"`
	IsDefault            bool   `json:"IsDefault"`
	IsExternal           bool   `json:"IsExternal"`
	IsForced             bool   `json:"IsForced"`
	ChannelLayout        string `json:"ChannelLayout"`
}

// ItemsPage is a paged item query result.
type ItemsPage struct {
	Items            []Item `json:"Items"`
	TotalRecordCount int    `json:"TotalRecordCount"`
}

// ListFields are the extra fields requested for cards and rows.
const ListFields = "Overview,Genres,ProductionYear,PremiereDate,ChildCount,Taglines"

// PlayFields are the extra fields the player needs.
const PlayFields = "Overview,Trickplay,ParentId,ProviderIds"

// DetailFields are the extra fields requested for a detail page.
const DetailFields = ListFields + ",People,Studios,MediaStreams,RemoteTrailers,OfficialRating,CriticRating"

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return c.do(ctx, http.MethodGet, path, nil, out)
}

func listQuery(userID string, limit int) url.Values {
	q := url.Values{}
	q.Set("userId", userID)
	q.Set("fields", ListFields)
	q.Set("enableImageTypes", "Primary,Backdrop,Thumb,Logo")
	q.Set("imageTypeLimit", "1")
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return q
}

// Views returns the user's top-level libraries.
func (c *Client) Views(ctx context.Context, userID string) ([]Item, error) {
	var page ItemsPage
	err := c.get(ctx, "/UserViews", url.Values{"userId": {userID}}, &page)
	return page.Items, err
}

// Resume returns partly watched movies and episodes.
func (c *Client) Resume(ctx context.Context, userID string, limit int) ([]Item, error) {
	q := listQuery(userID, limit)
	q.Set("mediaTypes", "Video")
	q.Set("enableTotalRecordCount", "false")
	var page ItemsPage
	err := c.get(ctx, "/UserItems/Resume", q, &page)
	return page.Items, err
}

// NextUp returns the next episode of shows in progress, or of one show when seriesID is set.
// With resumable, a partly watched episode counts as "next".
func (c *Client) NextUp(ctx context.Context, userID, seriesID string, limit int, resumable bool) ([]Item, error) {
	q := listQuery(userID, limit)
	q.Set("enableTotalRecordCount", "false")
	q.Set("disableFirstEpisode", "false")
	q.Set("enableResumable", strconv.FormatBool(resumable))
	q.Set("enableRewatching", "false")
	if seriesID != "" {
		q.Set("seriesId", seriesID)
	}
	var page ItemsPage
	err := c.get(ctx, "/Shows/NextUp", q, &page)
	return page.Items, err
}

// Latest returns recently added items in a library; episodes are grouped into their series.
func (c *Client) Latest(ctx context.Context, userID, parentID string, limit int) ([]Item, error) {
	q := listQuery(userID, limit)
	q.Set("parentId", parentID)
	q.Set("groupItems", "true")
	var items []Item
	err := c.get(ctx, "/Items/Latest", q, &items)
	return items, err
}

// ItemQuery filters a recursive item listing.
type ItemQuery struct {
	Types         string // e.g. "Movie" or "Series"
	ParentID      string
	SearchTerm    string
	Genre         string
	PersonID      string
	SortBy        string
	SortOrder     string
	Start         int
	Limit         int
	Filters       string // e.g. "IsUnplayed"
	ArtistID      string // tracks or albums the artist appears on
	AlbumArtistID string // albums (or their tracks) credited to the artist
	IDs           string // comma-separated item IDs
	Fields        string // extra fields instead of ListFields
}

func (c *Client) Items(ctx context.Context, userID string, iq ItemQuery) (*ItemsPage, error) {
	q := listQuery(userID, iq.Limit)
	if iq.Fields != "" {
		q.Set("fields", iq.Fields)
	}
	q.Set("recursive", "true")
	q.Set("includeItemTypes", iq.Types)
	if iq.ParentID != "" {
		q.Set("parentId", iq.ParentID)
	}
	if iq.SearchTerm != "" {
		q.Set("searchTerm", iq.SearchTerm)
	}
	if iq.PersonID != "" {
		q.Set("personIds", iq.PersonID)
	}
	if iq.Genre != "" {
		q.Set("genres", iq.Genre)
	}
	if iq.SortBy != "" {
		q.Set("sortBy", iq.SortBy)
		q.Set("sortOrder", iq.SortOrder)
	}
	if iq.Filters != "" {
		q.Set("filters", iq.Filters)
	}
	if iq.ArtistID != "" {
		q.Set("artistIds", iq.ArtistID)
	}
	if iq.AlbumArtistID != "" {
		q.Set("albumArtistIds", iq.AlbumArtistID)
	}
	if iq.IDs != "" {
		q.Set("ids", iq.IDs)
	}
	if iq.Start > 0 {
		q.Set("startIndex", strconv.Itoa(iq.Start))
	}
	var page ItemsPage
	if err := c.get(ctx, "/Items", q, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// Item returns one item with detail fields.
func (c *Client) Item(ctx context.Context, userID, itemID string) (*Item, error) {
	return c.ItemWithFields(ctx, userID, itemID, DetailFields)
}

func (c *Client) ItemWithFields(ctx context.Context, userID, itemID, fields string) (*Item, error) {
	q := url.Values{"userId": {userID}, "fields": {fields}}
	var it Item
	if err := c.get(ctx, "/Items/"+url.PathEscape(itemID), q, &it); err != nil {
		return nil, err
	}
	return &it, nil
}

// Seasons lists a show's seasons.
func (c *Client) Seasons(ctx context.Context, userID, seriesID string) ([]Item, error) {
	q := listQuery(userID, 0)
	var page ItemsPage
	err := c.get(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Seasons", q, &page)
	return page.Items, err
}

// Episodes lists a show's episodes, optionally for one season.
func (c *Client) Episodes(ctx context.Context, userID, seriesID, seasonID string) ([]Item, error) {
	q := listQuery(userID, 0)
	if seasonID != "" {
		q.Set("seasonId", seasonID)
	}
	var page ItemsPage
	err := c.get(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Episodes", q, &page)
	return page.Items, err
}

// SetPlayed marks an item (or a whole show/season) watched or unwatched.
func (c *Client) SetPlayed(ctx context.Context, userID, itemID string, played bool) error {
	method := http.MethodPost
	if !played {
		method = http.MethodDelete
	}
	return c.do(ctx, method, "/UserPlayedItems/"+url.PathEscape(itemID)+"?userId="+url.QueryEscape(userID), nil, nil)
}

// SetFavorite adds or removes an item from the user's favourites.
func (c *Client) SetFavorite(ctx context.Context, userID, itemID string, fav bool) error {
	method := http.MethodPost
	if !fav {
		method = http.MethodDelete
	}
	return c.do(ctx, method, "/UserFavoriteItems/"+url.PathEscape(itemID)+"?userId="+url.QueryEscape(userID), nil, nil)
}

// RecentlyWatched returns movies and shows the user watched lately, newest first,
// with their provider IDs (episodes are folded into their show).
func (c *Client) RecentlyWatched(ctx context.Context, userID string, limit int) ([]Item, error) {
	q := url.Values{
		"userId": {userID}, "recursive": {"true"}, "includeItemTypes": {"Movie,Episode"},
		"sortBy": {"DatePlayed"}, "sortOrder": {"Descending"}, "filters": {"IsPlayed"},
		"fields": {"ProviderIds"}, "limit": {"40"}, "enableImageTypes": {"Primary"}, "imageTypeLimit": {"1"},
	}
	var played ItemsPage
	if err := c.get(ctx, "/Items", q, &played); err != nil {
		return nil, err
	}
	resume, err := c.Resume(ctx, userID, 10)
	if err != nil {
		return nil, err
	}
	var out []Item
	seen := map[string]bool{}
	var seriesIDs []string
	for _, it := range append(resume, played.Items...) {
		key := it.ID
		if it.Type == "Episode" {
			key = it.SeriesID
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if it.Type == "Episode" {
			out = append(out, Item{ID: it.SeriesID, Type: "Series", Name: it.SeriesName})
			seriesIDs = append(seriesIDs, it.SeriesID)
		} else {
			out = append(out, it)
		}
		if len(out) == limit {
			break
		}
	}
	// Episodes carry their own provider IDs; fetch the shows' IDs in one go.
	if len(seriesIDs) > 0 {
		var shows ItemsPage
		err := c.get(ctx, "/Items", url.Values{"userId": {userID}, "ids": {strings.Join(seriesIDs, ",")}, "fields": {"ProviderIds"}}, &shows)
		if err != nil {
			return nil, err
		}
		ids := map[string]map[string]string{}
		for _, s := range shows.Items {
			ids[s.ID] = s.ProviderIDs
		}
		for i := range out {
			if out[i].Type == "Series" {
				out[i].ProviderIDs = ids[out[i].ID]
			}
		}
	}
	return out, nil
}

// Similar returns titles like the given one.
func (c *Client) Similar(ctx context.Context, userID, itemID string, limit int) ([]Item, error) {
	q := listQuery(userID, limit)
	var page ItemsPage
	err := c.get(ctx, "/Items/"+url.PathEscape(itemID)+"/Similar", q, &page)
	return page.Items, err
}

// AlbumArtists lists the artists that have albums of their own (not every guest).
func (c *Client) AlbumArtists(ctx context.Context, userID string, iq ItemQuery) (*ItemsPage, error) {
	q := listQuery(userID, iq.Limit)
	if iq.SortBy != "" {
		q.Set("sortBy", iq.SortBy)
		q.Set("sortOrder", iq.SortOrder)
	}
	if iq.Start > 0 {
		q.Set("startIndex", strconv.Itoa(iq.Start))
	}
	var page ItemsPage
	if err := c.get(ctx, "/Artists/AlbumArtists", q, &page); err != nil {
		return nil, err
	}
	return &page, nil
}
