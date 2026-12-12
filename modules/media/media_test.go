package media

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

// clock is a settable now for the module.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

type rig struct {
	t      *testing.T
	m      *mod
	h      *moduletest.Host
	design *fakeSuite
	audio  *fakeSuite
	clock  *clock
}

func start(t *testing.T) *rig { t.Helper(); return startAuth(t, nil) }

// startAuth starts the module with auth as its suites' token provider (nil: the process-wide
// one, unconfigured in tests).
func startAuth(t *testing.T, auth *suiteauth.Provider) *rig {
	t.Helper()
	r := &rig{t: t, design: newFakeSuite(t, "design"), audio: newFakeSuite(t, "audio"),
		clock: &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}}
	r.m = New().(*mod)
	r.m.auth = auth
	r.m.now = r.clock.now
	r.m.poll = time.Hour // the tests run reconcile themselves
	r.h = moduletest.Start(t, r.m)
	r.setting("design_url", r.design.srv.URL)
	r.setting("audio_url", r.audio.srv.URL)
	return r
}

func (r *rig) setting(k string, v any) {
	r.t.Helper()
	if err := r.h.Settings.Set(context.Background(), k, v); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) call(tool, in string) (*Result, error) {
	out, err := r.h.Tool(tool, in)
	if err != nil {
		return nil, err
	}
	res, ok := out.(*Result)
	if !ok {
		r.t.Fatalf("%s returned %T", tool, out)
	}
	return res, nil
}

func (r *rig) rows() []Call {
	r.t.Helper()
	c, err := r.m.st.recent(context.Background(), 100, match{})
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *rig) spend() float64 {
	r.t.Helper()
	s, err := r.m.summary(context.Background(), 0, Filter{})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.SpendTodayUSD
}

// answer responds to every card the module shows, until stop is closed, with action
// ("approve" or "reject"), and counts them.
func (r *rig) answer(action string) (stop func() int) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	n := 0
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			open, _ := r.h.CardStore.List(context.Background(), false)
			for _, c := range open {
				if _, err := r.h.CardStore.Respond(context.Background(), c.ID, module.CardOutcome{Status: "submitted",
					Decisions: []module.CardDecision{{ItemID: "approval", Action: action}}}); err == nil {
					n++
				}
			}
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return func() int { close(done); wg.Wait(); return n }
}

func TestUnderLimitCallRunsAndRecordsCost(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) { f.cost, f.estimate, f.costNote = 0.067, 0.06, "OpenRouter usage.cost" })
	res, err := r.call("media_image_generate", `{"prompt":"a red fox","provider":"openrouter","model":"google/gemini-3.1-flash-image"}`)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" || res.Approval != "auto" || res.CostUSD != 0.067 || res.CostIsEstimate {
		t.Fatalf("result %+v", res)
	}
	if res.EstimateUSD != 0.06 || !strings.Contains(res.EstimateBasis, "design_models") {
		t.Fatalf("estimate %v from %q, want the suite's 0.06", res.EstimateUSD, res.EstimateBasis)
	}
	if res.SpendTodayUSD != 0.067 || res.DailyLimitUSD != 25 || res.Cost != "Cost $0.07 (today $0.07 of $25.00)" {
		t.Fatalf("spend %v limit %v line %q", res.SpendTodayUSD, res.DailyLimitUSD, res.Cost)
	}
	if len(r.h.CardStore.Shown) != 0 || r.design.count("design_generate") != 1 {
		t.Fatalf("cards %d, submits %d", len(r.h.CardStore.Shown), r.design.count("design_generate"))
	}
	rows := r.rows()
	if len(rows) != 1 || rows[0].Status != StatusDone || rows[0].ActualUSD == nil || *rows[0].ActualUSD != 0.067 ||
		rows[0].JobID != "job_1" || len(rows[0].AssetIDs) != 1 || rows[0].Provider != "fakeprov" || rows[0].Model != "fakemodel" {
		t.Fatalf("ledger %+v", rows)
	}
	// override_cap is never passed through, whatever the input says.
	if _, ok := r.design.args["design_generate"][0]["override_cap"]; ok {
		t.Fatal("override_cap reached the suite")
	}
	if !contains(r.h.Bus.Topics(), "media.changed") {
		t.Fatalf("no media.changed: %v", r.h.Bus.Topics())
	}
}

