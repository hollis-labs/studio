package stage

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
)

// pageJS is Stage's helper in the recorded page (window.__stage): finding targets, and the
// recording's overlay (captions, the pointer, rings).
//
//go:embed page.js
var pageJS string

// Step timeouts: how long a step may take before it fails the run.
const (
	openTimeout   = 20 * time.Second
	findTimeout   = 10 * time.Second
	keyTimeout    = 5 * time.Second
	apiTimeout    = 15 * time.Second
	settle        = 250 * time.Millisecond // after an action, for the page to answer it
	cursorTravel  = 380 * time.Millisecond
	scrollSettles = 800 * time.Millisecond
)

// session plays steps on one page of the disposable instance, recording.
type session struct {
	c     *cdp
	api   apiClient
	rec   *recorder
	views map[string]appView // the instance's views, by id

	captions   int
	captionEnd time.Duration // on the recording's clock
}

// appView is one view of GET /api/app.
type appView struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Module string `json:"module"`
	Menu   bool   `json:"menu"`
}

// timeoutOf is how long a step may take.
func timeoutOf(s Step) time.Duration {
	switch s.Op {
	case "open":
		return openTimeout
	case "click", "type", "point", "scroll":
		d := findTimeout + 3*time.Second
		if s.Op == "type" {
			d += time.Duration(len([]rune(s.Text))*typeDelay) * time.Millisecond
		}
		return d
	case "key":
		return keyTimeout
	case "wait":
		return time.Duration(s.MS)*time.Millisecond + 2*time.Second
	case "wait_text":
		ms := s.TimeoutMS
		if ms == 0 {
			ms = defWaitTextMS
		}
		return time.Duration(ms)*time.Millisecond + 2*time.Second
	case "api":
		return apiTimeout
	}
	return keyTimeout
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// play plays one step within its timeout.
func (s *session) play(ctx context.Context, st Step) error {
	ctx, cancel := context.WithTimeoutCause(ctx, timeoutOf(st), errStepTimeout)
	defer cancel()
	err := s.do(ctx, st)
	if err != nil && errors.Is(context.Cause(ctx), errStepTimeout) && !errors.Is(err, errStepTimeout) && ctx.Err() != nil {
		err = fmt.Errorf("%w (%v)", errStepTimeout, err)
	}
	return err
}

var errStepTimeout = errors.New("the step took too long")

func (s *session) do(ctx context.Context, st Step) error {
	switch st.Op {
	case "open":
		return s.open(ctx, st)
	case "click":
		return s.click(ctx, target{Text: st.Text, Label: st.Label, Selector: st.Selector})
	case "type":
		return s.typeText(ctx, target{Label: st.Label, Selector: st.Selector}, st.Text)
	case "key":
		return s.key(ctx, st.Key)
	case "wait":
		return sleep(ctx, time.Duration(st.MS)*time.Millisecond)
	case "wait_text":
		return s.waitText(ctx, st)
	case "caption":
		s.captions++
		if err := s.c.eval(ctx, fmt.Sprintf("__stage.caption(%s, %d, %d)", jsString(st.Text), st.MS, s.captions), nil); err != nil {
			return err
		}
		s.captionEnd = max(s.captionEnd, s.rec.since()+time.Duration(st.MS)*time.Millisecond)
		return nil
	case "point":
		if _, err := s.find(ctx, target{Text: st.Text, Label: st.Label}); err != nil {
			return err
		}
		if err := s.c.eval(ctx, fmt.Sprintf("__stage.ring(%d)", pointMS), nil); err != nil {
			return err
		}
		return sleep(ctx, pointMS*time.Millisecond)
	case "scroll":
		return s.scroll(ctx, st)
	case "api":
		return s.callAPI(ctx, st)
	}
	return fmt.Errorf("unknown op %q", st.Op)
}

// target is what a click, type or point looks for.
type target struct {
	Text     string `json:"text,omitempty"`
	Label    string `json:"label,omitempty"`
	Selector string `json:"selector,omitempty"`
	NoScroll bool   `json:"noScroll,omitempty"`
}

func (t target) String() string {
	switch {
	case t.Text != "":
		return fmt.Sprintf("the text %q", t.Text)
	case t.Label != "":
		return fmt.Sprintf("the label %q", t.Label)
	}
	return fmt.Sprintf("the selector %q", t.Selector)
}

// located is what __stage.locate answers.
type located struct {
	Found   bool    `json:"found"`
	Count   int     `json:"count"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Tag     string  `json:"tag"`
	Covered string  `json:"covered"`
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func jsValue(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// find polls for the target until it is in the page and nothing covers it.
func (s *session) find(ctx context.Context, t target) (located, error) {
	end := time.Now().Add(findTimeout)
	var last located
	var lastErr error
	for {
		var l located
		err := s.c.eval(ctx, "__stage.locate("+jsValue(t)+")", &l)
		if err != nil && strings.HasPrefix(err.Error(), "in the page: Error: not a CSS selector") {
			return l, err
		}
		if err == nil && l.Found && l.Covered == "" {
			return l, nil
		}
		last, lastErr = l, err
		if time.Now().After(end) || ctx.Err() != nil {
			break
		}
		if err := sleep(ctx, 150*time.Millisecond); err != nil {
			break
		}
	}
	switch {
	case lastErr != nil:
		return last, fmt.Errorf("looking for %s: %w", t, lastErr)
	case last.Found:
		return last, fmt.Errorf("%s is covered by %s", t, last.Covered)
	}
	return last, fmt.Errorf("did not find %s on the page", t)
}

// pointAt moves the drawn pointer to (x, y) and the mouse with it.
func (s *session) pointAt(ctx context.Context, x, y float64) error {
	if err := s.c.eval(ctx, fmt.Sprintf("__stage.cursor(%.1f, %.1f)", x, y), nil); err != nil {
		return err
	}
	if err := sleep(ctx, cursorTravel); err != nil {
		return err
	}
	return s.c.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y}, nil)
}

// click finds the target, moves the pointer to it and clicks it with real mouse events.
func (s *session) click(ctx context.Context, t target) error {
	l, err := s.find(ctx, t)
	if err != nil {
		return err
	}
	if err := s.pointAt(ctx, l.X, l.Y); err != nil {
		return err
	}
	// Found again where it is now (a menu may have moved while the pointer travelled).
	t.NoScroll = true
	if l2, err := s.find(ctx, t); err == nil {
		l = l2
	}
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if err := s.c.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": typ, "x": l.X, "y": l.Y, "button": "left", "buttons": 1, "clickCount": 1}, nil); err != nil {
			return err
		}
	}
	_ = s.c.eval(ctx, fmt.Sprintf("__stage.ripple(%.1f, %.1f)", l.X, l.Y), nil)
	return sleep(ctx, settle)
}

// typeText clicks the field, selects what it holds and types text a character at a time.
func (s *session) typeText(ctx context.Context, t target, text string) error {
	if err := s.click(ctx, t); err != nil {
		return err
	}
	var r struct {
		OK  bool   `json:"ok"`
		Why string `json:"why"`
	}
	if err := s.c.eval(ctx, "__stage.prepareType()", &r); err != nil {
		return err
	}
	if !r.OK {
		why := r.Why
		if why == "" {
			why = "it did not take the focus"
		}
		return fmt.Errorf("cannot type into %s: %s", t, why)
	}
	for _, ch := range text {
		var err error
		if ch == '\n' {
			err = s.key(ctx, "Enter")
		} else {
			err = s.c.call(ctx, "Input.insertText", map[string]any{"text": string(ch)}, nil)
		}
		if err != nil {
			return err
		}
		if err := sleep(ctx, typeDelay*time.Millisecond); err != nil {
			return err
		}
	}
	return sleep(ctx, settle)
}

// keyCodes are the named keys: their code and Windows virtual key code.
var keyCodes = map[string]struct {
	code string
	vk   int
	text string
}{
	"Enter": {"Enter", 13, "\r"}, "Escape": {"Escape", 27, ""}, "Tab": {"Tab", 9, ""}, "Backspace": {"Backspace", 8, ""},
	"Delete": {"Delete", 46, ""}, "Space": {"Space", 32, " "}, "ArrowUp": {"ArrowUp", 38, ""}, "ArrowDown": {"ArrowDown", 40, ""},
	"ArrowLeft": {"ArrowLeft", 37, ""}, "ArrowRight": {"ArrowRight", 39, ""}, "Home": {"Home", 36, ""}, "End": {"End", 35, ""},
	"PageUp": {"PageUp", 33, ""}, "PageDown": {"PageDown", 34, ""},
}

// keyEvent is the Input.dispatchKeyEvent params for a key as a key step names it.
type keyEvent struct {
	Key       string `json:"key"`
	Code      string `json:"code"`
	VK        int    `json:"windowsVirtualKeyCode"`
	Text      string `json:"text,omitempty"`
	Modifiers int    `json:"modifiers"`
}

func keyEventOf(k string) keyEvent {
	parts := strings.Split(k, "+")
	base := parts[len(parts)-1]
	mods := parts[:len(parts)-1]
	if base == "" && len(parts) >= 2 {
		base, mods = "+", parts[:len(parts)-2]
	}
	var e keyEvent
	for _, m := range mods {
		e.Modifiers |= map[string]int{"Alt": 1, "Control": 2, "Meta": 4, "Shift": 8}[m]
	}
	if kc, ok := keyCodes[base]; ok {
		e.Key, e.Code, e.VK, e.Text = base, kc.code, kc.vk, kc.text
		if base == "Space" {
			e.Key = " "
		}
	} else {
		r := []rune(base)[0]
		e.Key, e.Text = base, base
		up := unicode.ToUpper(r)
		switch {
		case up >= 'A' && up <= 'Z':
			e.Code, e.VK = "Key"+string(up), int(up)
		case r >= '0' && r <= '9':
			e.Code, e.VK = "Digit"+string(r), int(r)
		default:
			e.VK = int(r)
		}
	}
	if e.Modifiers&(1|2|4) != 0 {
		e.Text = "" // a chord types nothing
	}
	return e
}

func (s *session) key(ctx context.Context, k string) error {
	e := keyEventOf(k)
	down := map[string]any{"type": "keyDown", "key": e.Key, "code": e.Code, "windowsVirtualKeyCode": e.VK, "nativeVirtualKeyCode": e.VK, "modifiers": e.Modifiers}
	if e.Text != "" {
		down["text"] = e.Text
		down["unmodifiedText"] = e.Text
	} else {
		down["type"] = "rawKeyDown"
	}
	if err := s.c.call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	if err := s.c.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": e.Key, "code": e.Code, "windowsVirtualKeyCode": e.VK, "nativeVirtualKeyCode": e.VK, "modifiers": e.Modifiers}, nil); err != nil {
		return err
	}
	return sleep(ctx, settle)
}

func (s *session) waitText(ctx context.Context, st Step) error {
	ms := st.TimeoutMS
	if ms == 0 {
		ms = defWaitTextMS
	}
	end := time.Now().Add(time.Duration(ms) * time.Millisecond)
	for {
		var ok bool
		if err := s.c.eval(ctx, "__stage.hasText("+jsString(st.Text)+")", &ok); err == nil && ok {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("the text %q did not show within %d ms", st.Text, ms)
		}
		if err := sleep(ctx, 150*time.Millisecond); err != nil {
			return err
		}
	}
}

func (s *session) scroll(ctx context.Context, st Step) error {
	to := st.To
	if st.Text != "" {
		if _, err := s.find(ctx, target{Text: st.Text, NoScroll: true}); err != nil {
			// Covered is fine for scrolling to it: only not found fails.
			if !strings.Contains(err.Error(), "is covered by") {
				return err
			}
		}
		to = "target"
	}
	var r struct {
		OK  bool   `json:"ok"`
		Why string `json:"why"`
	}
	if err := s.c.eval(ctx, "__stage.scroll("+jsString(to)+")", &r); err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("cannot scroll: %s", r.Why)
	}
	return sleep(ctx, scrollSettles)
}

// open opens a view on the instance's desk as the desk does (POST /api/desk/actions), gives it
// the focus, and waits for its window to draw.
func (s *session) open(ctx context.Context, st Step) error {
	v, ok := s.views[st.View]
	if !ok {
		ids := make([]string, 0, len(s.views))
		for id, x := range s.views {
			if x.Menu {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		return fmt.Errorf("this Studio has no view %q (the menu's views: %s)", st.View, strings.Join(ids, ", "))
	}
	if isRefusedModule(v.Module) {
		return fmt.Errorf("view %q: %s", st.View, checkView(v.Module))
	}
	act := map[string]any{"type": "open", "view": st.View}
	if len(st.Args) > 0 {
		act["args"] = st.Args
	}
	var out struct {
		Window struct {
			ID string `json:"id"`
		} `json:"window"`
	}
	if err := s.api.json(ctx, http.MethodPost, "/api/desk/actions", act, &out); err != nil {
		return err
	}
	if out.Window.ID == "" {
		return fmt.Errorf("the desk opened no window for %q", st.View)
	}
	if err := s.api.json(ctx, http.MethodPost, "/api/desk/actions", map[string]any{"type": "focus", "id": out.Window.ID}, nil); err != nil {
		return err
	}
	for {
		var ready any
		if err := s.c.eval(ctx, "__stage.windowReady("+jsString(out.Window.ID)+")", &ready); err == nil {
			if ready == "failed" {
				return fmt.Errorf("the %s window failed to draw", st.View)
			}
			if ready == true {
				return sleep(ctx, 600*time.Millisecond)
			}
		}
		if err := sleep(ctx, 150*time.Millisecond); err != nil {
			return fmt.Errorf("the %s window did not draw: %w", st.View, err)
		}
	}
}

func isRefusedModule(m string) bool {
	for _, r := range refusedViews {
		if m == r {
			return true
		}
	}
	return false
}

// callAPI makes an api step's call on the disposable instance. The path was checked when the
// steps were (checkAPI), and is checked again here.
func (s *session) callAPI(ctx context.Context, st Step) error {
	if why := checkAPI(st.Method, st.Path); why != "" {
		return errors.New(why)
	}
	var body []byte
	if len(st.Body) > 0 {
		body = st.Body
	}
	code, b, err := s.api.do(ctx, st.Method, st.Path, body)
	if err != nil {
		return err
	}
	if code < 200 || code > 299 {
		return fmt.Errorf("%s %s answered %d: %s", st.Method, st.Path, code, clip(strings.TrimSpace(string(b)), 300))
	}
	return nil
}
