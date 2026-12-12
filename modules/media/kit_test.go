package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hollis-labs/surface/module"
)

// glitchKit is a Kit as the design suite keeps it: image defaults for pixel art, two
// identities, two style variants, a framing guide and a voice cast.
func glitchKit() map[string]any {
	return map[string]any{
		"schema": 1, "slug": "glitch-kit", "version": 3, "title": "Glitch / Channel 404", "archived": false,
		"rules":          "Never show logos.",
		"image_defaults": map[string]any{"provider": "retro-diffusion", "model": "rd_fast__default", "size": "128x128"},
		"identities":     []any{map[string]any{"id": "pixel", "kind": "mascot", "block": "A small pixel ghost."}, map[string]any{"id": "studio", "kind": "location", "block": "A TV studio."}},
		"style":          map[string]any{"line": "CRT glow", "default_variant": "crt", "variants": []any{map[string]any{"id": "crt", "block": "scanlines"}, map[string]any{"id": "clean", "block": "flat"}}},
		"framing_guides": []any{map[string]any{"id": "square", "asset_id": "ast_0123456789", "aspect": "1:1"}},
		"voice_cast": []any{map[string]any{"id": "host", "provider": "elevenlabs", "voice": "v_host", "model": "eleven_v3",
			"settings": map[string]any{"stability": 0.4}}},
	}
}

var kitted = projectInfo{Slug: "glitch", Name: "Glitch / Channel 404", Tags: []string{"glitch"}, Kit: "glitch-kit"}

func startKitted(t *testing.T) *rig {
	t.Helper()
	r := start(t)
	r.design.set(func(f *fakeSuite) {
		other := glitchKit()
		other["slug"], other["version"], other["image_defaults"] = "other-kit", 1, map[string]any{"provider": "openai-api", "quality": "high", "size": "1024x1536"}
		f.kits = map[string]map[string]any{"glitch-kit": glitchKit(), "other-kit": other}
	})
	r.withProjects(&kitted, game)
	return r
}

// A project's Kit goes to design_generate pinned (slug@n) with the identity and variant named,
// and its image_defaults fill the provider, model and size the call left out: the estimate and
// the ledger price that provider, not Studio's default.
func TestImageGenerateUsesTheProjectsKit(t *testing.T) {
	r := startKitted(t)
	res, err := r.call("media_image_generate", `{"prompt":"the ghost waves","identity":"pixel","variant":"crt"}`)
	if err != nil {
		t.Fatal(err)
	}
	a := r.design.argsOf("design_generate", 0)
	if a["kit"] != "glitch-kit@3" || a["identity"] != "pixel" || a["variant"] != "crt" {
		t.Fatalf("kit not passed through: %v", a)
	}
	if a["provider"] != "retro-diffusion" || a["model"] != "rd_fast__default" || a["size"] != "128x128" {
		t.Fatalf("image_defaults not filled: %v", a)
	}
	if _, ok := a["framing"]; ok {
		t.Fatalf("framing not named, so not sent: %v", a)
	}
	// (The row's provider and model are the asset manifest's once settled; the summary keeps the plan's.)
	row := r.rows()[0]
	if !strings.Contains(row.Summary, "(retro-diffusion, 128x128 x1) · kit glitch-kit@3") || row.Kit != "glitch-kit@3" {
		t.Fatalf("ledger: %+v", row)
	}
	if res.Kit != "glitch-kit@3" || res.EstimateUSD != 0.03 || !strings.Contains(res.EstimateBasis, "Retro Diffusion") {
		t.Fatalf("result: %+v", res)
	}
	if n := r.design.count("design_kit_get"); n != 1 {
		t.Fatalf("the Kit is resolved once per call, got %d reads", n)
	}

	// The free estimate prices the same thing, from the same Kit.
	code, q, out := r.quote(`{"tool":"media_image_generate","input":{"prompt":"x"}}`)
	if code != http.StatusOK || q.Provider != "retro-diffusion" || q.EstimateUSD != 0.03 || q.Kit != "glitch-kit@3" {
		t.Fatalf("estimate %d %s", code, out)
	}

	// Explicit arguments beat the Kit's defaults, as in the suite.
	res, err = r.call("media_image_generate", `{"prompt":"x","provider":"openai-api","model":"","quality":"low","size":"1024x1024"}`)
	if err != nil {
		t.Fatal(err)
	}
	a = r.design.argsOf("design_generate", 1)
	if a["provider"] != "openai-api" || a["size"] != "1024x1024" || a["kit"] != "glitch-kit@3" {
		t.Fatalf("explicit args: %v", a)
	}
	if res.EstimateUSD != 0.011 || !strings.Contains(res.EstimateBasis, "OpenAI") {
		t.Fatalf("explicit provider priced: %+v", res)
	}
}

