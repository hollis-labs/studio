package stage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Step is one step of a scenario. Op says which; the other fields are the op's own (stepFields).
// Steps are validated strictly (validateSteps): an unknown op or field, a missing field, a value
// out of range or a refused api path is an error, never ignored.
type Step struct {
	Op        string          `json:"op"`
	View      string          `json:"view,omitempty"`
	Args      map[string]any  `json:"args,omitempty"`
	Text      string          `json:"text,omitempty"`
	Label     string          `json:"label,omitempty"`
	Selector  string          `json:"selector,omitempty"`
	Key       string          `json:"key,omitempty"`
	MS        int             `json:"ms,omitempty"`
	TimeoutMS int             `json:"timeout_ms,omitempty"`
	To        string          `json:"to,omitempty"`
	Method    string          `json:"method,omitempty"`
	Path      string          `json:"path,omitempty"`
	Body      json.RawMessage `json:"body,omitempty"`
}

// The limits.
const (
	maxSteps        = 60
	maxWaitMS       = 10000
	maxWaitTextMS   = 15000
	defWaitTextMS   = 10000
	minCaptionMS    = 500
	maxCaptionMS    = 10000
	maxTextLen      = 200 // a target's text or label, a caption
	maxTypeLen      = 500
	maxSelectorLen  = 200
	maxAPIBody      = 16 << 10
	maxArgsBytes    = 4 << 10
	maxStepsJSON    = 256 << 10
	pointMS         = 1200
	maxTitleLen     = 120
	maxDescription  = 2000
	maxPathLen      = 300
	defaultWidth    = 1280
	phoneWidth      = 390
	desktopHeight   = 800
	phoneHeight     = 844
	runLimit        = 5 * time.Minute
	scenarioIDBytes = 6
)

// stepFields are the fields each op takes besides op: required ones, and optional ones.
var stepFields = map[string]struct{ required, optional []string }{
	"open":      {[]string{"view"}, []string{"args"}},
	"click":     {nil, []string{"text", "label", "selector"}},
	"type":      {[]string{"text"}, []string{"label", "selector"}},
	"key":       {[]string{"key"}, nil},
	"wait":      {[]string{"ms"}, nil},
	"wait_text": {[]string{"text"}, []string{"timeout_ms"}},
	"caption":   {[]string{"text", "ms"}, nil},
	"point":     {nil, []string{"text", "label"}},
	"scroll":    {nil, []string{"to", "text"}},
	"api":       {[]string{"method", "path"}, []string{"body"}},
}

// Ops lists the step ops in the order the reference gives them.
var Ops = []string{"open", "click", "type", "key", "wait", "wait_text", "caption", "point", "scroll", "api"}

// refusedViews are views a scenario may not open: a shell (terminal) runs as the host's user
// whatever the throwaway HOME, and the browser reaches arbitrary websites (not in v0).
var refusedViews = []string{"terminal", "browser"}

var (
	viewRe = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	// keyNames are the named keys a key step may press (with modifiers before them: Control+k).
	keyNames = map[string]bool{
		"Enter": true, "Escape": true, "Tab": true, "Backspace": true, "Delete": true, "Space": true,
		"ArrowUp": true, "ArrowDown": true, "ArrowLeft": true, "ArrowRight": true,
		"Home": true, "End": true, "PageUp": true, "PageDown": true,
	}
	modifierNames = map[string]bool{"Control": true, "Shift": true, "Alt": true, "Meta": true}
)

