package jellyfin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// DeviceProfile tells Jellyfin what the player can play natively so it only
// transcodes what it has to.
type DeviceProfile struct {
	Name                string
	MaxStreamingBitrate int
	MaxStaticBitrate    int
	DirectPlayProfiles  []DirectPlayProfile
	TranscodingProfiles []TranscodingProfile
	CodecProfiles       []CodecProfile
	SubtitleProfiles    []SubtitleProfile
}

type DirectPlayProfile struct {
	Type       string
	Container  string
	VideoCodec string `json:",omitempty"`
	AudioCodec string `json:",omitempty"`
}

type TranscodingProfile struct {
	Type                string
	Container           string
	VideoCodec          string
	AudioCodec          string
	Protocol            string
	Context             string
	MaxAudioChannels    string
	MinSegments         int
	BreakOnNonKeyFrames bool
}

type CodecProfile struct {
	Type       string
	Codec      string
	Conditions []ProfileCondition
}

type ProfileCondition struct {
	Condition  string
	Property   string
	Value      string
	IsRequired bool
}

type SubtitleProfile struct {
	Format string
	Method string
}

// PiProfile describes mpv on a Raspberry Pi 5. mpv decodes nearly everything,
// so the limits are about speed: the Pi 5 decodes HEVC (up to 4K) in hardware,
// while H.264, VP9 and AV1 are decoded on the CPU and are kept to 1080p.
func PiProfile(maxBitrate int) *DeviceProfile {
	softwareLimit := []ProfileCondition{{Condition: "LessThanEqual", Property: "Width", Value: "1920"}}
	textSubs := []string{"srt", "subrip", "ass", "ssa", "vtt", "webvtt"}
	p := &DeviceProfile{
		Name:                "PiCouch",
		MaxStreamingBitrate: maxBitrate,
		MaxStaticBitrate:    maxBitrate,
		DirectPlayProfiles: []DirectPlayProfile{
			{Type: "Video", Container: "mkv,mp4,m4v,mov,webm,ts,m2ts,mpegts,avi,ogv,wmv,asf,flv,3gp",
				VideoCodec: "hevc,h264,av1,vp9,vp8,mpeg2video,mpeg4,vc1"},
			{Type: "Audio", Container: "mp3,aac,m4a,m4b,flac,alac,ogg,oga,opus,wav,wma,webm,mka,ape,wv,dsf,dff"},
		},
		TranscodingProfiles: []TranscodingProfile{
			{Type: "Video", Container: "mp4", VideoCodec: "h264,hevc", AudioCodec: "aac,ac3,eac3,mp3,opus,flac",
				Protocol: "hls", Context: "Streaming", MaxAudioChannels: "6", MinSegments: 1, BreakOnNonKeyFrames: true},
			{Type: "Audio", Container: "mp3", AudioCodec: "mp3", Protocol: "http", Context: "Streaming", MaxAudioChannels: "2"},
		},
		CodecProfiles: []CodecProfile{
			{Type: "Video", Codec: "h264", Conditions: softwareLimit},
			{Type: "Video", Codec: "av1", Conditions: softwareLimit},
			{Type: "Video", Codec: "vp9", Conditions: softwareLimit},
			{Type: "Video", Codec: "hevc", Conditions: []ProfileCondition{{Condition: "LessThanEqual", Property: "Width", Value: "4096"}}},
		},
	}
	for _, f := range append(textSubs, "pgs", "pgssub", "dvdsub", "dvbsub", "mov_text", "sub", "idx") {
		p.SubtitleProfiles = append(p.SubtitleProfiles, SubtitleProfile{Format: f, Method: "Embed"})
	}
	for _, f := range textSubs {
		p.SubtitleProfiles = append(p.SubtitleProfiles, SubtitleProfile{Format: f, Method: "External"})
	}
	return p
}

type PlaybackInfoRequest struct {
	UserID               string `json:"UserId"`
	MaxStreamingBitrate  int    `json:",omitempty"`
	StartTimeTicks       int64
	AudioStreamIndex     *int   `json:",omitempty"`
	SubtitleStreamIndex  *int   `json:",omitempty"`
	MediaSourceID        string `json:"MediaSourceId,omitempty"`
	DeviceProfile        *DeviceProfile
	EnableDirectPlay     bool
	EnableDirectStream   bool
	EnableTranscoding    bool
	AllowVideoStreamCopy bool
	AllowAudioStreamCopy bool
	AutoOpenLiveStream   bool
}

