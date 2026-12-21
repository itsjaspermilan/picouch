package server

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/events"
	"github.com/itsjaspermilan/picouch/daemon/internal/seerr"
)

// Notification is shown as a toast on the TV.
type Notification struct {
	Title     string `json:"title"`
	Message   string `json:"message"`
	Image     string `json:"image,omitempty"` // TMDB backdrop path
	LibraryID string `json:"libraryId,omitempty"`
	Kind      string `json:"kind,omitempty"` // movie or tv
	TmdbID    int    `json:"tmdbId,omitempty"`
}

type requestState struct{ media, request int }

// WatchRequests polls the active profile's Seerr requests and announces when
// one becomes watchable or is declined. It returns when ctx is done.
func (s *Server) WatchRequests(ctx context.Context, every time.Duration) {
	var profile string
	var known map[int]requestState
	var denied time.Time // when this profile was refused by Seerr; retry only now and then
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		st := s.Store.Get()
		if st.Seerr == nil || st.ActiveProfile == "" {
			profile, known, denied = "", nil, time.Time{}
		} else {
			if st.ActiveProfile != profile {
				profile, known, denied = st.ActiveProfile, nil, time.Time{}
			}
			if time.Since(denied) > 30*time.Minute {
				next, err := s.pollRequests(ctx, known)
				var access *seerrAccessError
				switch {
				case err == nil:
					known = next
				case errors.As(err, &access):
					denied = time.Now()
				case ctx.Err() == nil:
					slog.Debug("request watcher", "err", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.requestsChanged:
		}
	}
}

func (s *Server) notifyRequestsChanged() {
	select {
	case s.requestsChanged <- struct{}{}:
	default:
	}
}

// pollRequests fetches the current requests; with a previous snapshot it
// publishes a notification for each change worth telling someone about.
func (s *Server) pollRequests(ctx context.Context, known map[int]requestState) (map[int]requestState, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var next map[int]requestState
	_, err := s.withSeerrSession(ctx, func(ctx context.Context, sess *seerrSession) (any, error) {
		if sess.userID == 0 {
			u, err := s.seerrUser(ctx, sess)
			if err != nil {
				return nil, err
			}
			sess.userID = u.ID
		}
		page, err := sess.Requests(ctx, 50, sess.userID)
		if err != nil {
			return nil, err
		}
		next = map[int]requestState{}
		changed := false
		for _, req := range page.Results {
			if req.Media == nil || !validKind(req.Type) {
				continue
			}
			now := requestState{media: req.Media.Status, request: req.Status}
			next[req.ID] = now
			if known == nil {
				continue
			}
			before, seen := known[req.ID]
			if seen && before == now {
				continue
			}
			changed = true
			if n := s.describeChange(ctx, sess, req, before, now, seen); n != nil {
				s.Hub.Publish(events.Event{Type: "notify", Data: n})
			}
		}
		if changed {
			s.seerr.cache.clear()
			s.Hub.Publish(events.Event{Type: "requests"})
		}
		return nil, nil
	})
	return next, err
}

func (s *Server) describeChange(ctx context.Context, sess *seerrSession, req seerr.Request, before, now requestState, seen bool) *Notification {
	var msg string
	switch {
	case now.request == seerr.RequestDeclined && before.request != seerr.RequestDeclined:
		msg = "Your request was declined"
	case now.media == seerr.MediaAvailable && before.media != seerr.MediaAvailable:
		msg = "Ready to watch"
	case now.media == seerr.MediaPartial && before.media != seerr.MediaPartial && before.media != seerr.MediaAvailable:
		msg = "New episodes are ready to watch"
	default:
		return nil
	}
	if !seen {
		return nil // a request made elsewhere; only follow it from now on
	}
	n := &Notification{Message: msg, Kind: req.Type, TmdbID: req.Media.TmdbID}
	if now.media == seerr.MediaAvailable || now.media == seerr.MediaPartial {
		n.LibraryID = req.Media.JellyfinMediaID
	}
	if it, err := s.titleSummary(ctx, sess, req.Type, req.Media.TmdbID); err == nil {
		n.Title, n.Image = it.Title, it.Backdrop
	} else {
		n.Title = "Request " + strconv.Itoa(req.ID)
	}
	return n
}
