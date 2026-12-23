package server

import (
	"sync/atomic"
	"testing"
)

func TestLiveGuideGroupsProgrammesByChannel(t *testing.T) {
	var approved atomic.Bool
	api := signedInAPI(t, fakeJellyfin(t, &approved))

	var g liveGuide
	if code := api.call("GET", "/api/live?hours=3", "", &g); code != 200 {
		t.Fatalf("live: %d", code)
	}
	if len(g.Channels) != 2 || g.Channels[0].Name != "CBC News" || !g.Channels[0].Favorite || g.Channels[0].Logo == "" {
		t.Fatalf("channels = %+v", g.Channels)
	}
	if p := g.Channels[0].Programs; len(p) != 1 || p[0].Start != "2026-12-22T23:00:00Z" {
		t.Fatalf("CBC programmes = %+v", p)
	}
	// The episode title repeats the programme title, and the zero-length programme is dropped.
	if p := g.Channels[1].Programs; len(p) != 1 || p[0].Title != "Standup" || p[0].Episode != "" {
		t.Fatalf("Pluto programmes = %+v", p)
	}

	if code := api.call("GET", "/api/live?hours=0", "", &g); code != 200 {
		t.Fatalf("live now: %d", code)
	}
	if p := g.Channels[0].Programs; len(p) != 1 || p[0].ID != "p0" || len(g.Channels[1].Programs) != 0 {
		t.Fatalf("on now = %+v", g.Channels)
	}
}