func TestAudioEstimateIsFlagged(t *testing.T) {
	r := start(t)
	r.audio.set(func(f *fakeSuite) { f.cost, f.costNote = 0.04, "ElevenLabs credits; $ is an estimate" })
	res, err := r.call("media_sfx", `{"prompt":"coin pickup","variations":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if res.EstimateUSD != 0.04 || res.CostUSD != 0.04 || !res.CostIsEstimate || !strings.Contains(res.Cost, "~$0.04 (estimate)") {
		t.Fatalf("result %+v", res)
	}
	if got := r.audio.args["audio_sfx"][0]["variations"]; got != float64(2) {
		t.Fatalf("variations passed as %v", got)
	}
}

func TestFreeCallsAreRecordedAtZero(t *testing.T) {
	r := start(t)
	res, err := r.call("media_vectorize", `{"asset_id":"ast_1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" || res.CostUSD != 0 || len(res.AssetIDs) != 1 || res.AssetIDs[0] != "ast_vec" {
		t.Fatalf("result %+v", res)
	}
	// Free calls never wait for the owner, even with the day over its limit.
	r.setting("daily_limit_usd", 0)
	if res, err = r.call("media_voice", `{"text":"hello"}`); err != nil || res.Status != "done" || res.EstimateUSD != 0 {
		t.Fatalf("kokoro voice: %+v %v", res, err)
	}
	if len(r.h.CardStore.Shown) != 0 {
		t.Fatal("a free call showed a card")
	}
}

func TestOverPerCallLimitAsksAndDenyCallsNothing(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) { f.estimate = 12 })
	stop := r.answer("reject")
	res, err := r.call("media_image_generate", `{"prompt":"a huge mural","provider":"openrouter","model":"x/expensive"}`)
	if n := stop(); n != 1 {
		t.Fatalf("%d cards answered, want 1", n)
	}
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "denied" || !strings.Contains(res.Message, "denied") || res.CostUSD != 0 {
		t.Fatalf("result %+v", res)
	}
	if r.design.count("design_generate") != 0 {
		t.Fatal("the suite was called after a denial")
	}
	c := r.h.CardStore.Shown[0]
	var p struct{ Summary string }
	_ = json.Unmarshal(c.Payload, &p)
	for _, want := range []string{"media_image_generate", "a huge mural", "$12.00", "$0.00", "$25.00", "per-call limit $10.00"} {
		if !strings.Contains(p.Summary, want) {
			t.Errorf("card summary lacks %q: %s", want, p.Summary)
		}
	}
	if c.Kind != "approval" || !c.Blocking {
		t.Fatalf("card %+v", c)
	}
	rows := r.rows()
	if len(rows) != 1 || rows[0].Status != StatusDenied || rows[0].CardID != c.ID || r.spend() != 0 {
		t.Fatalf("ledger %+v", rows)
	}
}