func TestExplicitKitBeatsTheProjectsAndNoneOptsOut(t *testing.T) {
	r := startKitted(t)
	res, err := r.call("media_image_generate", `{"prompt":"x","kit":"other-kit"}`)
	if err != nil {
		t.Fatal(err)
	}
	a := r.design.argsOf("design_generate", 0)
	if a["kit"] != "other-kit@1" || a["provider"] != "openai-api" || a["quality"] != "high" || a["size"] != "1024x1536" {
		t.Fatalf("explicit kit: %v", a)
	}
	if res.EstimateUSD != 0.25 || r.rows()[0].Kit != "other-kit@1" {
		t.Fatalf("the other Kit's defaults priced: %+v", res)
	}
	res, err = r.call("media_image_generate", `{"prompt":"x","kit":"none"}`)
	if err != nil {
		t.Fatal(err)
	}
	a = r.design.argsOf("design_generate", 1)
	if _, ok := a["kit"]; ok || a["provider"] != nil {
		t.Fatalf("kit none: %v", a)
	}
	if row := r.rows()[0]; !strings.Contains(row.Summary, "codex-imagegen") || row.Kit != "" || res.Kit != "" || res.EstimateUSD != 0 {
		t.Fatalf("no Kit: Studio's default provider: %+v", row)
	}
	// A project without a Kit sends none.
	if _, err := r.call("media_image_generate", `{"prompt":"x","project":"game-dev-assets"}`); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.design.argsOf("design_generate", 2)["kit"]; ok {
		t.Fatal("a project without a Kit sent one")
	}
}

// media_voice with a Kit and a character: the cast entry's provider, voice, model and
// settings fill the call (so the estimate is ElevenLabs', not Kokoro's free one).
func TestVoiceUsesTheKitsCast(t *testing.T) {
	r := startKitted(t)
	res, err := r.call("media_voice", `{"text":"Welcome back to Channel 404","character":"host"}`)
	if err != nil {
		t.Fatal(err)
	}
	a := r.audio.argsOf("audio_tts", 0)
	if a["kit"] != "glitch-kit@3" || a["character"] != "host" || a["provider"] != "elevenlabs" || a["voice"] != "v_host" ||
		a["model"] != "eleven_v3" || a["stability"] != 0.4 {
		t.Fatalf("audio_tts args: %v", a)
	}
	if row := r.rows()[0]; !strings.Contains(row.Summary, "(elevenlabs, v_host") || !strings.Contains(res.EstimateBasis, "ElevenLabs") || res.EstimateUSD <= 0 ||
		row.Kit != "glitch-kit@3" || res.Kit != "glitch-kit@3" {
		t.Fatalf("ledger %+v result %+v", row, res)
	}
	// The Kit is read from the design suite; only audio_tts goes to the audio suite.
	if r.audio.count("design_kit_get") != 0 || r.design.count("design_kit_get") != 1 {
		t.Fatal("the Kit is read from the design suite")
	}
	// Without a character the Kit still goes, and Studio's defaults stand.
	if _, err := r.call("media_voice", `{"text":"hi"}`); err != nil {
		t.Fatal(err)
	}
	if a := r.audio.argsOf("audio_tts", 1); a["kit"] != "glitch-kit@3" || a["provider"] != nil {
		t.Fatalf("no character: %v", a)
	}
}

