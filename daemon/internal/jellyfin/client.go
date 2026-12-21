// Package jellyfin is a client for the Jellyfin server API.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Device identifies this PiCouch box to the server.
type Device struct {
	ID      string
	Name    string
	Version string
}

type Client struct {
	BaseURL string
	Device  Device
	Token   string
	HTTP    *http.Client
}

func New(baseURL string, dev Device) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Device:  dev,
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// WithToken returns a copy of the client authenticated as a user.
func (c *Client) WithToken(token string) *Client {
	cp := *c
	cp.Token = token
	return &cp
}

// APIError is a non-2xx response from the server.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("jellyfin: HTTP %d: %s", e.Status, e.Body)
}

// IsUnauthorized reports whether err is a rejected login or token.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

func (c *Client) authHeader() string {
	q := func(s string) string { return strings.ReplaceAll(s, `"`, "'") }
	h := fmt.Sprintf(`MediaBrowser Client="PiCouch", Device="%s", DeviceId="%s", Version="%s"`,
		q(c.Device.Name), q(c.Device.ID), q(c.Device.Version))
	if c.Token != "" {
		h += fmt.Sprintf(`, Token="%s"`, c.Token)
	}
	return h
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type PublicInfo struct {
	ID         string `json:"Id"`
	ServerName string `json:"ServerName"`
	Version    string `json:"Version"`
}

func (c *Client) PublicInfo(ctx context.Context) (*PublicInfo, error) {
	var info PublicInfo
	if err := c.do(ctx, http.MethodGet, "/System/Info/Public", nil, &info); err != nil {
		return nil, err
	}
	if info.ID == "" {
		return nil, errors.New("not a Jellyfin server")
	}
	return &info, nil
}

type User struct {
	ID              string `json:"Id"`
	Name            string `json:"Name"`
	HasPassword     bool   `json:"HasPassword"`
	PrimaryImageTag string `json:"PrimaryImageTag"`
}

// PublicUsers lists users shown on the server's login screen.
func (c *Client) PublicUsers(ctx context.Context) ([]User, error) {
	var users []User
	err := c.do(ctx, http.MethodGet, "/Users/Public", nil, &users)
	return users, err
}

func (c *Client) Me(ctx context.Context) (*User, error) {
	var u User
	err := c.do(ctx, http.MethodGet, "/Users/Me", nil, &u)
	return &u, err
}

type AuthResult struct {
	User        User   `json:"User"`
	AccessToken string `json:"AccessToken"`
}

func (c *Client) AuthenticateByName(ctx context.Context, username, password string) (*AuthResult, error) {
	var res AuthResult
	err := c.do(ctx, http.MethodPost, "/Users/AuthenticateByName",
		map[string]string{"Username": username, "Pw": password}, &res)
	return &res, err
}

func (c *Client) QuickConnectEnabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := c.do(ctx, http.MethodGet, "/QuickConnect/Enabled", nil, &enabled)
	return enabled, err
}

type QuickConnect struct {
	Secret        string `json:"Secret"`
	Code          string `json:"Code"`
	Authenticated bool   `json:"Authenticated"`
}

func (c *Client) QuickConnectInitiate(ctx context.Context) (*QuickConnect, error) {
	var qc QuickConnect
	err := c.do(ctx, http.MethodPost, "/QuickConnect/Initiate", nil, &qc)
	return &qc, err
}

func (c *Client) QuickConnectState(ctx context.Context, secret string) (*QuickConnect, error) {
	var qc QuickConnect
	err := c.do(ctx, http.MethodGet, "/QuickConnect/Connect?secret="+url.QueryEscape(secret), nil, &qc)
	return &qc, err
}

func (c *Client) AuthenticateWithQuickConnect(ctx context.Context, secret string) (*AuthResult, error) {
	var res AuthResult
	err := c.do(ctx, http.MethodPost, "/Users/AuthenticateWithQuickConnect",
		map[string]string{"Secret": secret}, &res)
	return &res, err
}

// QuickConnectAuthorize approves another device's Quick Connect code as the signed-in user.
func (c *Client) QuickConnectAuthorize(ctx context.Context, code string) error {
	return c.do(ctx, http.MethodPost, "/QuickConnect/Authorize?code="+url.QueryEscape(code), nil, nil)
}

// Logout revokes the client's access token.
func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/Sessions/Logout", nil, nil)
}
