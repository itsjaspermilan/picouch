package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"
)

func TestCommandsMatchRepliesAndEventsKeepFlowing(t *testing.T) {
	client, server := net.Pipe()
	c := newClient(client)
	defer c.Close()

	// A fake mpv: answer two commands in reverse order with events in between.
	go func() {
		sc := bufio.NewScanner(server)
		var ids []int64
		for len(ids) < 2 && sc.Scan() {
			var req struct {
				Command   []any `json:"command"`
				RequestID int64 `json:"request_id"`
			}
			_ = json.Unmarshal(sc.Bytes(), &req)
			ids = append(ids, req.RequestID)
		}
		w := func(v any) { b, _ := json.Marshal(v); _, _ = server.Write(append(b, '\n')) }
		// Unread events must not hold up replies.
		for range 100 {
			w(map[string]any{"event": "property-change", "id": 1, "name": "pause", "data": true})
		}
		w(map[string]any{"request_id": ids[1], "error": "success", "data": 2.5})
		w(map[string]any{"request_id": ids[0], "error": "property unavailable"})
		w(map[string]any{"event": "client-message", "args": []string{"picouch-key", "up"}})
		server.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	errs := make(chan error, 1)
	go func() {
		_, err := c.Command(ctx, "get_property", "chapter")
		errs <- err
	}()
	time.Sleep(20 * time.Millisecond) // make the order of the two requests deterministic
	var pos float64
	if err := c.Get(ctx, "time-pos", &pos); err != nil || pos != 2.5 {
		t.Fatalf("Get = %v, %v; want 2.5", pos, err)
	}
	if err := <-errs; err == nil || err.Error() != "mpv: property unavailable" {
		t.Errorf("first command error = %v", err)
	}

	var n int
	var last Event
	for ev := range c.Events() {
		n++
		last = ev
	}
	if n != 101 || last.Event != "client-message" || len(last.Args) != 2 || last.Args[1] != "up" {
		t.Errorf("got %d events, last %+v", n, last)
	}
	if _, err := c.Command(ctx, "stop"); !errors.Is(err, ErrClosed) {
		t.Errorf("command after close = %v, want ErrClosed", err)
	}
}