type PlaybackInfo struct {
	MediaSources  []MediaSource `json:"MediaSources"`
	PlaySessionID string        `json:"PlaySessionId"`
	ErrorCode     string        `json:"ErrorCode"`
}

type MediaSource struct {
	ID        string `json:"Id"`
	Container string `json:"Container"`
	ETag      string `json:"ETag"`
	// Path is where the media lives; for a Live TV channel, its stream's own URL.
	Path                       string        `json:"Path"`
	Protocol                   string        `json:"Protocol"`
	RunTimeTicks               int64         `json:"RunTimeTicks"`
	SupportsDirectPlay         bool          `json:"SupportsDirectPlay"`
	SupportsDirectStream       bool          `json:"SupportsDirectStream"`
	SupportsTranscoding        bool          `json:"SupportsTranscoding"`
	TranscodingURL             string        `json:"TranscodingUrl"`
	LiveStreamID               string        `json:"LiveStreamId"`
	MediaStreams               []MediaStream `json:"MediaStreams"`
	DefaultAudioStreamIndex    *int          `json:"DefaultAudioStreamIndex"`
	DefaultSubtitleStreamIndex *int          `json:"DefaultSubtitleStreamIndex"`
}

func (c *Client) PlaybackInfo(ctx context.Context, itemID string, req PlaybackInfoRequest) (*PlaybackInfo, error) {
	var info PlaybackInfo
	err := c.do(ctx, http.MethodPost, "/Items/"+url.PathEscape(itemID)+"/PlaybackInfo?userId="+url.QueryEscape(req.UserID), req, &info)
	return &info, err
}

// StreamURL is the URL mpv opens for a direct-played source.
func (c *Client) StreamURL(itemID string, src MediaSource, playSessionID string) string {
	q := url.Values{
		"static":        {"true"},
		"mediaSourceId": {src.ID},
		"deviceId":      {c.Device.ID},
		"playSessionId": {playSessionID},
		"api_key":       {c.Token},
	}
	if src.ETag != "" {
		q.Set("tag", src.ETag)
	}
	return c.BaseURL + "/Videos/" + url.PathEscape(itemID) + "/stream?" + q.Encode()
}

// AudioURL is the URL mpv opens for a music track: the file as it is, since mpv plays every audio format.
func (c *Client) AudioURL(itemID, playSessionID string) string {
	q := url.Values{
		"static":        {"true"},
		"mediaSourceId": {itemID},
		"deviceId":      {c.Device.ID},
		"playSessionId": {playSessionID},
		"api_key":       {c.Token},
	}
	return c.BaseURL + "/Audio/" + url.PathEscape(itemID) + "/stream?" + q.Encode()
}

// LoudnessURL is a small audio-only copy of one of a video's audio tracks
// (Opus, up to 5.1), made by the server so the whole file needn't travel to
// be measured.
func (c *Client) LoudnessURL(itemID, mediaSourceID string, audioIndex int, playSessionID string) string {
	q := url.Values{
		"audioCodec":       {"opus"},
		"audioBitRate":     {"192000"},
		"audioChannels":    {"6"},
		"mediaSourceId":    {mediaSourceID},
		"audioStreamIndex": {strconv.Itoa(audioIndex)},
		"deviceId":         {c.Device.ID},
		"playSessionId":    {playSessionID},
		"api_key":          {c.Token},
	}
	return c.BaseURL + "/Audio/" + url.PathEscape(itemID) + "/stream.ogg?" + q.Encode()
}

// ServerURL makes a server-relative URL (like TranscodingUrl or a subtitle
// DeliveryUrl) absolute and authenticated.
func (c *Client) ServerURL(rel string) string {
	u := c.BaseURL + rel
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := parsed.Query()
	if q.Get("api_key") == "" && q.Get("ApiKey") == "" {
		q.Set("api_key", c.Token)
		parsed.RawQuery = q.Encode()
	}
	return parsed.String()
}

// PlaybackReport is the body of the start/progress/stopped session reports.
type PlaybackReport struct {
	ItemID              string `json:"ItemId"`
	MediaSourceID       string `json:"MediaSourceId"`
	PlaySessionID       string `json:"PlaySessionId"`
	LiveStreamID        string `json:"LiveStreamId,omitempty"`
	PositionTicks       int64
	IsPaused            bool
	CanSeek             bool
	PlayMethod          string
	AudioStreamIndex    *int   `json:",omitempty"`
	SubtitleStreamIndex *int   `json:",omitempty"`
	EventName           string `json:",omitempty"`
	Failed              bool   `json:",omitempty"`
}

