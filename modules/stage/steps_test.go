package stage

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// errsOf validates steps and returns the errors as lines.
func errsOf(t *testing.T, steps string) []string {
	t.Helper()
	_, errs := parseSteps(json.RawMessage(steps))
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.String())
	}
	return out
}

func wantErr(t *testing.T, steps, contains string) {
	t.Helper()
	errs := errsOf(t, steps)
	for _, e := range errs {
		if strings.Contains(e, contains) {
			return
		}
	}
	t.Errorf("%s: want an error containing %q, got %q", steps, contains, errs)
}

func TestValidStepsOfEveryOp(t *testing.T) {
	steps := `[
		{"op":"open","view":"create","args":{"tab":"image"}},
		{"op":"click","text":"Save"}, {"op":"click","label":"Close"}, {"op":"click","selector":"button.primary"},
		{"op":"type","label":"Name","text":"Channel 404"}, {"op":"type","selector":"textarea","text":"two\nlines"},
		{"op":"key","key":"Enter"}, {"op":"key","key":"Control+k"}, {"op":"key","key":"Shift+Tab"}, {"op":"key","key":"a"}, {"op":"key","key":"Control++"},
		{"op":"wait","ms":10000}, {"op":"wait_text","text":"Saved"}, {"op":"wait_text","text":"Saved","timeout_ms":15000},
		{"op":"caption","text":"Hello","ms":500}, {"op":"point","text":"Save"}, {"op":"point","label":"Close"},
		{"op":"scroll","to":"top"}, {"op":"scroll","to":"bottom"}, {"op":"scroll","text":"Spend"},
		{"op":"api","method":"POST","path":"/api/m/projects/projects","body":{"name":"x"}},
		{"op":"api","method":"GET","path":"/api/m/media/spend?since=all"},
		{"op":"api","method":"PUT","path":"/api/m/notes/file","body":[1,2]}
	]`
	got, errs := parseSteps(json.RawMessage(steps))
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if len(got) != 23 || got[0].Args["tab"] != "image" || got[5].Text != "two\nlines" || got[20].Body == nil {
		t.Fatalf("parsed %+v", got)
	}
}

func TestUnknownOpsAndFieldsAreRefused(t *testing.T) {
	wantErr(t, `[{"op":"hover","text":"x"}]`, `unknown op "hover"`)
	wantErr(t, `[{"text":"x"}]`, "(op): missing")
	wantErr(t, `[{"op":3}]`, "(op): must be a string")
	wantErr(t, `[{"op":"click","text":"Save","force":true}]`, `click takes no "force"`)
	wantErr(t, `[{"op":"wait","ms":100,"text":"x"}]`, `wait takes no "text"`)
	wantErr(t, `["click"]`, "a step is a JSON object")
	wantErr(t, `{"op":"wait","ms":1}`, "must be a JSON array")
	wantErr(t, `[]`, "at least one step")
	wantErr(t, ``, "give the steps")
	wantErr(t, `[{"op":"open"}]`, "(view): required for open")
	wantErr(t, `[{"op":"caption","text":"x"}]`, "(ms): required for caption")
	wantErr(t, `[{"op":"click","text":5}]`, "(text): must be a string")
	wantErr(t, `[{"op":"wait","ms":"100"}]`, "whole number")
	wantErr(t, `[{"op":"wait","ms":1.5}]`, "whole number")
	wantErr(t, `[{"op":"open","view":"create","args":[1]}]`, "(args): must be a JSON object")
	wantErr(t, `[{"op":"api","method":"POST","path":"/api/x","body":"text"}]`, "(body): must be a JSON object or array")
	// The step number is 1-based and every bad step is reported.
	errs := errsOf(t, `[{"op":"wait","ms":1},{"op":"nope"},{"op":"wait","ms":0}]`)
	if len(errs) != 2 || !strings.HasPrefix(errs[0], "step 2 ") || !strings.HasPrefix(errs[1], "step 3 ") {
		t.Fatalf("errors %q", errs)
	}
}