func TestUnansweredCardTimesOutAsDenied(t *testing.T) {
	r := start(t)
	r.audio.set(func(f *fakeSuite) { f.estimate = 11 })
	// 70,000 characters with ElevenLabs is about $12.60: over the per-call limit.
	res, err := r.call("media_voice", `{"text":"`+strings.Repeat("a", 70000)+`","provider":"elevenlabs","timeout_seconds":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "denied" || !strings.Contains(res.Message, "did not answer") || r.audio.count("audio_tts") != 0 {
		t.Fatalf("result %+v", res)
	}
	if c := r.h.CardStore.Shown[0]; c.Status != "expired" {
		t.Fatalf("card left %q", c.Status)
	}
}

func TestDailyAccumulationAsksAndApproveProceeds(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) { f.estimate, f.cost = 9.5, 9.5 })
	in := `{"prompt":"poster","provider":"openrouter","model":"x/pricey"}`
	for i := 0; i < 2; i++ {
		if res, err := r.call("media_image_generate", in); err != nil || res.Approval != "auto" {
			t.Fatalf("call %d: %+v %v", i, res, err)
		}
	}
	if got := r.spend(); got != 19 {
		t.Fatalf("spend %v, want 19", got)
	}
	stop := r.answer("approve")
	res, err := r.call("media_image_generate", in)
	if n := stop(); n != 1 {
		t.Fatalf("%d cards, want 1", n)
	}
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "done" || res.Approval != "owner" || res.SpendTodayUSD != 28.5 || r.design.count("design_generate") != 3 {
		t.Fatalf("result %+v", res)
	}
	var p struct{ Summary string }
	_ = json.Unmarshal(r.h.CardStore.Shown[0].Payload, &p)
	if !strings.Contains(p.Summary, "Today's spend $19.00 of the $25.00 daily limit") {
		t.Fatalf("summary %s", p.Summary)
	}
	if rows := r.rows(); rows[0].Status != StatusDone || rows[0].CardID == "" {
		t.Fatalf("approved row %+v", rows[0])
	}
}

func TestSuiteErrorMarksRowFailed(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) {
		f.failSubmit = "ProviderError: provider openrouter unavailable: OPENROUTER_API_KEY not set"
	})
	_, err := r.call("media_image_generate", `{"prompt":"x","provider":"openrouter"}`)
	if err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY not set") || !strings.Contains(err.Error(), "refused or failed") {
		t.Fatalf("err %v", err)
	}
	// A job that fails in the suite is failed in the ledger too.
	r.audio.set(func(f *fakeSuite) { f.failJob = "elevenlabs music 401: missing_permissions" })
	if _, err = r.call("media_music", `{"prompt":"calm","seconds":30}`); err == nil || !strings.Contains(err.Error(), "missing_permissions") {
		t.Fatalf("job failure: %v", err)
	}
	// An endpoint nobody answers fails the row as well.
	r.setting("design_url", "http://127.0.0.1:1/design-suite")
	if _, err = r.call("media_image_generate", `{"prompt":"y","provider":"pixellab"}`); err == nil || !strings.Contains(err.Error(), "could not be reached") {
		t.Fatalf("unreachable: %v", err)
	}
	// Refused and failed calls charge nothing, and so does a suite nobody answers: the session
	// never opened, so the call was never sent.
	for _, c := range r.rows() {
		if c.Status != StatusFailed || c.Error == "" {
			t.Errorf("row %s left %s (%q)", c.ID, c.Status, c.Error)
		}
	}
	if len(r.rows()) != 3 || r.spend() != 0 {
		t.Fatalf("rows %d spend %v", len(r.rows()), r.spend())
	}
}

// A call that breaks after it was sent may have run: it is "unknown" and counts at its estimate.
func TestBrokenAfterSendIsUnknown(t *testing.T) {
	r := start(t)
	inner := r.design.srv.Config.Handler
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"tools/call"`)) && bytes.Contains(body, []byte(`design_generate`)) {
			panic(http.ErrAbortHandler) // the request arrived; the connection drops before an answer
		}
		inner.ServeHTTP(w, req)
	}))
	t.Cleanup(cut.Close)
	r.setting("design_url", cut.URL)
	if _, err := r.call("media_image_generate", `{"prompt":"y","provider":"pixellab"}`); err == nil {
		t.Fatal("want an error")
	}
	rows := r.rows()
	if len(rows) != 1 || rows[0].Status != StatusUnknown || rows[0].EstimateUSD <= 0 || r.spend() != rows[0].EstimateUSD {
		t.Fatalf("rows %+v spend %v", rows, r.spend())
	}
}

func TestSpendTodayFollowsDayTimezone(t *testing.T) {
	r := start(t)
	r.audio.set(func(f *fakeSuite) { f.cost, f.costNote = 0.5, "ElevenLabs credits; $ is an estimate" })
	r.setting("day_timezone", "America/Los_Angeles")
	// 07:00 UTC on 30 November is 23:00 on the 29th in Los Angeles.
	r.clock.set(time.Date(2026, 11, 30, 7, 0, 0, 0, time.UTC))
	if _, err := r.call("media_music", `{"prompt":"late","seconds":60}`); err != nil {
		t.Fatal(err)
	}
	if d := r.rows()[0].Day; d != "2026-11-29" {
		t.Fatalf("day %q, want 2026-11-29", d)
	}
	// Two hours later it is the 30th there: a new day, nothing spent yet.
	r.clock.set(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))
	if got := r.spend(); got != 0 {
		t.Fatalf("Los Angeles spend %v, want 0", got)
	}
	// In UTC both moments are the 30th.
	r.setting("day_timezone", "UTC")
	if got := r.spend(); got != 0.5 {
		t.Fatalf("UTC spend %v, want 0.5", got)
	}
	if err := (validZone("Mars/Olympus")); err == nil {
		t.Fatal("an unknown zone was accepted")
	}
}

