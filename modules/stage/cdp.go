package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/coder/websocket"
)

// cdp is a small Chrome DevTools Protocol client on one page target's WebSocket: commands
// matched to their answers by id, and events handed to one listener. Stage needs a dozen
// methods (Page, Runtime, Input, Emulation), so this is a page of code over coder/websocket
// (already in the module graph) rather than chromedp and its dependencies.
type cdp struct {
	conn *websocket.Conn

	mu      sync.Mutex
	next    int64
	pending map[int64]chan cdpReply
	onEvent func(c *cdp, method string, params json.RawMessage)
	err     error // why the connection ended

	closed chan struct{}
}

type cdpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *cdpError       `json:"error"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func (e *cdpError) Error() string {
	if e.Data != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Data)
	}
	return e.Message
}

// cdpMessage is anything Chrome sends: an answer (ID set) or an event (Method set).
type cdpMessage struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *cdpError       `json:"error"`
}

var errCDPClosed = errors.New("the browser connection closed")

// dialCDP connects to a target's WebSocket debugger URL. onEvent hears every event, on the
// reading goroutine: it must not block, and may not wait on a call (use notify).
func dialCDP(ctx context.Context, url string, onEvent func(c *cdp, method string, params json.RawMessage)) (*cdp, error) {
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to the browser: %w", err)
	}
	conn.SetReadLimit(64 << 20) // screencast frames are large
	c := &cdp{conn: conn, pending: map[int64]chan cdpReply{}, onEvent: onEvent, closed: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *cdp) read() {
	defer close(c.closed)
	for {
		_, b, err := c.conn.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.err = errCDPClosed
			for id, ch := range c.pending {
				close(ch)
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		c.dispatch(b)
	}
}

// dispatch handles one message from Chrome.
func (c *cdp) dispatch(b []byte) {
	var m cdpMessage
	if json.Unmarshal(b, &m) != nil {
		return
	}
	if m.ID != 0 {
		c.mu.Lock()
		ch := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- cdpReply{Result: m.Result, Error: m.Error}
		}
		return
	}
	if m.Method != "" && c.onEvent != nil {
		c.onEvent(c, m.Method, m.Params)
	}
}

func (c *cdp) send(ctx context.Context, method string, params any) (int64, chan cdpReply, error) {
	if params == nil {
		params = struct{}{}
	}
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return 0, nil, c.err
	}
	c.next++
	id := c.next
	ch := make(chan cdpReply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err == nil {
		err = c.conn.Write(ctx, websocket.MessageText, b)
	}
	if err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return 0, nil, fmt.Errorf("%s: %w", method, err)
	}
	return id, ch, nil
}

// call sends a command and waits for its answer, decoding the result into out (when not nil).
func (c *cdp) call(ctx context.Context, method string, params, out any) error {
	id, ch, err := c.send(ctx, method, params)
	if err != nil {
		return err
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return fmt.Errorf("%s: %w", method, errCDPClosed)
		}
		if r.Error != nil {
			return fmt.Errorf("%s: %w", method, r.Error)
		}
		if out != nil && len(r.Result) > 0 {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

// notify sends a command without waiting for its answer (a screencast frame's ack, from the
// reading goroutine). The answer is dropped when it comes.
func (c *cdp) notify(ctx context.Context, method string, params any) {
	id, _, err := c.send(ctx, method, params)
	if err == nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
}

func (c *cdp) close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
	<-c.closed
}

// evalResult is Runtime.evaluate's answer.
type evalResult struct {
	Result struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails *struct {
		Text      string `json:"text"`
		Exception *struct {
			Description string `json:"description"`
		} `json:"exception"`
	} `json:"exceptionDetails"`
}

// eval evaluates an expression in the page (awaiting a promise) and decodes its value into out.
func (c *cdp) eval(ctx context.Context, expr string, out any) error {
	var r evalResult
	if err := c.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true}, &r); err != nil {
		return err
	}
	if d := r.ExceptionDetails; d != nil {
		msg := d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			msg = d.Exception.Description
		}
		return fmt.Errorf("in the page: %s", firstLine(msg))
	}
	if out != nil && len(r.Result.Value) > 0 {
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}