func TestLimits(t *testing.T) {
	many := make([]string, maxSteps+1)
	for i := range many {
		many[i] = `{"op":"wait","ms":1}`
	}
	wantErr(t, "["+strings.Join(many, ",")+"]", fmt.Sprintf("61 steps; at most %d", maxSteps))
	if errs := errsOf(t, "["+strings.Join(many[:maxSteps], ",")+"]"); len(errs) != 0 {
		t.Fatalf("60 steps: %v", errs)
	}
	wantErr(t, `[{"op":"wait","ms":10001}]`, "between 1 and 10000")
	wantErr(t, `[{"op":"wait","ms":0}]`, "between 1 and 10000")
	wantErr(t, `[{"op":"wait_text","text":"x","timeout_ms":15001}]`, "between 1 and 15000")
	wantErr(t, `[{"op":"caption","text":"x","ms":499}]`, "between 500 and 10000")
	wantErr(t, `[{"op":"caption","text":"x","ms":10001}]`, "between 500 and 10000")
	wantErr(t, `[{"op":"caption","text":"  ","ms":1000}]`, "must not be empty")
	wantErr(t, `[{"op":"caption","text":"`+strings.Repeat("x", 201)+`","ms":1000}]`, "at most 200 characters")
	wantErr(t, `[{"op":"click","text":"`+strings.Repeat("x", 201)+`"}]`, "at most 200 characters")
	wantErr(t, `[{"op":"type","label":"x","text":"`+strings.Repeat("x", 501)+`"}]`, "at most 500 characters")
	wantErr(t, `[{"op":"click","selector":"`+strings.Repeat("a", 201)+`"}]`, "at most 200 characters")
	wantErr(t, `[{"op":"api","method":"POST","path":"/api/x","body":{"a":"`+strings.Repeat("x", maxAPIBody)+`"}}]`, "at most 16384 bytes")
}

func TestExactlyOneTarget(t *testing.T) {
	wantErr(t, `[{"op":"click"}]`, "click needs exactly one of text, label, selector")
	wantErr(t, `[{"op":"click","text":"a","label":"b"}]`, "exactly one of")
	wantErr(t, `[{"op":"type","text":"a"}]`, "type needs exactly one of label, selector")
	wantErr(t, `[{"op":"type","label":"a","text":""}]`, "(text): must not be empty")
	wantErr(t, `[{"op":"point","selector":"a"}]`, `point takes no "selector"`)
	wantErr(t, `[{"op":"scroll"}]`, "scroll needs exactly one of to, text")
	wantErr(t, `[{"op":"scroll","to":"middle"}]`, "top or bottom")
}

func TestViewsAndKeys(t *testing.T) {
	wantErr(t, `[{"op":"open","view":"Create"}]`, "a view id")
	wantErr(t, `[{"op":"open","view":"../x"}]`, "a view id")
	wantErr(t, `[{"op":"open","view":"terminal"}]`, "Stage does not open terminal")
	wantErr(t, `[{"op":"open","view":"browser"}]`, "Stage does not open browser")
	wantErr(t, `[{"op":"open","view":"terminal.session"}]`, "Stage does not open terminal")
	wantErr(t, `[{"op":"key","key":"F13"}]`, "not a key Stage presses")
	wantErr(t, `[{"op":"key","key":"Hyper+a"}]`, "not a modifier")
	wantErr(t, `[{"op":"key","key":"Control+Control+a"}]`, "not a modifier")
	wantErr(t, `[{"op":"key","key":"é"}]`, "not a key Stage presses")
	for _, k := range []struct {
		key        string
		code       string
		vk, mods   int
		text, name string
	}{
		{"Enter", "Enter", 13, 0, "\r", "Enter"},
		{"Space", "Space", 32, 0, " ", " "},
		{"a", "KeyA", 'A', 0, "a", "a"},
		{"Control+k", "KeyK", 'K', 2, "", "k"},
		{"Shift+Tab", "Tab", 9, 8, "", "Tab"},
		{"Meta+Shift+7", "Digit7", '7', 12, "", "7"},
		{"Control++", "", '+', 2, "", "+"},
	} {
		e := keyEventOf(k.key)
		if e.Code != k.code || e.VK != k.vk || e.Modifiers != k.mods || e.Text != k.text || e.Key != k.name {
			t.Errorf("%s: %+v", k.key, e)
		}
	}
}

