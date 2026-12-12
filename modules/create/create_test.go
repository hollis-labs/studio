package create

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module/moduletest"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hollis-labs/studio/internal/suiteauth"
	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// fakeSuite is a design or audio suite over MCP on a test server. It answers the free reads
// with the shapes the real suites use (shared-services at 4d344fe) and also offers the paid
// tools, so a test can prove they are never called. Nothing leaves the process.
type fakeSuite struct {
	srv   *httptest.Server
	gate  suiteauthtest.Gate // the suite's Warden check: records each request's Authorization
	mu    sync.Mutex
	calls map[string]int
}

func (f *fakeSuite) count(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[tool]
}

func newFakeSuite(t *testing.T, prefix string) *fakeSuite {
	t.Helper()
	f := &fakeSuite{calls: map[string]int{}}
	s := mcp.NewServer(&mcp.Implementation{Name: prefix + "-suite", Version: "test"}, nil)
	schema := json.RawMessage(`{"type":"object","additionalProperties":true}`)
	add := func(name string, out func(a map[string]any) any) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: schema}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var a map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &a)
			f.mu.Lock()
			f.calls[name]++
			f.mu.Unlock()
			b, _ := json.Marshal(out(a))
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	paid := func(map[string]any) any { return map[string]any{"job_id": "job_1", "status": "queued"} }
	if prefix == "design" {
		add("design_providers", func(map[string]any) any {
			return map[string]any{"version": "0.1.0", "providers": map[string]any{
				"codex-imagegen":  map[string]any{"available": true, "outputs": []string{"raster"}, "transparency": true, "cost_model": "ChatGPT subscription quota, $0 marginal"},
				"retro-diffusion": map[string]any{"available": true, "outputs": []string{"raster"}, "transparency": true, "cost_model": "per image by style: fast $0.03"},
				"recraft":         map[string]any{"available": false, "reason": "RECRAFT_API_TOKEN not set", "outputs": []string{"vector", "raster"}, "cost_model": "$0.08/vector image"},
			}}
		})
		add("design_models", func(map[string]any) any {
			return map[string]any{"count": 1, "models": []map[string]any{{"id": "google/gemini-3.1-flash-image", "outputs": []string{"image"}, "estimate_usd": 0.04, "observed_cost_usd": nil}}, "note": "estimate_usd is what design_generate uses"}
		})
		for _, p := range []string{"design_generate", "design_edit", "design_vectorize", "design_council"} {
			add(p, paid)
		}
	} else {
		add("audio_providers", func(map[string]any) any {
			return map[string]any{"version": "0.1.0",
				"voice": map[string]any{"kokoro": map[string]any{"available": true, "cost": "free, local"}, "elevenlabs": map[string]any{"available": false, "reason": "no key"}, "gemini": map[string]any{"available": true, "cost": "~$0.01 per 1k chars"}},
				"music": map[string]any{"lyria": map[string]any{"available": true, "models": map[string]float64{"lyria-3-clip-preview": 0.04}}, "elevenlabs": map[string]any{"available": true, "note": "3-600 s"}},
				"sfx":   map[string]any{"elevenlabs": map[string]any{"available": true, "note": "0.5-30 s, loopable"}},
				"local": map[string]any{"fx": "pedalboard"}}
		})
		add("audio_voices", func(a map[string]any) any {
			switch a["provider"] {
			case "elevenlabs":
				return map[string]any{"count": 1, "voices": []map[string]any{{"voice_id": "v1", "name": "Bella - Warm", "category": "premade",
					"labels": map[string]string{"gender": "female", "accent": "american", "use_case": "informative_educational"}, "preview_url": "https://example.invalid/p.mp3"}}}
			case "kokoro":
				return map[string]any{"voices": []string{"af_heart", "bm_george"}, "note": "prefix: a=American b=British"}
			case "gemini":
				return map[string]any{"voices": "Kore Puck Charon ... (30 prebuilt); style via the text, e.g. 'Say cheerfully: ...'"}
			default:
				return map[string]any{"voices": "alloy ash ballad; `instructions` sets delivery"}
			}
		})
		for _, p := range []string{"audio_tts", "audio_sfx", "audio_music", "audio_dialogue"} {
			add(p, paid)
		}
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	f.srv = httptest.NewServer(f.gate.Wrap(h))
	t.Cleanup(f.srv.Close)
	return f
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	m             *mod
	h             *moduletest.Host
	design, audio *fakeSuite
	clock         *clock
}

