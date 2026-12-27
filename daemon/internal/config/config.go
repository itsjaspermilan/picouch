// Package config persists PiCouch state (server, device identity, signed-in profiles).
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

type Server struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Profile is a Jellyfin user that has signed in on this device.
type Profile struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Token  string `json:"token"`
	// Seerr session for this profile, created automatically from the Jellyfin sign-in.
	SeerrCookie string `json:"seerrCookie,omitempty"`
	SeerrUserID int    `json:"seerrUserId,omitempty"`
}

// Seerr is the request server (Seerr, Jellyseerr or Overseerr connected to Jellyfin).
type Seerr struct {
	URL string `json:"url"`
}

type State struct {
	DeviceID      string              `json:"deviceId"`
	Server        *Server             `json:"server,omitempty"`
	Seerr         *Seerr              `json:"seerr,omitempty"`
	Profiles      map[string]*Profile `json:"profiles,omitempty"`
	ActiveProfile string              `json:"activeProfile,omitempty"`
	// Accents holds each profile's theme colour (#rrggbb) by Jellyfin user ID.
	// Kept apart from Profiles so it survives signing out.
	Accents map[string]string `json:"accents,omitempty"`
	// VolumeLevelingOff turns off playing every video and song at the same loudness.
	VolumeLevelingOff bool `json:"volumeLevelingOff,omitempty"`
	// NightMode softens loud scenes and lifts quiet ones in videos.
	NightMode bool `json:"nightMode,omitempty"`
	// SubtitleSize is the player's subtitle size; "" is normal.
	SubtitleSize string `json:"subtitleSize,omitempty"`
	// TrackPrefs holds each profile's audio and subtitle choices by Jellyfin user ID.
	// Like Accents, it survives signing out. Profiles without one use DefaultTrackPrefs.
	TrackPrefs map[string]TrackPrefs `json:"trackPrefs,omitempty"`
}

// TrackPrefs are the audio and subtitles a profile's videos start with.
type TrackPrefs struct {
	// OriginalAudio plays the language a title was made in when the video has it.
	OriginalAudio bool `json:"originalAudio"`
	// AudioLanguage (ISO 639-2) is used otherwise, or always without OriginalAudio.
	AudioLanguage string `json:"audioLanguage"`
	// Subtitles turns on subtitles in SubtitleLanguage (an ISO 639-2 code).
	Subtitles        bool   `json:"subtitles"`
	SubtitleLanguage string `json:"subtitleLanguage"`
}

// DefaultTrackPrefs are the original audio, else English, with subtitles off.
var DefaultTrackPrefs = TrackPrefs{OriginalAudio: true, AudioLanguage: "eng", SubtitleLanguage: "eng"}

// TrackPrefsFor returns a profile's track choices, or the defaults.
func (st State) TrackPrefsFor(userID string) TrackPrefs {
	if tp, ok := st.TrackPrefs[userID]; ok {
		return tp
	}
	return DefaultTrackPrefs
}

// Store is a concurrency-safe, file-backed State. The file holds access tokens,
// so it is written with mode 0600.
type Store struct {
	path  string
	mu    sync.Mutex
	state State
}

func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &s.state); err != nil {
			return nil, err
		}
	}
	if s.state.DeviceID == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		s.state.DeviceID = hex.EncodeToString(b)
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Get returns a deep copy of the current state.
func (s *Store) Get() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.clone()
}

// Update applies fn to the state and persists it. If fn returns an error, nothing changes.
func (s *Store) Update(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	if err := fn(&next); err != nil {
		return err
	}
	prev := s.state
	s.state = next
	if err := s.save(); err != nil {
		s.state = prev
		return err
	}
	return nil
}

func (s *Store) save() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (st State) clone() State {
	c := st
	if st.Server != nil {
		srv := *st.Server
		c.Server = &srv
	}
	if st.Seerr != nil {
		se := *st.Seerr
		c.Seerr = &se
	}
	c.Profiles = make(map[string]*Profile, len(st.Profiles))
	for k, p := range st.Profiles {
		cp := *p
		c.Profiles[k] = &cp
	}
	if st.TrackPrefs != nil {
		c.TrackPrefs = make(map[string]TrackPrefs, len(st.TrackPrefs))
		for k, v := range st.TrackPrefs {
			c.TrackPrefs[k] = v
		}
	}
	return c
}