func TestRefusedAPIPaths(t *testing.T) {
	for _, c := range []struct{ method, path, why string }{
		{"POST", "/api/m/media/run", "generates media"},
		{"GET", "/api/m/media/run", "generates media"},
		{"POST", "/api/m/media/limits", "only reads the media module"},
		{"PUT", "/api/m/media/x", "only reads the media module"},
		{"POST", "/API/M/MEDIA/RUN", "a clean path"},
		{"PUT", "/api/settings/media.design_url", "may not change settings"},
		{"POST", "/api/settings", "may not change settings"},
		{"POST", "/api/m/stage/run", "no Stage runs inside"},
		{"GET", "/api/m/terminal/sessions", "reach outside"},
		{"POST", "/api/m/browser/fetch", "reach outside"},
		{"DELETE", "/api/m/projects/x", "GET, POST or PUT"},
		{"GET", "/healthz", "starting /api/"},
		{"GET", "http://example.com/api/x", "a path on the disposable instance"},
		{"GET", "//example.com/api/x", "a path on the disposable instance"},
		{"GET", "/api/m/projects/../../x", "a clean path"},
		{"GET", "/api/m/projects/%2e%2e/x", "a clean path"},
		{"GET", "/api/m//media/run", "a clean path"},
		{"GET", "/api/x#frag", "a path on the disposable instance"},
		{"POST", "/api/logout", "sign-in and accounts"},
		{"POST", "/api/login", "sign-in and accounts"},
		{"POST", "/api/identity/keys", "sign-in and accounts"},
		{"GET", "/api/identity/profile", "sign-in and accounts"},
		{"PUT", "/api/password", "sign-in and accounts"},
		{"POST", "/api/token", "sign-in and accounts"},
		{"POST", "/api/Setup", "sign-in and accounts"},
	} {
		why := checkAPI(c.method, c.path)
		if !strings.Contains(why, c.why) {
			t.Errorf("%s %s: %q, want %q", c.method, c.path, why, c.why)
		}
	}
	for _, ok := range []struct{ method, path string }{
		{"GET", "/api/m/media/spend"}, {"GET", "/api/settings"}, {"POST", "/api/m/projects/projects"},
		{"POST", "/api/desk/actions"}, {"PUT", "/api/m/notes/file?path=a.md"}, {"GET", "/api/identityx"}, {"POST", "/api/m/notes/login"},
	} {
		if why := checkAPI(ok.method, ok.path); why != "" {
			t.Errorf("%s %s refused: %s", ok.method, ok.path, why)
		}
	}
	// The step carries the refusal as a step error, on its path.
	wantErr(t, `[{"op":"api","method":"POST","path":"/api/m/media/run","body":{"tool":"media_sfx"}}]`, "step 1 (path): refused")
	wantErr(t, `[{"op":"api","method":"GET","path":"/api/x","body":{}}]`, "a GET takes no body")
}

func TestScenarioChecks(t *testing.T) {
	ok := json.RawMessage(`[{"op":"wait","ms":1}]`)
	if _, errs := checkScenario(ScenarioInput{Title: "x", Steps: ok}); len(errs) > 0 {
		t.Fatal(errs)
	}
	snap, _ := checkScenario(ScenarioInput{Title: " x ", Steps: ok})
	if snap.Width != 1280 || snap.Title != "x" {
		t.Fatalf("defaults %+v", snap)
	}
	for _, c := range []struct {
		in   ScenarioInput
		want string
	}{
		{ScenarioInput{Steps: ok}, "a scenario needs a title"},
		{ScenarioInput{Title: strings.Repeat("t", 121), Steps: ok}, "at most 120"},
		{ScenarioInput{Title: "x", Width: 800, Steps: ok}, "1280 (a desktop"},
		{ScenarioInput{Title: "x", Description: strings.Repeat("d", 2001), Steps: ok}, "at most 2000"},
	} {
		_, errs := checkScenario(c.in)
		if len(errs) == 0 || !strings.Contains(stepsError(errs).Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.in, errs, c.want)
		}
	}
}

// The built-in examples validate, at their widths, and run 20 to 60 seconds.
func TestExamplesValidate(t *testing.T) {
	ex := Examples()
	if len(ex) != 2 || ex[0].Title != "Tour of Create" || ex[0].Width != 1280 || ex[1].Title != "Projects on a phone" || ex[1].Width != 390 {
		t.Fatalf("examples %+v", ex)
	}
	for _, e := range ex {
		b, _ := json.Marshal(e.Steps)
		if _, errs := checkScenario(ScenarioInput{Title: e.Title, Width: e.Width, Steps: b}); len(errs) > 0 {
			t.Errorf("%s: %v", e.ID, errs)
		}
		if ms := estimateMS(e.Steps); ms < 20000 || ms > 60000 {
			t.Errorf("%s: about %d ms, want 20 to 60 s", e.ID, ms)
		}
		for _, s := range e.Steps {
			if s.Op == "api" && s.Method != "POST" {
				t.Errorf("%s: an api step only seeds: %+v", e.ID, s)
			}
			if s.Op == "click" && strings.Contains(strings.ToLower(s.Text), "generate") {
				t.Errorf("%s clicks Generate", e.ID)
			}
		}
	}
}

func TestEstimate(t *testing.T) {
	steps, _ := parseSteps(json.RawMessage(`[{"op":"caption","text":"x","ms":5000},{"op":"wait","ms":1000}]`))
	// The caption outlasts the wait: the run holds it, then the end.
	if got := estimateMS(steps); got != 5000+endHoldMS {
		t.Fatalf("estimate %d", got)
	}
	steps, _ = parseSteps(json.RawMessage(`[{"op":"wait","ms":3000},{"op":"point","text":"x"}]`))
	if got := estimateMS(steps); got != 3000+pointMS+endHoldMS {
		t.Fatalf("estimate %d", got)
	}
}
