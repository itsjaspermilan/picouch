package jellyfin

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// LiveChannels returns the user's Live TV channels in channel-number order,
// each with the programme airing now (if the guide knows it).
func (c *Client) LiveChannels(ctx context.Context, userID string) ([]Item, error) {
	q := url.Values{
		"userId":                 {userID},
		"addCurrentProgram":      {"true"},
		"enableImageTypes":       {"Primary"},
		"imageTypeLimit":         {"1"},
		"enableUserData":         {"true"},
		"fields":                 {"Overview"},
		"enableTotalRecordCount": {"false"},
	}
	var page ItemsPage
	if err := c.get(ctx, "/LiveTv/Channels", q, &page); err != nil {
		return nil, err
	}
	SortChannels(page.Items)
	return page.Items, nil
}

// SortChannels orders channels by number (5 < 5.1 < 12), then name.
func SortChannels(chs []Item) {
	sort.SliceStable(chs, func(i, j int) bool {
		a, b := channelNumber(chs[i].ChannelNumber), channelNumber(chs[j].ChannelNumber)
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return strings.ToLower(chs[i].Name) < strings.ToLower(chs[j].Name)
	})
}

// channelNumber splits "5.1" or "5-1" into its parts; channels without a number go last.
func channelNumber(s string) []int {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '-' || r == ' ' })
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return []int{1 << 30}
	}
	return out
}

// Programs returns the guide between from and to, earliest first. No channel
// IDs means every channel.
func (c *Client) Programs(ctx context.Context, userID string, channelIDs []string, from, to time.Time) ([]Item, error) {
	q := url.Values{
		"userId":                 {userID},
		"minEndDate":             {from.UTC().Format(time.RFC3339)},
		"maxStartDate":           {to.UTC().Format(time.RFC3339)},
		"sortBy":                 {"StartDate"},
		"fields":                 {"Overview"},
		"enableImageTypes":       {"Primary"},
		"imageTypeLimit":         {"1"},
		"enableUserData":         {"false"},
		"enableTotalRecordCount": {"false"},
	}
	if len(channelIDs) > 0 {
		q.Set("channelIds", strings.Join(channelIDs, ","))
	}
	var page ItemsPage
	if err := c.get(ctx, "/LiveTv/Programs", q, &page); err != nil {
		return nil, err
	}
	return page.Items, nil
}

// ParseTime reads one of Jellyfin's timestamps ("2026-12-23T00:30:00.0000000Z").
func ParseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}