// StepError is one thing wrong with a scenario's steps. Step is 1-based; 0 is the list itself.
type StepError struct {
	Step    int    `json:"step"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (e StepError) String() string {
	at := "steps"
	if e.Step > 0 {
		at = fmt.Sprintf("step %d", e.Step)
	}
	if e.Field != "" {
		at += " (" + e.Field + ")"
	}
	return at + ": " + e.Message
}

// stepsError is a list of StepErrors as one error.
type stepsError []StepError

func (s stepsError) Error() string {
	parts := make([]string, 0, len(s))
	for _, e := range s {
		parts = append(parts, e.String())
	}
	return "the steps are not valid: " + strings.Join(parts, "; ")
}

// parseSteps reads a JSON array of steps strictly and validates it. It returns the steps when
// they are all valid, and every error found otherwise.
func parseSteps(raw json.RawMessage) ([]Step, []StepError) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, []StepError{{Message: "give the steps: a JSON array of steps, each an object with an op"}}
	}
	if len(raw) > maxStepsJSON {
		return nil, []StepError{{Message: fmt.Sprintf("the steps are %d bytes; at most %d", len(raw), maxStepsJSON)}}
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, []StepError{{Message: "the steps must be a JSON array of objects: " + jsonMessage(err)}}
	}
	var errs []StepError
	if len(items) == 0 {
		errs = append(errs, StepError{Message: "a scenario needs at least one step"})
	}
	if len(items) > maxSteps {
		errs = append(errs, StepError{Message: fmt.Sprintf("%d steps; at most %d", len(items), maxSteps)})
	}
	steps := make([]Step, 0, len(items))
	for i, it := range items {
		s, serrs := parseStep(i+1, it)
		errs = append(errs, serrs...)
		steps = append(steps, s)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return steps, nil
}

func jsonMessage(err error) string {
	return strings.TrimPrefix(err.Error(), "json: ")
}

// parseStep reads and checks one step.
func parseStep(n int, raw json.RawMessage) (Step, []StepError) {
	var s Step
	bad := func(field, format string, a ...any) []StepError {
		return []StepError{{Step: n, Field: field, Message: fmt.Sprintf(format, a...)}}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return s, bad("", "a step is a JSON object with an op, such as {\"op\":\"click\",\"text\":\"Save\"}")
	}
	opRaw, ok := fields["op"]
	if !ok {
		return s, bad("op", "missing; one of %s", strings.Join(Ops, ", "))
	}
	if err := json.Unmarshal(opRaw, &s.Op); err != nil {
		return s, bad("op", "must be a string")
	}
	spec, ok := stepFields[s.Op]
	if !ok {
		return s, bad("op", "unknown op %q; one of %s", s.Op, strings.Join(Ops, ", "))
	}
	var errs []StepError
	allowed := map[string]bool{"op": true}
	for _, f := range spec.required {
		allowed[f] = true
		if _, ok := fields[f]; !ok {
			errs = append(errs, StepError{Step: n, Field: f, Message: "required for " + s.Op})
		}
	}
	for _, f := range spec.optional {
		allowed[f] = true
	}
	var unknown []string
	for f := range fields {
		if !allowed[f] {
			unknown = append(unknown, f)
		}
	}
	sort.Strings(unknown)
	for _, f := range unknown {
		errs = append(errs, StepError{Step: n, Field: f, Message: fmt.Sprintf("%s takes no %q (it takes %s)", s.Op, f, strings.Join(append(append([]string{}, spec.required...), spec.optional...), ", "))})
	}
	// Each field's type, read one by one so an error names the field.
	for f, v := range fields {
		if !allowed[f] || f == "op" {
			continue
		}
		var err error
		switch f {
		case "view", "text", "label", "selector", "key", "to", "method", "path":
			var str string
			if err = json.Unmarshal(v, &str); err == nil {
				setString(&s, f, str)
			} else {
				err = fmt.Errorf("must be a string")
			}
		case "ms", "timeout_ms":
			var num float64
			if err = json.Unmarshal(v, &num); err != nil || num != float64(int(num)) {
				err = fmt.Errorf("must be a whole number of milliseconds")
			} else if f == "ms" {
				s.MS = int(num)
			} else {
				s.TimeoutMS = int(num)
			}
		case "args":
			if len(v) > maxArgsBytes {
				err = fmt.Errorf("at most %d bytes", maxArgsBytes)
			} else if err = json.Unmarshal(v, &s.Args); err != nil || s.Args == nil {
				err = fmt.Errorf("must be a JSON object")
			}
		case "body":
			t := bytes.TrimSpace(v)
			if len(t) > maxAPIBody {
				err = fmt.Errorf("at most %d bytes", maxAPIBody)
			} else if len(t) == 0 || (t[0] != '{' && t[0] != '[') {
				err = fmt.Errorf("must be a JSON object or array")
			} else {
				s.Body = append(json.RawMessage{}, t...)
			}
		}
		if err != nil {
			errs = append(errs, StepError{Step: n, Field: f, Message: err.Error()})
		}
	}
	if len(errs) > 0 {
		return s, errs
	}
	return s, checkStep(n, s)
}

func setString(s *Step, f, v string) {
	switch f {
	case "view":
		s.View = v
	case "text":
		s.Text = v
	case "label":
		s.Label = v
	case "selector":
		s.Selector = v
	case "key":
		s.Key = v
	case "to":
		s.To = v
	case "method":
		s.Method = v
	case "path":
		s.Path = v
	}
}

// checkStep checks a step's values once their types are right.
func checkStep(n int, s Step) []StepError {
	var errs []StepError
	add := func(field, format string, a ...any) {
		errs = append(errs, StepError{Step: n, Field: field, Message: fmt.Sprintf(format, a...)})
	}
	text := func(field, v string, max int) {
		if strings.TrimSpace(v) == "" {
			add(field, "must not be empty")
		} else if len([]rune(v)) > max {
			add(field, "at most %d characters", max)
		}
	}
	// one checks that exactly one of the target fields is given.
	one := func(given map[string]string, names ...string) {
		var set []string
		for _, f := range names {
			if given[f] != "" {
				set = append(set, f)
			}
		}
		if len(set) != 1 {
			add("", "%s needs exactly one of %s", s.Op, strings.Join(names, ", "))
		}
	}
	switch s.Op {
	case "open":
		if why := checkView(s.View); why != "" {
			add("view", "%s", why)
		}
	case "click":
		one(map[string]string{"text": s.Text, "label": s.Label, "selector": s.Selector}, "text", "label", "selector")
	case "type":
		one(map[string]string{"label": s.Label, "selector": s.Selector}, "label", "selector")
		if s.Text == "" {
			add("text", "must not be empty")
		} else if len([]rune(s.Text)) > maxTypeLen {
			add("text", "at most %d characters", maxTypeLen)
		}
	case "key":
		if why := checkKey(s.Key); why != "" {
			add("key", "%s", why)
		}
	case "wait":
		if s.MS < 1 || s.MS > maxWaitMS {
			add("ms", "between 1 and %d", maxWaitMS)
		}
	case "wait_text":
		text("text", s.Text, maxTextLen)
		if s.TimeoutMS != 0 && (s.TimeoutMS < 1 || s.TimeoutMS > maxWaitTextMS) {
			add("timeout_ms", "between 1 and %d", maxWaitTextMS)
		}
	case "caption":
		text("text", s.Text, maxTextLen)
		if s.MS < minCaptionMS || s.MS > maxCaptionMS {
			add("ms", "between %d and %d", minCaptionMS, maxCaptionMS)
		}
	case "point":
		one(map[string]string{"text": s.Text, "label": s.Label}, "text", "label")
	case "scroll":
		one(map[string]string{"to": s.To, "text": s.Text}, "to", "text")
		if s.To != "" && s.To != "top" && s.To != "bottom" {
			add("to", "top or bottom (or give text to scroll to)")
		}
	case "api":
		if why := checkAPI(s.Method, s.Path); why != "" {
			add("path", "%s", why)
		}
		if len(s.Body) > 0 && s.Method == "GET" {
			add("body", "a GET takes no body")
		}
	}
	for _, f := range []struct{ name, v string }{{"text", s.Text}, {"label", s.Label}} {
		if f.v != "" && s.Op != "type" && s.Op != "caption" && s.Op != "wait_text" && len([]rune(f.v)) > maxTextLen {
			add(f.name, "at most %d characters", maxTextLen)
		}
	}
	if len(s.Selector) > maxSelectorLen {
		add("selector", "at most %d characters", maxSelectorLen)
	}
	return errs
}

// checkView says what is wrong with a view id for an open step, or "".
func checkView(v string) string {
	if !viewRe.MatchString(v) {
		return "a view id, such as create, projects or stage (lower case letters, digits, dots, dashes)"
	}
	for _, r := range refusedViews {
		if v == r || strings.HasPrefix(v, r+".") {
			return fmt.Sprintf("Stage does not open %s: %s", r, map[string]string{
				"terminal": "a shell runs as the host's user, outside the disposable instance",
				"browser":  "it reaches websites outside the disposable instance",
			}[r])
		}
	}
	return ""
}

// checkKey says what is wrong with a key step's key, or "".
func checkKey(k string) string {
	if k == "" {
		return "must not be empty"
	}
	parts := strings.Split(k, "+")
	base := parts[len(parts)-1]
	if base == "" && len(parts) >= 2 { // "Control++"
		base = "+"
		parts = parts[:len(parts)-1]
	}
	seen := map[string]bool{}
	for _, m := range parts[:len(parts)-1] {
		if !modifierNames[m] || seen[m] {
			return fmt.Sprintf("%q is not a modifier (Control, Shift, Alt, Meta, each once)", m)
		}
		seen[m] = true
	}
	if keyNames[base] {
		return ""
	}
	if r := []rune(base); len(r) == 1 && r[0] >= 0x20 && r[0] < 0x7f {
		return ""
	}
	return fmt.Sprintf("%q is not a key Stage presses: one printable character or Enter, Escape, Tab, Backspace, Delete, Space, ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Home, End, PageUp, PageDown, with modifiers before it (Control+k)", base)
}

// checkAPI says what is wrong with an api step's method and path, or "". An api step seeds data
// in the disposable instance, nothing else: it may not reach generation, change settings (the
// dead suite endpoints are what keep a run from spending), reach Stage, the terminal or the
// browser inside the instance, or sign-in and accounts.
func checkAPI(method, p string) string {
	switch method {
	case "GET", "POST", "PUT":
	default:
		return fmt.Sprintf("method is GET, POST or PUT, not %q", method)
	}
	if len(p) > maxPathLen {
		return fmt.Sprintf("at most %d characters", maxPathLen)
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return "a path on the disposable instance, starting /api/"
	}
	clean := u.Path
	if !strings.HasPrefix(clean, "/api/") || path.Clean(clean) != clean || strings.Contains(clean, "//") || strings.Contains(u.RawPath, "%2") {
		return "a clean path starting /api/ (no .., no //, no encoded slashes)"
	}
	low := strings.ToLower(clean)
	switch {
	case low == "/api/m/media/run" || strings.HasPrefix(low, "/api/m/media/run/"):
		return "refused: /api/m/media/run generates media (paid); Stage never generates"
	case strings.HasPrefix(low, "/api/m/media/") && method != "GET":
		return "refused: Stage only reads the media module"
	case (low == "/api/settings" || strings.HasPrefix(low, "/api/settings/")) && method != "GET":
		return "refused: a scenario may not change settings (the disposable instance's suite endpoints are kept dead so nothing is spent)"
	case strings.HasPrefix(low, "/api/m/stage/"), low == "/api/m/stage":
		return "refused: no Stage runs inside a disposable instance"
	case strings.HasPrefix(low, "/api/m/terminal/"), strings.HasPrefix(low, "/api/m/browser/"):
		return "refused: the terminal and the browser reach outside the disposable instance"
	case isIdentityPath(low):
		return "refused: sign-in and accounts are not part of a demo (Stage signs the disposable instance in itself)"
	}
	return ""
}

// identityPaths are the sign-in routes (Surface's app/auth.go): an api step may not reach them
// (a sign-out would put the sign-in in the recording).
var identityPaths = []string{"/api/setup", "/api/login", "/api/logout", "/api/password", "/api/token", "/api/pair", "/api/recover", "/api/passkey", "/api/invite", "/api/identity"}

func isIdentityPath(low string) bool {
	for _, p := range identityPaths {
		if low == p || strings.HasPrefix(low, p+"/") {
			return true
		}
	}
	return false
}

// estimateMS is roughly how long the steps take to play, for the director to aim at 20 to 60
// seconds. Captions do not hold the steps; the run waits for the last one to end.
func estimateMS(steps []Step) int {
	total, captionEnd := 0, 0
	for _, s := range steps {
		switch s.Op {
		case "open":
			total += 1500
		case "click":
			total += 900
		case "type":
			total += 300 + len([]rune(s.Text))*typeDelay
		case "key":
			total += 300
		case "wait":
			total += s.MS
		case "wait_text":
			total += 500
		case "caption":
			captionEnd = max(captionEnd, total+s.MS)
		case "point":
			total += pointMS
		case "scroll":
			total += 800
		case "api":
			total += 100
		}
	}
	return max(total, captionEnd) + endHoldMS
}

const (
	typeDelay = 45   // ms between typed characters
	endHoldMS = 1000 // the last frame is held this long
)