func TestParallelCallsCannotPassTheCapTogether(t *testing.T) {
	r := start(t)
	r.setting("daily_limit_usd", 1)
	hold := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(hold) }) }
	t.Cleanup(release) // a failure below must not leave the suite's requests hanging
	r.audio.set(func(f *fakeSuite) { f.hold, f.cost = hold, 0.75 })
	stop := r.answer("reject")
	// Five calls of $0.75 at once against a $1 day: one fits, the rest must ask.
	var wg sync.WaitGroup
	results := make(chan *Result, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := r.call("media_music", `{"prompt":"loop","seconds":90}`)
			if err != nil {
				t.Error(err)
				return
			}
			results <- res
		}()
	}
	// The one let through is held in the suite (in flight) while the others are checked.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var denied int
		for _, c := range r.rows() {
			if c.Status == StatusDenied {
				denied++
			}
		}
		if denied == 4 {
			break
		}
		if time.Now().After(deadline) {
			release()
			wg.Wait()
			stop()
			t.Fatalf("not 4 denials: %d submits reached the suite; rows %+v", r.audio.count("audio_music"), r.rows())
		}
		time.Sleep(20 * time.Millisecond)
	}
	release()
	wg.Wait()
	close(results)
	if n := stop(); n != 4 {
		t.Fatalf("%d cards, want 4", n)
	}
	var done, denied int
	for res := range results {
		switch res.Status {
		case "done":
			done++
		case "denied":
			denied++
		}
	}
	if done != 1 || denied != 4 || r.audio.count("audio_music") != 1 || r.spend() != 0.75 {
		t.Fatalf("done %d denied %d submits %d spend %v", done, denied, r.audio.count("audio_music"), r.spend())
	}
}

func TestRunningJobIsSettledInTheBackground(t *testing.T) {
	r := start(t)
	r.audio.set(func(f *fakeSuite) { f.cost = 0.5 })
	res, err := r.call("media_music", `{"prompt":"long","seconds":60,"wait_seconds":1}`)
	if err != nil {
		t.Fatal(err)
	}
	// The fake finishes at once, so the wait sees it done; force a running job instead.
	if res.Status != "done" {
		t.Fatalf("result %+v", res)
	}
	r.audio.set(func(f *fakeSuite) { f.jobs["job_9"] = "running" })
	row, err := r.m.st.insert(context.Background(), Call{Day: "2026-11-30", Suite: suiteAudio, Tool: "audio_music", Provider: "elevenlabs",
		EstimateUSD: 0.5, Status: StatusAuto, JobID: "job_9"}, r.clock.now())
	if err != nil {
		t.Fatal(err)
	}
	if got := r.spend(); got != 1.0 {
		t.Fatalf("in-flight spend %v, want 1.0", got)
	}
	r.m.reconcile(context.Background())
	if c, _ := r.m.st.get(context.Background(), row.ID); c.Status != StatusAuto {
		t.Fatalf("still running, but %s", c.Status)
	}
	r.audio.set(func(f *fakeSuite) { f.jobs["job_9"] = "succeeded"; f.cost = 0.3 })
	r.m.reconcile(context.Background())
	if c, _ := r.m.st.get(context.Background(), row.ID); c.Status != StatusDone || c.ActualUSD == nil || *c.ActualUSD != 0.3 {
		t.Fatalf("settled %+v", c)
	}
	// A job the suite does not know is failed. A row cut off before the suite answered is
	// "unknown" once it is old, and keeps counting at its estimate.
	bad, _ := r.m.st.insert(context.Background(), Call{Suite: suiteAudio, Tool: "audio_sfx", EstimateUSD: 0.02, Status: StatusAuto, JobID: "job_gone"}, r.clock.now())
	cut, _ := r.m.st.insert(context.Background(), Call{Suite: suiteDesign, Tool: "design_generate", EstimateUSD: 0.06, Status: StatusAuto}, r.clock.now().Add(-time.Hour))
	r.m.reconcile(context.Background())
	if c, _ := r.m.st.get(context.Background(), bad.ID); c.Status != StatusFailed {
		t.Errorf("unknown job left %s", c.Status)
	}
	if c, _ := r.m.st.get(context.Background(), cut.ID); c.Status != StatusUnknown {
		t.Errorf("cut-off row left %s", c.Status)
	}
}