func start(t *testing.T) *rig { t.Helper(); return startAuth(t, nil) }

// startAuth starts the module with auth as its suites' token provider (nil: the process-wide
// one, unconfigured in tests).
func startAuth(t *testing.T, auth *suiteauth.Provider) *rig {
	t.Helper()
	r := &rig{design: newFakeSuite(t, "design"), audio: newFakeSuite(t, "audio"), clock: &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}}
	r.m = New().(*mod)
	r.m.now = r.clock.now
	r.m.auth = auth
	r.h = moduletest.Start(t, r.m)
	for k, v := range map[string]string{"design_url": r.design.srv.URL, "audio_url": r.audio.srv.URL} {
		if err := r.h.Settings.Set(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *rig) paid() int {
	n := 0
	for _, p := range []string{"design_generate", "design_edit", "design_vectorize", "design_council"} {
		n += r.design.count(p)
	}
	for _, p := range []string{"audio_tts", "audio_sfx", "audio_music", "audio_dialogue"} {
		n += r.audio.count(p)
	}
	return n
}

// The client makes only the four free reads; a paid tool's name is refused before anything
// is sent.
func TestClientRefusesAnyToolButTheFreeReads(t *testing.T) {
	r := start(t)
	for _, tool := range []string{"design_generate", "design_edit", "design_vectorize", "design_council", "design_assets_list",
		"audio_tts", "audio_sfx", "audio_music", "audio_dialogue", "video_generate", "tripo_text_to_3d", ""} {
		suite := suiteDesign
		if strings.HasPrefix(tool, "audio_") {
			suite = suiteAudio
		}
		if _, err := r.m.suite(suite).call(context.Background(), tool, map[string]any{"prompt": "x"}); err == nil || !strings.Contains(err.Error(), "not a read") {
			t.Errorf("%s: %v", tool, err)
		}
	}
	if n := r.paid(); n != 0 {
		t.Fatalf("%d paid calls reached a suite", n)
	}
	for tool := range readTools {
		suite := suiteDesign
		if strings.HasPrefix(tool, "audio_") {
			suite = suiteAudio
		}
		if _, err := r.m.suite(suite).call(context.Background(), tool, map[string]any{"provider": "kokoro"}); err != nil {
			t.Errorf("%s: %v", tool, err)
		}
	}
}

// GET /options: the available providers in the page's order with their cost models; the
// unavailable ones are left out and named apart.
func TestOptionsLeaveOutUnavailableProviders(t *testing.T) {
	r := start(t)
	code, body := r.h.Do("GET", "/options", "")
	if code != http.StatusOK {
		t.Fatalf("status %d %s", code, body)
	}
	var o Options
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.Image) != 2 || o.Image[0].ID != "retro-diffusion" || o.Image[1].ID != "codex-imagegen" || !strings.Contains(o.Image[0].CostModel, "$0.03") {
		t.Fatalf("image %+v", o.Image)
	}
	if len(o.ImageOut) != 1 || o.ImageOut[0].ID != "recraft" || o.ImageOut[0].Reason == "" {
		t.Fatalf("left out %+v", o.ImageOut)
	}
	if len(o.Voice) != 2 || o.Voice[0].ID != "kokoro" || o.Voice[1].ID != "gemini" {
		t.Fatalf("voice %+v", o.Voice)
	}
	if len(o.Music) != 2 || o.Music[0].ID != "lyria" || o.Music[0].Models["lyria-3-clip-preview"] != 0.04 || len(o.SFX) != 1 {
		t.Fatalf("music %+v sfx %+v", o.Music, o.SFX)
	}
	if len(o.AudioOut) != 1 || o.AudioOut[0].ID != "elevenlabs" {
		t.Fatalf("audio left out %+v", o.AudioOut)
	}
	if n := r.paid(); n != 0 {
		t.Fatalf("%d paid calls", n)
	}
}