// audio_sfx, audio_music and design_vectorize take no kit: it is never sent to them, and
// the Kit is not even read for them.
func TestToolsWithoutKitNeverSendIt(t *testing.T) {
	r := startKitted(t)
	for _, c := range [][2]string{
		{"media_sfx", `{"prompt":"glitch burst"}`},
		{"media_sfx", `{"prompt":"glitch burst","kit":"glitch-kit"}`},
		{"media_music", `{"prompt":"calm loop","provider":"lyria"}`},
		{"media_vectorize", `{"asset_id":"ast_1"}`},
	} {
		if _, err := r.call(c[0], c[1]); err != nil {
			t.Fatalf("%s: %v", c[0], err)
		}
	}
	for _, tool := range []string{"audio_sfx", "audio_music"} {
		for i := 0; r.audio.argsOf(tool, i) != nil; i++ {
			if _, ok := r.audio.argsOf(tool, i)["kit"]; ok {
				t.Fatalf("%s was sent a kit: %v", tool, r.audio.argsOf(tool, i))
			}
		}
	}
	if _, ok := r.design.argsOf("design_vectorize", 0)["kit"]; ok {
		t.Fatal("design_vectorize was sent a kit")
	}
	if n := r.design.count("design_kit_get"); n != 0 {
		t.Fatalf("the Kit was read %d times for tools that take none", n)
	}
	for _, row := range r.rows() {
		if row.Kit != "" {
			t.Fatalf("a row without a Kit recorded one: %+v", row)
		}
	}
}

func TestImageEditTakesTheKitForOpEditOnly(t *testing.T) {
	r := startKitted(t)
	if _, err := r.call("media_image_edit", `{"asset_id":"ast_1","op":"edit","prompt":"make it gold","identity":"pixel"}`); err != nil {
		t.Fatal(err)
	}
	a := r.design.argsOf("design_edit", 0)
	if a["kit"] != "glitch-kit@3" || a["identity"] != "pixel" || a["provider"] != "retro-diffusion" || a["size"] != nil {
		t.Fatalf("op edit: %v", a)
	}
	// A local op with the project's Kit: no kit sent.
	if _, err := r.call("media_image_edit", `{"asset_id":"ast_1","op":"upscale"}`); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.design.argsOf("design_edit", 1)["kit"]; ok {
		t.Fatal("upscale was sent a kit")
	}
	// Naming a Kit for a local op is refused (the suite would raise).
	if _, err := r.call("media_image_edit", `{"asset_id":"ast_1","op":"remove_bg","kit":"glitch-kit"}`); err == nil || !strings.Contains(err.Error(), "op edit only") {
		t.Fatalf("err %v", err)
	}
	if r.design.count("design_edit") != 2 {
		t.Fatal("the refused local op reached the suite")
	}
}