func (c *Client) ReportStart(ctx context.Context, r PlaybackReport) error {
	return c.do(ctx, http.MethodPost, "/Sessions/Playing", r, nil)
}

func (c *Client) ReportProgress(ctx context.Context, r PlaybackReport) error {
	return c.do(ctx, http.MethodPost, "/Sessions/Playing/Progress", r, nil)
}

func (c *Client) ReportStopped(ctx context.Context, r PlaybackReport) error {
	return c.do(ctx, http.MethodPost, "/Sessions/Playing/Stopped", r, nil)
}

// StopEncoding ends the server-side transcode for a play session.
func (c *Client) StopEncoding(ctx context.Context, playSessionID string) error {
	q := url.Values{"deviceId": {c.Device.ID}, "playSessionId": {playSessionID}}
	return c.do(ctx, http.MethodDelete, "/Videos/ActiveEncodings?"+q.Encode(), nil, nil)
}

// Segment is a marked part of an item, such as its intro or credits.
type Segment struct {
	Type       string `json:"Type"`
	StartTicks int64  `json:"StartTicks"`
	EndTicks   int64  `json:"EndTicks"`
}

func (c *Client) Segments(ctx context.Context, itemID string) ([]Segment, error) {
	var page struct {
		Items []Segment `json:"Items"`
	}
	err := c.get(ctx, "/MediaSegments/"+url.PathEscape(itemID), nil, &page)
	return page.Items, err
}

// LyricLine is one line of a song's lyrics; Start is nil for lyrics without timings.
type LyricLine struct {
	Text  string `json:"Text"`
	Start *int64 `json:"Start"`
}

// Lyrics returns a song's lyrics, or nil if it has none.
func (c *Client) Lyrics(ctx context.Context, itemID string) ([]LyricLine, error) {
	var out struct {
		Lyrics []LyricLine `json:"Lyrics"`
	}
	err := c.get(ctx, "/Audio/"+url.PathEscape(itemID)+"/Lyrics", nil, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return nil, nil
	}
	return out.Lyrics, err
}

// NextEpisode returns the episode after episodeID, or nil at the end of a show.
func (c *Client) NextEpisode(ctx context.Context, userID, seriesID, episodeID string) (*Item, error) {
	q := listQuery(userID, 2)
	q.Set("startItemId", episodeID)
	var page ItemsPage
	if err := c.get(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Episodes", q, &page); err != nil {
		return nil, err
	}
	if len(page.Items) < 2 || page.Items[0].ID != episodeID {
		return nil, nil
	}
	return &page.Items[1], nil
}

// TrickplayInfo describes a set of seek thumbnails packed into tile images.
type TrickplayInfo struct {
	Width          int `json:"Width"`
	Height         int `json:"Height"`
	TileWidth      int `json:"TileWidth"`
	TileHeight     int `json:"TileHeight"`
	ThumbnailCount int `json:"ThumbnailCount"`
	Interval       int `json:"Interval"`
}

// TrickplayTile downloads one tile image (a JPEG grid of thumbnails).
func (c *Client) TrickplayTile(ctx context.Context, itemID, mediaSourceID string, width, index int) ([]byte, error) {
	path := "/Videos/" + url.PathEscape(itemID) + "/Trickplay/" + strconv.Itoa(width) + "/" + strconv.Itoa(index) + ".jpg"
	return c.getBytes(ctx, path, url.Values{"mediaSourceId": {mediaSourceID}})
}

// ImageJPEG downloads an item image as a JPEG that fills width×height.
func (c *Client) ImageJPEG(ctx context.Context, itemID, kind string, width, height int) ([]byte, error) {
	q := url.Values{
		"fillWidth":  {strconv.Itoa(width)},
		"fillHeight": {strconv.Itoa(height)},
		"format":     {"Jpg"},
		"quality":    {"85"},
	}
	return c.getBytes(ctx, "/Items/"+url.PathEscape(itemID)+"/Images/"+kind, q)
}

func (c *Client) getBytes(ctx context.Context, path string, q url.Values) ([]byte, error) {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", c.authHeader())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, &APIError{Status: resp.StatusCode, Body: string(msg)}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}
