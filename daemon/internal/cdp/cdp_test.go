package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

// fakeBrowser answers commands written to the connection like Chromium would.
func fakeBrowser(t *testing.T, handle func(cmd map[string]any) []string) *Conn {
	t.Helper()
	toBrowserR, toBrowserW := io.Pipe()
	fromBrowserR, fromBrowserW := io.Pipe()
	go func() {
		br := bufio.NewReader(toBrowserR)
		for {
			raw, err := br.ReadBytes(0)
			if err != nil {
				fromBrowserW.Close()
				return
			}
			var cmd map[string]any
			if err := json.Unmarshal(raw[:len(raw)-1], &cmd); err != nil {
				t.Errorf("bad command %q", raw)
				continue
			}
			for _, reply := range handle(cmd) {
				fromBrowserW.Write(append([]byte(reply), 0))
			}
		}
	}()
	c := New(fromBrowserR, toBrowserW)
	t.Cleanup(func() { c.Close() })
	return c
}

func TestCallResultEventsAndErrors(t *testing.T) {
	c := fakeBrowser(t, func(cmd map[string]any) []string {
		switch cmd["method"] {
		case "Target.attachToTarget":
			if cmd["params"].(map[string]any)["targetId"] != "T1" {
				t.Errorf("params = %v", cmd["params"])
			}
			// An event can arrive before the reply.
			return []string{
				`{"method":"Target.attachedToTarget","params":{"sessionId":"S1"}}`,
				`{"id":` + jsonNumber(cmd["id"]) + `,"result":{"sessionId":"S1"}}`,
			}
		case "Page.navigate":
			if cmd["sessionId"] != "S1" {
				t.Errorf("sessionId = %v", cmd["sessionId"])
			}
			return []string{`{"id":` + jsonNumber(cmd["id"]) + `,"error":{"code":-32000,"message":"Cannot navigate"}}`}
		}
		return []string{`{"id":` + jsonNumber(cmd["id"]) + `,"result":{}}`}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var res struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.Call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": "T1"}, &res); err != nil || res.SessionID != "S1" {
		t.Fatalf("attach = %+v, %v", res, err)
	}
	select {
	case ev := <-c.Events():
		if ev.Method != "Target.attachedToTarget" || string(ev.Params) != `{"sessionId":"S1"}` {
			t.Errorf("event = %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("no event")
	}

	var cerr *Error
	if err := c.Call(ctx, "S1", "Page.navigate", nil, nil); !errors.As(err, &cerr) || cerr.Message != "Cannot navigate" {
		t.Errorf("navigate err = %v", err)
	}
}

func TestCallFailsWhenBrowserGoes(t *testing.T) {
	c := fakeBrowser(t, func(map[string]any) []string { return nil })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		c.Close()
	}()
	if err := c.Call(ctx, "", "Browser.getVersion", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("err = %v, want ErrClosed", err)
	}
	if err := c.Call(ctx, "", "Browser.getVersion", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("after close err = %v, want ErrClosed", err)
	}
}

func jsonNumber(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