// A Kit that cannot be read, or an id it does not have, refuses the call before anything is
// estimated against the day or sent: the Kit is never silently dropped.
func TestKitProblemsRefuseBeforeSpending(t *testing.T) {
	r := startKitted(t)
	cases := []struct{ tool, in, want string }{
		{"media_image_generate", `{"prompt":"x","kit":"nope"}`, `Kit "nope" could not be read`},
		{"media_image_generate", `{"prompt":"x","kit":"glitch-kit@9"}`, "could not be read"},
		{"media_image_generate", `{"prompt":"x","identity":"nobody"}`, `no identity "nobody"`},
		{"media_image_generate", `{"prompt":"x","variant":"neon"}`, `no style variant "neon"`},
		{"media_image_generate", `{"prompt":"x","framing":"tall"}`, `no framing guide "tall"`},
		{"media_voice", `{"text":"x","character":"nobody"}`, `no voice_cast entry "nobody"`},
		{"media_image_generate", `{"prompt":"x","project":"game-dev-assets","identity":"pixel"}`, "identity needs a Kit"},
		{"media_voice", `{"text":"x","kit":"none","character":"host"}`, "character needs a Kit"},
		{"media_image_generate", `{"prompt":"x","kit":"Bad Slug!"}`, "is not a Kit"},
	}
	for _, c := range cases {
		_, err := r.call(c.tool, c.in)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: err %v, want %q", c.tool, c.in, err, c.want)
		}
	}
	if r.paidCalls() != 0 || len(r.rows()) != 0 {
		t.Fatalf("a refused call reached the suite (%d) or the ledger (%d)", r.paidCalls(), len(r.rows()))
	}
	// The design suite away: the project's Kit cannot be read, so its calls are refused.
	r.setting("design_url", "http://127.0.0.1:1/design-suite")
	if _, err := r.call("media_image_generate", `{"prompt":"x"}`); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("suite away: %v", err)
	}
	code, _, out := r.quote(`{"tool":"media_image_generate","input":{"prompt":"x"}}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(out, "could not be read") {
		t.Fatalf("estimate with the Kit unreadable: %d %s", code, out)
	}
	if len(r.rows()) != 0 {
		t.Fatal("recorded")
	}
}

func TestKitCommandsAndRoute(t *testing.T) {
	r := startKitted(t)
	out, err := r.h.RunCommand(context.Background(), "media.kits", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), `"glitch-kit"`) || strings.Contains(string(b), "home") {
		t.Fatalf("media.kits: %s", b)
	}
	out, err = r.h.RunCommand(context.Background(), "media.kit_get", map[string]any{"slug": "glitch-kit"})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := out.(KitSummary)
	if !ok || s.Ref != "glitch-kit@3" || s.Version != 3 || s.Title != "Glitch / Channel 404" || len(s.Identities) != 2 ||
		strings.Join(s.Variants, ",") != "crt,clean" || s.VoiceCast[0].ID != "host" || s.ImageDefaults["provider"] != "retro-diffusion" {
		t.Fatalf("media.kit_get: %+v", out)
	}
	b, _ = json.Marshal(s)
	if strings.Contains(string(b), "Never show logos") || strings.Contains(string(b), "pixel ghost") {
		t.Fatalf("the summary carries the Kit's text: %s", b)
	}
	code, body := r.h.Do("GET", "/kit?slug=glitch-kit", "")
	if code != http.StatusOK || !strings.Contains(body, `"ref":"glitch-kit@3"`) {
		t.Fatalf("GET /kit %d %s", code, body)
	}
	if code, body := r.h.Do("GET", "/kit?slug=nope", ""); code != http.StatusUnprocessableEntity {
		t.Fatalf("GET /kit unknown %d %s", code, body)
	}
}

// ---- the owner's pick ------------------------------------------------------------------------

// madeCall puts a finished design call in the ledger, as a call with n=3 under the project leaves it.
func (r *rig) madeCall(project, kit string, assets ...string) Call {
	r.t.Helper()
	c, err := r.m.st.insert(context.Background(), Call{Day: "2026-11-30", Suite: suiteDesign, Tool: "design_generate", Provider: "retro-diffusion",
		Status: StatusDone, AssetIDs: assets, JobID: "job_42", Project: project, Kit: kit}, r.clock.now())
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// pick posts to POST /kit_pick as the given user (nil: no one signed in).
func (r *rig) pick(user *module.User, body string) (int, string) {
	r.t.Helper()
	req := httptest.NewRequest("POST", "/api/m/media/kit_pick", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != nil {
		req = req.WithContext(module.WithUser(req.Context(), *user))
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

var owner = &module.User{ID: "usr_1", Kind: "user", Username: "dev", DisplayName: "Dev Owner", Role: "owner", Scopes: []string{"studio.use"}}

func TestOwnerPickIsOneDesignKitPick(t *testing.T) {
	r := startKitted(t)
	c := r.madeCall("glitch", "glitch-kit@3", "ast_a", "ast_b", "ast_c")
	code, body := r.pick(owner, `{"call_id":"`+c.ID+`","shown":["ast_b","ast_a","ast_c"],"picked":["ast_a"],"reason":"the cleanest silhouette","blind":false,"identity":"pixel","variant":"crt"}`)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if n := r.design.count("design_kit_pick"); n != 1 {
		t.Fatalf("design_kit_pick calls: %d", n)
	}
	a := r.design.argsOf("design_kit_pick", 0)
	b, _ := json.Marshal(a)
	want := `{"blind":false,"by":"dev","context":{"identity":"pixel","job_id":"job_42","variant":"crt"},"kit":"glitch-kit@3","picked":["ast_a"],` +
		`"reason":"the cleanest silhouette","shown":["ast_b","ast_a","ast_c"],"source_ref":"studio.media.call:` + c.ID + `"}`
	if string(b) != want {
		t.Fatalf("design_kit_pick args\n got %s\nwant %s", b, want)
	}
	if !strings.Contains(body, `"recorded":true`) || !strings.Contains(body, `"by":"dev"`) {
		t.Fatalf("answer %s", body)
	}
	// Nothing of the pick goes to the ledger or the spend: it is free.
	if len(r.rows()) != 1 || r.paidCalls() != 0 {
		t.Fatal("a pick wrote to the ledger or made a paid call")
	}
}

func TestPickRefusals(t *testing.T) {
	r := startKitted(t)
	withKit := r.madeCall("glitch", "glitch-kit@3", "ast_a", "ast_b")
	noKit := r.madeCall("game-dev-assets", "", "ast_c", "ast_d")
	noProject := r.madeCall("", "", "ast_e", "ast_f")
	one := r.madeCall("glitch", "glitch-kit@3", "ast_g")
	service := &module.User{ID: "key_1", Kind: "service", Scopes: []string{"studio.use"}}
	pick := func(id, rest string) string { return `{"call_id":"` + id + `",` + rest + `}` }
	ok := `"picked":["ast_a"],"reason":"crisper"`
	cases := []struct {
		user *module.User
		body string
		code int
		want string
	}{
		{nil, pick(withKit.ID, ok), http.StatusForbidden, "signed-in person"},
		{service, pick(withKit.ID, ok), http.StatusForbidden, "API key"},
		{owner, pick(noKit.ID, `"picked":["ast_c"],"reason":"x"`), http.StatusUnprocessableEntity, "has no Kit"},
		{owner, pick(noProject.ID, `"picked":["ast_e"],"reason":"x"`), http.StatusUnprocessableEntity, "no project"},
		{owner, pick(withKit.ID, `"picked":["ast_a"],"reason":"  "`), http.StatusBadRequest, "needs a reason"},
		{owner, pick(withKit.ID, `"picked":["ast_z"],"reason":"x"`), http.StatusBadRequest, "subset of shown"},
		{owner, pick(withKit.ID, `"picked":[],"reason":"x"`), http.StatusBadRequest, "picked"},
		{owner, pick(withKit.ID, `"shown":["ast_a","ast_x"],"picked":["ast_a"],"reason":"x"`), http.StatusBadRequest, "not one of the images"},
		{owner, pick(one.ID, `"picked":["ast_g"],"reason":"x"`), http.StatusUnprocessableEntity, "two or more"},
		{owner, pick("mc_nope", ok), http.StatusNotFound, "no media call"},
	}
	for _, c := range cases {
		code, body := r.pick(c.user, c.body)
		if code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want %d %q", c.body, code, body, c.code, c.want)
		}
	}
	// A delegate (the agent acting through a route) is refused too.
	req := httptest.NewRequest("POST", "/api/m/media/kit_pick", strings.NewReader(pick(withKit.ID, ok)))
	req = req.WithContext(module.WithActor(module.WithUser(req.Context(), *owner), module.ActorAgent))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delegate: %d %s", rec.Code, rec.Body.String())
	}
	if n := r.design.count("design_kit_pick"); n != 0 {
		t.Fatalf("a refused pick reached the suite %d times", n)
	}
}

// A pick is the person's: no tool and no command can make one, and POST /run (which runs this
// module's tools for the pages) has none to run.
func TestPickIsNotReachableAsAnAgentTool(t *testing.T) {
	r := startKitted(t)
	man := r.m.Manifest()
	for _, tl := range man.Tools {
		if strings.Contains(tl.Name, "pick") || strings.Contains(string(tl.Input), "picked") {
			t.Fatalf("tool %s can pick", tl.Name)
		}
	}
	for _, c := range man.Commands {
		if strings.Contains(c.ID, "pick") {
			t.Fatalf("command %s can pick", c.ID)
		}
	}
	for _, name := range []string{"media_kit_pick", "design_kit_pick", "kit_pick"} {
		for _, tl := range man.Tools {
			if tl.Name == name {
				t.Fatalf("%s is a tool", name)
			}
		}
		if code, _ := r.h.Do("POST", "/run", `{"tool":"`+name+`","input":{}}`); code != http.StatusBadRequest {
			t.Fatalf("POST /run %s: %d", name, code)
		}
	}
	// And no tool's run reaches design_kit_pick: every generation tool with a Kit, once.
	for _, c := range [][2]string{{"media_image_generate", `{"prompt":"x"}`}, {"media_voice", `{"text":"x","character":"host"}`}} {
		if _, err := r.call(c[0], c[1]); err != nil {
			t.Fatal(err)
		}
	}
	if r.design.count("design_kit_pick") != 0 || r.design.count("design_kit_put") != 0 {
		t.Fatal("a tool reached design_kit_pick or design_kit_put")
	}
}
