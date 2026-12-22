// Package cdp speaks the Chrome DevTools Protocol over Chromium's
// --remote-debugging-pipe, so no debugging port is ever exposed: messages are
// JSON objects separated by NUL bytes on file descriptors 3 (to Chromium) and
// 4 (from Chromium).
package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Event is a protocol notification. SessionID is set for events from an attached target.
type Event struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

// Error is an error response from the browser.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("cdp: %s (%d)", e.Message, e.Code) }

var ErrClosed = errors.New("cdp: connection closed")

type command struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Method    string `json:"method"`
	Params    any    `json:"params"`
}

type message struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"sessionId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     *Error          `json:"error"`
}

type Conn struct {
	w       io.WriteCloser
	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan message

	events chan Event
	done   chan struct{}
}

// New starts reading responses from r; commands are written to w.
func New(r io.Reader, w io.WriteCloser) *Conn {
	c := &Conn{w: w, pending: map[int64]chan message{}, events: make(chan Event, 64), done: make(chan struct{})}
	go c.read(r)
	return c
}

func (c *Conn) read(r io.Reader) {
	defer func() {
		c.mu.Lock()
		close(c.done)
		close(c.events)
		c.mu.Unlock()
	}()
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		raw, err := br.ReadBytes(0)
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(raw[:len(raw)-1], &m) != nil {
			continue
		}
		if m.ID != 0 {
			c.mu.Lock()
			ch := c.pending[m.ID]
			delete(c.pending, m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		select {
		case c.events <- Event{Method: m.Method, SessionID: m.SessionID, Params: m.Params}:
		default:
			// Nobody is keeping up with events; they are informational, so drop rather than stall replies.
		}
	}
}

// Call sends a command (to a target when sessionID is set) and decodes its result into result, if non-nil.
func (c *Conn) Call(ctx context.Context, sessionID, method string, params, result any) error {
	ch := make(chan message, 1)
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return ErrClosed
	default:
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()

	if params == nil {
		params = struct{}{}
	}
	data, err := json.Marshal(command{ID: id, SessionID: sessionID, Method: method, Params: params})
	if err != nil {
		c.forget(id)
		return err
	}
	c.writeMu.Lock()
	_, err = c.w.Write(append(data, 0))
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return ErrClosed
	}

	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if result != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	case <-c.done:
		return ErrClosed
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

func (c *Conn) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Events delivers notifications until the connection closes. Events are dropped when it isn't drained.
func (c *Conn) Events() <-chan Event { return c.events }

// Done is closed when the browser side of the pipe closes.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close closes the write side; the browser then closes its side, ending Done.
func (c *Conn) Close() error { return c.w.Close() }
