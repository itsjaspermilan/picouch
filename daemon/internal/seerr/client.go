// Package seerr is a client for the Seerr request server API (also Jellyseerr
// and Overseerr, which share it).
package seerr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	// Cookie is the session cookie ("connect.sid=…") of a signed-in user.
	Cookie string
	HTTP   *http.Client
}

func New(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// WithCookie returns a copy of the client acting as a signed-in user.
func (c *Client) WithCookie(cookie string) *Client {
	cp := *c
	cp.Cookie = cookie
	return &cp
}

// APIError is a non-2xx response from the server.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("seerr: HTTP %d: %s", e.Status, e.Message)
}

// IsUnauthorized reports whether err means the session is missing or expired.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

// IsForbidden reports whether the user lacks permission (or is over quota).
func IsForbidden(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden
}

// Message returns the server's explanation for an API error, if any.
func Message(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Message
	}
	return ""
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body, out any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	u := c.BaseURL + "/api/v1" + path
	if len(q) > 0 {
		// Seerr rejects "+" for spaces; a literal "+" is already escaped as %2B.
		u += "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Cookie != "" {
		req.Header.Set("Cookie", c.Cookie)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		var msg struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(raw, &msg)
		text := orElse(msg.Message, msg.Error, strings.TrimSpace(string(raw)))
		return resp, &APIError{Status: resp.StatusCode, Message: text}
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp, err
		}
	}
	return resp, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	_, err := c.do(ctx, http.MethodGet, path, q, nil, out)
	return err
}

func orElse(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

type Status struct {
	Version string `json:"version"`
}

// Status identifies the server; it needs no sign-in.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	var st Status
	if err := c.get(ctx, "/status", nil, &st); err != nil {
		return nil, err
	}
	if st.Version == "" {
		return nil, errors.New("not a Seerr server")
	}
	return &st, nil
}

// Media server types in PublicSettings.
const (
	ServerPlex     = 1
	ServerJellyfin = 2
	ServerEmby     = 3
)

type PublicSettings struct {
	Initialized            bool   `json:"initialized"`
	ApplicationTitle       string `json:"applicationTitle"`
	MediaServerType        int    `json:"mediaServerType"`
	PartialRequestsEnabled bool   `json:"partialRequestsEnabled"`
	EnableSpecialEpisodes  bool   `json:"enableSpecialEpisodes"`
}

func (c *Client) PublicSettings(ctx context.Context) (*PublicSettings, error) {
	var s PublicSettings
	err := c.get(ctx, "/settings/public", nil, &s)
	return &s, err
}

// QuickConnect is a pending Jellyfin Quick Connect sign-in started by Seerr.
type QuickConnect struct {
	Code   string `json:"code"`
	Secret string `json:"secret"`
}

// QuickConnectInitiate asks Seerr to start a Jellyfin Quick Connect sign-in.
// Once a Jellyfin user authorizes Code, QuickConnectAuthenticate completes it.
func (c *Client) QuickConnectInitiate(ctx context.Context) (*QuickConnect, error) {
	var qc QuickConnect
	_, err := c.do(ctx, http.MethodPost, "/auth/jellyfin/quickconnect/initiate", nil, struct{}{}, &qc)
	return &qc, err
}

// QuickConnectAuthenticate finishes a Quick Connect sign-in and returns the
// user plus a client carrying their session cookie.
func (c *Client) QuickConnectAuthenticate(ctx context.Context, secret string) (*User, *Client, error) {
	var u User
	resp, err := c.do(ctx, http.MethodPost, "/auth/jellyfin/quickconnect/authenticate", nil,
		map[string]string{"secret": secret}, &u)
	if err != nil {
		return nil, nil, err
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == "connect.sid" {
			return &u, c.WithCookie(ck.Name + "=" + ck.Value), nil
		}
	}
	return nil, nil, errors.New("seerr: sign-in returned no session")
}

// Permissions bits (see Seerr's server/lib/permissions.ts).
const (
	PermAdmin            = 2
	PermManageRequests   = 16
	PermRequest          = 32
	PermAutoApprove      = 128
	PermAutoApproveMovie = 256
	PermAutoApproveTV    = 512
	PermRequestMovie     = 262144
	PermRequestTV        = 524288
)

type User struct {
	ID             int    `json:"id"`
	DisplayName    string `json:"displayName"`
	JellyfinUserID string `json:"jellyfinUserId"`
	Permissions    int    `json:"permissions"`
	Avatar         string `json:"avatar"`
}

// Has reports whether the user holds any of the permissions; admins hold all.
func (u *User) Has(perms ...int) bool {
	if u.Permissions&PermAdmin != 0 {
		return true
	}
	for _, p := range perms {
		if u.Permissions&p != 0 {
			return true
		}
	}
	return false
}

// CanRequest reports whether the user may request the media type ("movie" or "tv").
func (u *User) CanRequest(mediaType string) bool {
	if mediaType == "tv" {
		return u.Has(PermRequest, PermRequestTV)
	}
	return u.Has(PermRequest, PermRequestMovie)
}

// AutoApproved reports whether the user's requests skip admin approval.
func (u *User) AutoApproved(mediaType string) bool {
	if mediaType == "tv" {
		return u.Has(PermAutoApprove, PermAutoApproveTV)
	}
	return u.Has(PermAutoApprove, PermAutoApproveMovie)
}

func (c *Client) Me(ctx context.Context) (*User, error) {
	var u User
	err := c.get(ctx, "/auth/me", nil, &u)
	return &u, err
}

// Logout ends the session.
func (c *Client) Logout(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodPost, "/auth/logout", nil, struct{}{}, nil)
	return err
}

func pageQuery(page int) url.Values {
	q := url.Values{}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	return q
}