// A suite that is down is reported, not fatal: the other suite's providers still come back.
func TestOptionsWithASuiteDown(t *testing.T) {
	r := start(t)
	if err := r.h.Settings.Set(context.Background(), "audio_url", "http://127.0.0.1:1/audio-suite"); err != nil {
		t.Fatal(err)
	}
	_, body := r.h.Do("GET", "/options", "")
	var o Options
	_ = json.Unmarshal([]byte(body), &o)
	if o.AudioError == "" || !strings.Contains(o.AudioError, "could not be reached") || len(o.Image) != 2 || len(o.Voice) != 0 {
		t.Fatalf("%+v", o)
	}
}

// Reads are kept for the cache's life, per endpoint; then read again.
func TestReadsAreCached(t *testing.T) {
	r := start(t)
	for range 3 {
		r.h.Do("GET", "/options", "")
		r.h.Do("GET", "/models?provider=openrouter", "")
	}
	if r.design.count("design_providers") != 1 || r.design.count("design_models") != 1 || r.audio.count("audio_providers") != 1 {
		t.Fatalf("reads %v %v", r.design.calls, r.audio.calls)
	}
	r.clock.add(cacheTTL + time.Second)
	r.h.Do("GET", "/options", "")
	if r.design.count("design_providers") != 2 {
		t.Fatalf("after the ttl: %v", r.design.calls)
	}
}

func TestModels(t *testing.T) {
	r := start(t)
	code, body := r.h.Do("GET", "/models?provider=openrouter", "")
	if code != http.StatusOK || !strings.Contains(body, `"id":"google/gemini-3.1-flash-image"`) || !strings.Contains(body, `"estimate_usd":0.04`) {
		t.Fatalf("status %d %s", code, body)
	}
	if code, _ := r.h.Do("GET", "/models?provider=openai-api", ""); code != http.StatusBadRequest {
		t.Fatalf("status %d", code)
	}
}

// Voices come back as one list whatever shape audio_voices answers in.
func TestVoicesInEveryShape(t *testing.T) {
	r := start(t)
	want := map[string][]string{
		"elevenlabs": {"v1"},
		"kokoro":     {"af_heart", "bm_george"},
		"gemini":     {"Kore", "Puck", "Charon"},
		"openai":     {"alloy", "ash", "ballad"},
	}
	for p, ids := range want {
		code, body := r.h.Do("GET", "/voices?provider="+p, "")
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", p, code, body)
		}
		var out struct {
			Voices []Voice `json:"voices"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		var got []string
		for _, v := range out.Voices {
			got = append(got, v.ID)
		}
		if strings.Join(got, ",") != strings.Join(ids, ",") {
			t.Errorf("%s: %v, want %v", p, got, ids)
		}
		if p == "elevenlabs" && (out.Voices[0].Detail != "female · american · informative educational" || out.Voices[0].PreviewURL == "") {
			t.Errorf("elevenlabs detail %+v", out.Voices[0])
		}
	}
	if code, _ := r.h.Do("GET", "/voices?provider=tripo", ""); code != http.StatusBadRequest {
		t.Fatalf("status %d", code)
	}
	if n := r.paid(); n != 0 {
		t.Fatalf("%d paid calls", n)
	}
}

// The module's agent profile is embedded and carries what a profile must.
func TestProfileIsEmbedded(t *testing.T) {
	p := New().Manifest().Profile
	if p == nil {
		t.Fatal("no profile")
	}
	b, err := fs.ReadFile(p, "agent.md")
	if err != nil || !strings.HasPrefix(string(b), "---\n") {
		t.Fatalf("agent.md: %v", err)
	}
	skills, _ := fs.Glob(p, "skills/*/SKILL.md")
	if len(skills) < 4 {
		t.Fatalf("skills %v", skills)
	}
}
