package stage

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeChrome is a CDP endpoint: it answers each command with answer(method, params) and can
// push events. What it received is kept.
type fakeChrome struct {
	mu       sync.Mutex
	received []string
	conn     *websocket.Conn
	ready    chan struct{}
	answer   func(method string, params json.RawMessage) (any, *cdpError)
}

func newFakeChrome(t *testing.T, answer func(string, json.RawMessage) (any, *cdpError)) (*fakeChrome, string) {
	t.Helper()
	f := &fakeChrome{answer: answer, ready: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		f.mu.Lock()
		f.conn = c
		f.mu.Unlock()
		close(f.ready)
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.Unmarshal(b, &m)
			f.mu.Lock()
			f.received = append(f.received, m.Method)
			f.mu.Unlock()
			res, cerr := f.answer(m.Method, m.Params)
			if res == "no answer" {
				continue
			}
			if res == "drop" {
				_ = c.CloseNow()
				return
			}
			out := map[string]any{"id": m.ID}
			if cerr != nil {
				out["error"] = cerr
			} else {
				out["result"] = res
			}
			ob, _ := json.Marshal(out)
			_ = c.Write(context.Background(), websocket.MessageText, ob)
		}
	}))
	t.Cleanup(srv.Close)
	return f, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func (f *fakeChrome) event(t *testing.T, method string, params any) {
	t.Helper()
	<-f.ready
	b, _ := json.Marshal(map[string]any{"method": method, "params": params})
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if err := c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeChrome) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.received...)
}

func TestCDPCallsEventsAndErrors(t *testing.T) {
	f, url := newFakeChrome(t, func(method string, params json.RawMessage) (any, *cdpError) {
		switch method {
		case "Runtime.evaluate":
			var p struct{ Expression string }
			_ = json.Unmarshal(params, &p)
			if p.Expression == "throw" {
				return map[string]any{"result": map[string]any{"type": "object"}, "exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "Error: boom\n    at <anonymous>"}}}, nil
			}
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"found": true, "x": 12.5, "y": 30}}}, nil
		case "Page.bad":
			return nil, &cdpError{Code: -32601, Message: "'Page.bad' wasn't found"}
		case "Page.silent":
			return "no answer", nil
		}
		return map[string]any{}, nil
	})
	events := make(chan string, 4)
	c, err := dialCDP(context.Background(), url, func(_ *cdp, method string, params json.RawMessage) { events <- method + " " + string(params) })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var l located
	if err := c.eval(ctx, "__stage.locate({})", &l); err != nil || !l.Found || l.X != 12.5 || l.Y != 30 {
		t.Fatalf("eval: %+v %v", l, err)
	}
	if err := c.eval(ctx, "throw", nil); err == nil || err.Error() != "in the page: Error: boom" {
		t.Fatalf("exception: %v", err)
	}
	if err := c.call(ctx, "Page.bad", nil, nil); err == nil || !strings.Contains(err.Error(), "wasn't found") {
		t.Fatalf("error answer: %v", err)
	}
	// A command with no answer gives up with its context.
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := c.call(short, "Page.silent", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("no answer: %v", err)
	}
	// notify sends and does not wait.
	c.notify(ctx, "Page.screencastFrameAck", map[string]any{"sessionId": 3})
	f.event(t, "Page.screencastFrame", map[string]any{"sessionId": 4})
	select {
	case e := <-events:
		if e != `Page.screencastFrame {"sessionId":4}` {
			t.Fatalf("event %q", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(strings.Join(f.got(), ","), "Page.screencastFrameAck") {
		if time.Now().After(deadline) {
			t.Fatalf("received %v", f.got())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Closing ends the pending calls and refuses new ones.
	c.close()
	if err := c.call(ctx, "Page.enable", nil, nil); !errors.Is(err, errCDPClosed) {
		t.Fatalf("after close: %v", err)
	}
}

// A call waiting when the connection drops fails at once instead of hanging.
func TestCDPPendingCallFailsWhenTheConnectionDrops(t *testing.T) {
	_, url := newFakeChrome(t, func(method string, _ json.RawMessage) (any, *cdpError) {
		if method == "Page.hang" {
			return "drop", nil
		}
		return map[string]any{}, nil
	})
	c, err := dialCDP(context.Background(), url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	done := make(chan error, 1)
	go func() { done <- c.call(context.Background(), "Page.hang", nil, nil) }()
	select {
	case err := <-done:
		if !errors.Is(err, errCDPClosed) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call hung")
	}
}
