// Package mpv talks to an mpv process over its JSON IPC socket.
package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
)

// Event is an asynchronous message from mpv, such as "file-loaded",
// "end-file" or a "property-change" for an observed property.
type Event struct {
	Event     string          `json:"event"`
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	Reason    string          `json:"reason"`
	EntryID   int64           `json:"playlist_entry_id"`
	FileError string          `json:"file_error"`
	Args      []string        `json:"args"`
}

type message struct {
	Event
	RequestID *int64 `json:"request_id"`
	Error     string `json:"error"`
}

type reply struct {
	data json.RawMessage
	err  error
}

// ErrClosed is returned for commands sent after the connection closed.
var ErrClosed = errors.New("mpv: connection closed")

// Client is a connection to mpv's IPC server. It is safe for concurrent use.
type Client struct {
	conn net.Conn
	wmu  sync.Mutex
	next atomic.Int64

	pmu     sync.Mutex
	pending map[int64]chan reply

	// Events are queued without bound so a slow consumer never stalls replies.
	qmu    sync.Mutex
	queue  []Event
	notify chan struct{}
	events chan Event
	done   chan struct{}
}

func Dial(ctx context.Context, socket string) (*Client, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	return newClient(conn), nil
}

func newClient(conn net.Conn) *Client {
	c := &Client{
		conn:    conn,
		pending: map[int64]chan reply{},
		notify:  make(chan struct{}, 1),
		events:  make(chan Event),
		done:    make(chan struct{}),
	}
	go c.readLoop()
	go c.forwardEvents()
	return c
}

// Events delivers mpv events in order until the connection closes.
func (c *Client) Events() <-chan Event { return c.events }

// Done is closed when the connection to mpv is lost.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) readLoop() {
	sc := bufio.NewScanner(c.conn)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Event.Event != "" {
			c.qmu.Lock()
			c.queue = append(c.queue, m.Event)
			c.qmu.Unlock()
			select {
			case c.notify <- struct{}{}:
			default:
			}
			continue
		}
		if m.RequestID == nil {
			continue
		}
		c.pmu.Lock()
		ch := c.pending[*m.RequestID]
		delete(c.pending, *m.RequestID)
		c.pmu.Unlock()
		if ch != nil {
			var err error
			if m.Error != "success" {
				err = fmt.Errorf("mpv: %s", m.Error)
			}
			ch <- reply{data: m.Data, err: err}
		}
	}
	c.conn.Close()
	close(c.done)
	c.pmu.Lock()
	for id, ch := range c.pending {
		ch <- reply{err: ErrClosed}
		delete(c.pending, id)
	}
	c.pmu.Unlock()
}

func (c *Client) forwardEvents() {
	defer close(c.events)
	for {
		select {
		case <-c.notify:
		case <-c.done:
			// Deliver what arrived before the connection closed, then stop.
			c.qmu.Lock()
			rest := c.queue
			c.queue = nil
			c.qmu.Unlock()
			for _, ev := range rest {
				c.events <- ev
			}
			return
		}
		c.qmu.Lock()
		batch := c.queue
		c.queue = nil
		c.qmu.Unlock()
		for _, ev := range batch {
			c.events <- ev
		}
	}
}

// Command runs an mpv input command, e.g. Command(ctx, "seek", 10, "relative").
func (c *Client) Command(ctx context.Context, args ...any) (json.RawMessage, error) {
	id := c.next.Add(1)
	ch := make(chan reply, 1)
	c.pmu.Lock()
	c.pending[id] = ch
	c.pmu.Unlock()

	b, err := json.Marshal(map[string]any{"command": args, "request_id": id})
	if err != nil {
		return nil, err
	}
	c.wmu.Lock()
	_, err = c.conn.Write(append(b, '\n'))
	c.wmu.Unlock()
	if err != nil {
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
		return nil, ErrClosed
	}

	select {
	case r := <-ch:
		return r.data, r.err
	case <-ctx.Done():
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *Client) Set(ctx context.Context, name string, value any) error {
	_, err := c.Command(ctx, "set_property", name, value)
	return err
}

func (c *Client) Get(ctx context.Context, name string, out any) error {
	data, err := c.Command(ctx, "get_property", name)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// Observe asks mpv to send "property-change" events with the given id.
func (c *Client) Observe(ctx context.Context, id int, name string) error {
	_, err := c.Command(ctx, "observe_property", id, name)
	return err
}