func TestSpendToolAndRoute(t *testing.T) {
	r := start(t)
	out, err := r.h.Tool("media_spend", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	s := out.(Summary)
	if s.SpendTodayUSD != 0 || s.DailyLimitUSD != 25 || s.PerCallLimitUSD != 10 || s.Timezone != "UTC" || len(s.Recent) != 0 {
		t.Fatalf("summary %+v", s)
	}
	if _, err := r.call("media_sfx", `{"prompt":"click"}`); err != nil {
		t.Fatal(err)
	}
	code, body := r.h.Do("GET", "/spend", "")
	if code != 200 || !strings.Contains(body, `"spend_today_usd":0.04`) || !strings.Contains(body, `"provider":"fakeprov"`) {
		t.Fatalf("%d %s", code, body)
	}
}

func TestToolsAndSettings(t *testing.T) {
	man := New().Manifest()
	want := map[string]module.Level{"media_image_generate": module.LevelAct, "media_image_edit": module.LevelAct, "media_vectorize": module.LevelAct,
		"media_voice": module.LevelAct, "media_sfx": module.LevelAct, "media_music": module.LevelAct, "media_spend": module.LevelRead,
		"media_estimate": module.LevelRead}
	for _, tl := range man.Tools {
		lv, ok := want[tl.Name]
		if !ok || lv != tl.Level {
			t.Errorf("tool %s level %s", tl.Name, tl.Level)
		}
		delete(want, tl.Name)
		var schema map[string]any
		if err := json.Unmarshal(tl.Input, &schema); err != nil {
			t.Errorf("%s schema: %v", tl.Name, err)
		}
		props, _ := schema["properties"].(map[string]any)
		if tl.Level == module.LevelAct && props["timeout_seconds"] == nil {
			t.Errorf("%s has no timeout_seconds", tl.Name)
		}
		if props["override_cap"] != nil {
			t.Errorf("%s offers override_cap", tl.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing tools %v", want)
	}
	for _, s := range man.Settings {
		if !s.Owner {
			t.Errorf("setting %s is not owner-only", s.Key)
		}
	}
	if validURL("ftp://x") == nil || validURL(defaultDesignURL) != nil || validLimit(-1) == nil || validLimit(25) != nil {
		t.Error("setting validation")
	}
}

func TestEstimateTables(t *testing.T) {
	m := &mod{}
	cases := []struct {
		got, want float64
	}{
		{m.imageEstimate(context.Background(), "codex-imagegen", "", "", "1024x1024", "", 1).USD, 0},
		{m.imageEstimate(context.Background(), "openai-api", "", "high", "1536x1024", "", 2).USD, 0.5},
		{m.imageEstimate(context.Background(), "openai-api", "", "", "", "", 1).USD, 0.042},
		{m.imageEstimate(context.Background(), "google-api", "", "", "", "", 1).USD, 0.039},
		{m.imageEstimate(context.Background(), "recraft", "", "", "", "", 1).USD, 0.08},
		{m.imageEstimate(context.Background(), "retro-diffusion", "rd_pro__default", "", "", "", 1).USD, 0.18},
		{m.imageEstimate(context.Background(), "pixellab", "", "", "", "", 9).USD, 0.08},
		{m.imageEstimate(context.Background(), "nope", "", "", "", "", 1).USD, 0.25},
		{ttsEstimate("elevenlabs", strings.Repeat("x", 1000)).USD, 0.18},
		{ttsEstimate("gemini", "hi").USD, 0.001},
		{ttsEstimate("openai", strings.Repeat("x", 1800)).USD, 0.03},
		{ttsEstimate("kokoro", "anything").USD, 0},
		{sfxEstimate(3).USD, 0.06},
		{musicEstimate("elevenlabs", "", 0).USD, 0.5},
		{musicEstimate("elevenlabs", "", 120).USD, 1},
		{musicEstimate("lyria", "", 0).USD, 0.04},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Errorf("case %d: %v, want %v", i, c.got, c.want)
		}
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// media_estimate quotes without calling a paid tool or writing the ledger.
func TestEstimateTool(t *testing.T) {
	r := start(t)
	out, err := r.h.Tool("media_estimate", `{"tool":"media_image_generate","input":{"prompt":"x","provider":"retro-diffusion","model":"rd_fast__default"}}`)
	if err != nil {
		t.Fatal(err)
	}
	q, ok := out.(Quote)
	if !ok || q.EstimateUSD != 0.03 || q.WouldAsk {
		t.Fatalf("quote %+v", out)
	}
	if n := r.design.count("design_generate"); n != 0 {
		t.Fatalf("design_generate called %d times", n)
	}
	if len(r.rows()) != 0 {
		t.Fatal("the estimate wrote the ledger")
	}
	if _, err := r.h.Tool("media_estimate", `{"tool":"design_generate"}`); err == nil {
		t.Fatal("a suite tool name must be refused")
	}
}
