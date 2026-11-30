package media

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// POST /run runs a media tool by the same path as the agent's call: under the limits it
// runs and is recorded with its cost.
func TestRunRouteRunsAMediaTool(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) {
		f.cost, f.estimate, f.costNote = 0.03, 0.03, "style=rd_fast__default balance_cost=0.03"
	})
	code, body := r.h.Do("POST", "/run", `{"tool":"media_image_generate","input":{"prompt":"a paintbrush","provider":"retro-diffusion","model":"rd_fast__default","size":"64x64","n":1}}`)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var res Result
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" || res.Approval != "auto" || res.CostUSD != 0.03 || !strings.HasPrefix(res.Cost, "Cost $0.03 (today $0.03 of $25.00)") {
		t.Fatalf("result %+v", res)
	}
	if r.design.count("design_generate") != 1 {
		t.Fatalf("submits %d", r.design.count("design_generate"))
	}
	args := r.design.args["design_generate"][0]
	if args["prompt"] != "a paintbrush" || args["model"] != "rd_fast__default" || args["size"] != "64x64" {
		t.Fatalf("suite got %v", args)
	}
	if rows := r.rows(); len(rows) != 1 || rows[0].Status != StatusDone || rows[0].Tool != "design_generate" {
		t.Fatalf("ledger %+v", rows)
	}
}

// Over a limit, the route shows the same blocking approval card; denied, nothing reaches
// the suite and the ledger has the denial.
func TestRunRouteGoesThroughTheGate(t *testing.T) {
	r := start(t)
	r.setting("per_call_limit_usd", 0)
	stop := r.answer("reject")
	code, body := r.h.Do("POST", "/run", `{"tool":"media_image_generate","input":{"prompt":"a mural","provider":"openai-api","timeout_seconds":5}}`)
	if n := stop(); n != 1 {
		t.Fatalf("%d cards answered, want 1", n)
	}
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var res Result
	_ = json.Unmarshal([]byte(body), &res)
	if res.Status != "denied" || !strings.Contains(res.Cost, "not run") {
		t.Fatalf("result %+v", res)
	}
	if r.design.count("design_generate") != 0 {
		t.Fatal("the suite was called after a denial")
	}
	if c := r.h.CardStore.Shown; len(c) != 1 || c[0].Kind != "approval" || !c[0].Blocking {
		t.Fatalf("cards %+v", c)
	}
	if rows := r.rows(); len(rows) != 1 || rows[0].Status != StatusDenied {
		t.Fatalf("ledger %+v", rows)
	}
}

// Only the module's media_* tools run; anything else is a 400 and reaches no suite.
func TestRunRouteRefusesOtherTools(t *testing.T) {
	r := start(t)
	for _, body := range []string{
		`{"tool":"design_generate","input":{"prompt":"x"}}`,
		`{"tool":"media_nope","input":{}}`,
		`{"tool":"assets_search","input":{}}`,
		`{"tool":"","input":{}}`,
		`{"tool":"media_image_generate","input":"a string"}`,
		`not json`,
	} {
		code, out := r.h.Do("POST", "/run", body)
		if code != http.StatusBadRequest || !strings.Contains(out, "error") {
			t.Errorf("%s: status %d %s, want 400", body, code, out)
		}
	}
	if n := r.design.count("design_generate") + r.audio.count("audio_tts"); n != 0 {
		t.Fatalf("%d suite calls", n)
	}
	if rows := r.rows(); len(rows) != 0 {
		t.Fatalf("ledger %+v", rows)
	}
	// A media tool's own refusal (no prompt) is the tool's error, not a 400 of the route.
	if code, out := r.h.Do("POST", "/run", `{"tool":"media_image_generate","input":{}}`); code != http.StatusUnprocessableEntity || !strings.Contains(out, "prompt is required") {
		t.Fatalf("status %d %s", code, out)
	}
}
