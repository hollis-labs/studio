package assets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module/moduletest"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

type rig struct {
	t      *testing.T
	m      *mod
	h      *moduletest.Host
	design *fakeSuite
	audio  *fakeSuite
	home   string // the user's home in the test ($HOME)
}

var testNow = time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC)

// newRig builds the module against two fake suites, with $HOME a temporary directory and
// the suites' homes inside it, without starting it.
func newRig(t *testing.T) *rig {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := &rig{t: t, design: newFakeSuite(t, "design"), audio: newFakeSuite(t, "audio"), home: home}
	r.m = New().(*mod)
	r.m.now = func() time.Time { return testNow }
	return r
}

// start starts it with the background sync off: the tests sync themselves.
func start(t *testing.T) *rig { t.Helper(); return startAuth(t, nil) }

// startAuth is start with auth as the suites' token provider (nil: the process-wide one,
// unconfigured in tests).
func startAuth(t *testing.T, auth *suiteauth.Provider) *rig {
	t.Helper()
	r := newRig(t)
	r.m.background = false
	r.m.auth = auth
	r.h = moduletest.Start(t, r.m)
	r.configure()
	return r
}

func (r *rig) configure() {
	r.setting("design_url", r.design.srv.URL)
	r.setting("audio_url", r.audio.srv.URL)
	r.setting("design_home", "~/design-suite")
	r.setting("audio_home", "~/audio-suite")
}

func (r *rig) setting(k string, v any) {
	r.t.Helper()
	if err := r.h.Settings.Set(context.Background(), k, v); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) sync() []SuiteStatus {
	r.t.Helper()
	return r.m.syncAll(context.Background())
}

// asset writes a file into the suite's home and returns its manifest, as the suite keeps it.
func (r *rig) asset(suite, id, created, format string, fields map[string]any) map[string]any {
	r.t.Helper()
	dir := filepath.Join(r.home, suite+"-suite", "assets", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	file := filepath.Join(dir, "file."+format)
	if err := os.WriteFile(file, []byte("0123456789"+id), 0o600); err != nil {
		r.t.Fatal(err)
	}
	m := map[string]any{"asset_id": id, "created_at": created, "format": format, "file": file, "parents": []string{},
		"prompt": "", "provider": "", "model": "", "tool": "", "params": map[string]any{}, "cost_usd": 0.0, "cost_note": "",
		"job_id": "job_" + id, "sha256": "abc", "bytes": 10 + len(id), "license_note": "", "ai_generated": true, "seed": nil}
	for k, v := range fields {
		m[k] = v
	}
	if suite == "design" {
		r.design.put(m)
	} else {
		r.audio.put(m)
	}
	return m
}

// library is a small library: a generated pixel-art image, an upscale of it, a vector and
// two sounds (one made from the first).
func (r *rig) library() {
	r.asset("design", "ast_brush", "2026-11-30T18:00:29Z", "png", map[string]any{"kind": "raster", "width": 64, "height": 64,
		"mime": "image/png", "provider": "retro-diffusion", "model": "rd_fast", "tool": "design_generate",
		"prompt": "tiny pixel-art paintbrush icon, wooden handle", "cost_usd": 0.03, "cost_note": "style=rd_fast__default balance_cost=0.03",
		"params": map[string]any{"model": "rd_fast__default", "n": 1, "provider": "retro-diffusion", "size": "64x64", "transparent": false}, "seed": 7})
	r.asset("design", "ast_up", "2026-11-30T18:05:00Z", "png", map[string]any{"kind": "raster", "width": 256, "height": 256,
		"mime": "image/png", "provider": "local", "model": "design_edit.upscale", "tool": "design_edit.upscale",
		"prompt": "tiny pixel-art paintbrush icon, wooden handle", "parents": []string{"ast_brush"}, "params": map[string]any{"factor": 4}})
	r.asset("design", "ast_logo", "2026-11-29T10:00:00Z", "svg", map[string]any{"kind": "vector", "mime": "image/svg+xml",
		"provider": "recraft", "model": "recraftv3", "tool": "design_generate", "prompt": "studio logo, flat vector", "cost_usd": 0.08,
		"cost_note": "table estimate"})
	r.asset("audio", "aas_stroke", "2026-11-30T17:52:50Z", "mp3", map[string]any{"kind": "audio", "duration_s": 1.48, "mime": "audio/mpeg",
		"provider": "elevenlabs", "model": "eleven_text_to_sound_v2", "tool": "audio_sfx", "prompt": "soft brush stroke on canvas, short",
		"cost_usd": 0.02, "cost_note": "ElevenLabs credits; $ is an estimate"})
	r.asset("audio", "aas_voice", "2026-11-28T09:00:00Z", "wav", map[string]any{"kind": "audio", "duration_s": 3.2, "mime": "audio/x-wav",
		"provider": "kokoro", "model": "kokoro-82m", "tool": "audio_tts", "prompt": "Welcome to the studio", "parents": []string{"ast_brush", "vas_clip"}})
}

func (r *rig) tool(name, in string) map[string]any {
	r.t.Helper()
	out, err := r.h.Tool(name, in)
	if err != nil {
		r.t.Fatalf("%s %s: %v", name, in, err)
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func ids(rows any) []string {
	var out []string
	for _, x := range rows.([]any) {
		out = append(out, x.(map[string]any)["id"].(string))
	}
	return out
}

func changedEvents(h *moduletest.Host) int {
	n := 0
	for _, e := range h.Bus.Published {
		if e.Topic == "assets.changed" {
			n++
		}
	}
	return n
}

func TestInitialSyncIndexesBothSuites(t *testing.T) {
	r := start(t)
	r.library()
	st := r.sync()
	if st[0].Suite != "design" || st[0].State != "ok" || st[0].Listed != 3 || st[0].Added != 3 || st[0].Read != 3 || st[0].Present != 3 || st[0].Unread != 0 {
		t.Fatalf("design status %+v", st[0])
	}
	if st[1].Suite != "audio" || st[1].State != "ok" || st[1].Added != 2 || st[1].Read != 2 {
		t.Fatalf("audio status %+v", st[1])
	}
	if r.design.count("design_assets_list") != 1 || r.design.totalGets() != 3 || r.audio.totalGets() != 2 {
		t.Fatalf("calls: list %d, gets %d/%d", r.design.count("design_assets_list"), r.design.totalGets(), r.audio.totalGets())
	}
	if changedEvents(r.h) != 1 {
		t.Fatalf("assets.changed published %d times", changedEvents(r.h))
	}
	// The full manifest's fields are in the index.
	a, err := r.m.st.get(context.Background(), "design", "ast_brush")
	if err != nil {
		t.Fatal(err)
	}
	if !a.ManifestRead || a.Tool != "design_generate" || a.CostUSD == nil || *a.CostUSD != 0.03 || a.CostIsEstimate || a.JobID != "job_ast_brush" ||
		a.MIME != "image/png" || a.Bytes == nil || a.Width == nil || *a.Width != 64 || !strings.Contains(string(a.Params), "rd_fast__default") {
		t.Fatalf("indexed %+v", a)
	}
	b, _ := r.m.st.get(context.Background(), "audio", "aas_stroke")
	if b.DurationS == nil || *b.DurationS != 1.48 || !b.CostIsEstimate || b.Tool != "audio_sfx" {
		t.Fatalf("indexed %+v", b)
	}
}

func TestIncrementalSyncReadsOnlyWhatChanged(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	events := changedEvents(r.h)
	// Nothing changed: one listing each, no manifest read again, no event.
	st := r.sync()
	if r.design.totalGets() != 3 || r.audio.totalGets() != 2 || st[0].changes() != 0 || st[1].changes() != 0 {
		t.Fatalf("gets %d/%d, status %+v", r.design.totalGets(), r.audio.totalGets(), st)
	}
	if changedEvents(r.h) != events {
		t.Fatal("an unchanged sync published assets.changed")
	}
	// One prompt changed in the listing and one asset is new: two reads, the rest left alone.
	r.design.edit("ast_logo", func(m map[string]any) { m["prompt"] = "studio logo, flat vector, amber" })
	r.asset("design", "ast_new", "2026-11-30T19:00:00Z", "png", map[string]any{"kind": "raster", "provider": "codex-imagegen", "tool": "design_generate", "prompt": "a new one"})
	st = r.sync()
	if st[0].Added != 1 || st[0].Updated != 1 || st[0].Read != 2 || st[1].changes() != 0 {
		t.Fatalf("status %+v", st)
	}
	if r.design.getsOf("ast_logo") != 2 || r.design.getsOf("ast_new") != 1 || r.design.getsOf("ast_brush") != 1 || r.design.getsOf("ast_up") != 1 {
		t.Fatalf("gets brush %d up %d logo %d new %d", r.design.getsOf("ast_brush"), r.design.getsOf("ast_up"), r.design.getsOf("ast_logo"), r.design.getsOf("ast_new"))
	}
	a, _ := r.m.st.get(context.Background(), "design", "ast_logo")
	if a.Prompt != "studio logo, flat vector, amber" {
		t.Fatalf("prompt %q", a.Prompt)
	}
	if changedEvents(r.h) != events+1 {
		t.Fatal("no assets.changed for the changes")
	}
}

func TestSyncMarksMissingAndBack(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	r.design.remove("ast_logo")
	st := r.sync()
	if st[0].Gone != 1 || st[0].Present != 2 || st[0].Missing != 1 {
		t.Fatalf("status %+v", st[0])
	}
	a, err := r.m.st.get(context.Background(), "design", "ast_logo")
	if err != nil || !a.Missing {
		t.Fatalf("ast_logo %+v %v", a, err)
	}
	if got := ids(r.tool("assets_search", `{"query":"logo"}`)["assets"]); len(got) != 0 {
		t.Fatalf("a missing asset was found: %v", got)
	}
	if got := ids(r.tool("assets_search", `{"query":"logo","include_missing":true}`)["assets"]); len(got) != 1 {
		t.Fatalf("include_missing: %v", got)
	}
	if code, _ := r.h.Do("GET", "/file/design/ast_logo", ""); code != http.StatusNotFound {
		t.Fatalf("a missing asset's file: %d", code)
	}
	// Listed again with the same fields: back, without a read.
	r.asset("design", "ast_logo", "2026-11-29T10:00:00Z", "svg", map[string]any{"kind": "vector", "mime": "image/svg+xml",
		"provider": "recraft", "model": "recraftv3", "tool": "design_generate", "prompt": "studio logo, flat vector", "cost_usd": 0.08,
		"cost_note": "table estimate"})
	st = r.sync()
	if st[0].Returned != 1 || st[0].Missing != 0 || st[0].Read != 0 {
		t.Fatalf("status %+v", st[0])
	}
}

func TestOneSuiteDownLeavesTheOther(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	r.audio.setDown(true)
	r.design.edit("ast_up", func(m map[string]any) { m["prompt"] = "upscaled brush" })
	st := r.sync()
	if st[0].State != "ok" || st[0].Updated != 1 {
		t.Fatalf("design %+v", st[0])
	}
	if st[1].State != "down" || st[1].Error == "" || st[1].LastOK == "" || st[1].Present != 2 || st[1].Gone != 0 {
		t.Fatalf("audio %+v", st[1])
	}
	// What the index had of the audio suite stays, and the search says the suite is behind.
	out := r.tool("assets_search", `{"query":"brush"}`)
	got := ids(out["assets"])
	if len(got) != 3 || !strings.Contains(out["note"].(string), "audio (down)") {
		t.Fatalf("search %v note %v", got, out["note"])
	}
	// A suite that was never reachable: an endpoint nothing listens on.
	r.setting("design_url", "http://127.0.0.1:1/design-suite")
	st = r.sync()
	if st[0].State != "down" || !strings.Contains(st[0].Error, "could not be reached") {
		t.Fatalf("design %+v", st[0])
	}
	code, body := r.h.Do("GET", "/status", "")
	if code != 200 || !strings.Contains(body, `"state":"down"`) {
		t.Fatalf("status route %d %s", code, body)
	}
	// Back up: synced again.
	r.audio.setDown(false)
	if st = r.sync(); st[1].State != "ok" || st[1].Error != "" {
		t.Fatalf("audio %+v", st[1])
	}
}

func TestSearchAndFilters(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	cases := []struct {
		in   string
		want []string
	}{
		{`{"query":"paintbrush"}`, []string{"ast_up", "ast_brush"}},
		{`{"query":"brush stroke"}`, []string{"aas_stroke"}},
		{`{"query":"BRUSH","suite":"audio"}`, []string{"aas_stroke"}},
		{`{"suite":"design","kind":"vector"}`, []string{"ast_logo"}},
		{`{"provider":"kokoro"}`, []string{"aas_voice"}},
		{`{"query":"retro-diffusion"}`, []string{"ast_brush"}},
		{`{"query":"audio_tts"}`, []string{"aas_voice"}},
		{`{"since":"2026-11-30"}`, []string{"ast_up", "ast_brush", "aas_stroke"}},
		{`{"since":"2d"}`, []string{"ast_up", "ast_brush", "aas_stroke", "ast_logo"}},
		{`{"sort":"oldest","limit":2}`, []string{"aas_voice", "ast_logo"}},
		{`{"sort":"cost","limit":3}`, []string{"ast_logo", "ast_brush", "aas_stroke"}},
		{`{"query":"100%"}`, nil},
		{`{"query":"pixel_art"}`, nil}, // _ is a letter, not a wildcard
	}
	for _, c := range cases {
		got := ids(r.tool("assets_search", c.in)["assets"])
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v, want %v", c.in, got, c.want)
		}
	}
	out := r.tool("assets_search", `{"query":"paintbrush","limit":1}`)
	if out["total"].(float64) != 2 || out["count"].(float64) != 1 {
		t.Fatalf("total/count %v", out)
	}
	row := out["assets"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "suite", "kind", "prompt", "provider", "model", "cost_usd", "created"} {
		if _, ok := row[k]; !ok {
			t.Errorf("row lacks %s: %v", k, row)
		}
	}
	for _, bad := range []string{`{"suite":"video"}`, `{"sort":"size"}`, `{"since":"last week"}`} {
		if _, err := r.h.Tool("assets_search", bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
	// The route the page reads: rows, total, facets and the suites' status.
	code, body := r.h.Do("GET", "/search?q=brush&suite=design&sort=newest", "")
	var page struct {
		Total     int
		Assets    []Asset
		Providers []Facet
		Kinds     []Facet
		Suites    []SuiteStatus
	}
	if code != 200 || json.Unmarshal([]byte(body), &page) != nil || page.Total != 2 || len(page.Assets) != 2 || len(page.Providers) == 0 || len(page.Kinds) == 0 || len(page.Suites) != 2 {
		t.Fatalf("route %d %s", code, body)
	}
	if code, _ := r.h.Do("GET", "/search?suite=nope", ""); code != http.StatusBadRequest {
		t.Fatalf("bad suite: %d", code)
	}
}

func TestLineageParentsAndChildren(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	d := r.tool("assets_get", `{"id":"ast_brush"}`)
	lin := d["lineage"].(map[string]any)
	if got := ids(lin["children"]); strings.Join(got, ",") != "ast_up,aas_voice" {
		t.Fatalf("children %v", got)
	}
	if len(lin["parents"].([]any)) != 0 {
		t.Fatalf("parents %v", lin["parents"])
	}
	d = r.tool("assets_get", `{"id":"aas_voice"}`)
	parents := d["lineage"].(map[string]any)["parents"].([]any)
	p0, p1 := parents[0].(map[string]any), parents[1].(map[string]any)
	if p0["id"] != "ast_brush" || p0["indexed"] != true || p0["suite"] != "design" || p1["id"] != "vas_clip" || p1["indexed"] != false || p1["suite"] != "video" {
		t.Fatalf("parents %v", parents)
	}
	if _, err := r.h.Tool("assets_get", `{"id":"ast_nope"}`); err == nil || !strings.Contains(err.Error(), "no asset") {
		t.Fatalf("unknown id: %v", err)
	}
	if code, _ := r.h.Do("GET", "/asset/design/ast_nope", ""); code != http.StatusNotFound {
		t.Fatalf("unknown id route: %d", code)
	}
}

func TestFileRoute(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	srv := httptest.NewServer(r.h)
	defer srv.Close()
	get := func(p string, hdr map[string]string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+"/api/m/assets"+p, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	res := get("/file/design/ast_brush", nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("Accept-Ranges") != "bytes" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("png: %d %v", res.StatusCode, res.Header)
	}
	res = get("/file/audio/aas_stroke", map[string]string{"Range": "bytes=2-5"})
	if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Type") != "audio/mpeg" ||
		res.Header.Get("Content-Range") != "bytes 2-5/20" || res.ContentLength != 4 {
		t.Fatalf("range: %d %v", res.StatusCode, res.Header)
	}
	if res = get("/file/design/ast_logo", nil); !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("svg CSP: %v", res.Header)
	}
	// Unknown id, unknown suite, the id in the other suite, a path in the request: 404.
	for _, p := range []string{"/file/design/ast_nope", "/file/video/ast_brush", "/file/audio/ast_brush",
		"/file/design/..%2F..%2Fetc%2Fpasswd", "/file/design/ast_brush%2F..%2F..%2F..%2Fetc%2Fpasswd"} {
		if res := get(p, nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	// A manifest whose file climbs out of the home, or names a file elsewhere, or links out.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	dhome := filepath.Join(r.home, "design-suite")
	link := filepath.Join(dhome, "assets", "ast_link", "file.png")
	_ = os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	// A sibling directory whose name starts with the home's ("design-suite-evil").
	sibling := filepath.Join(r.home, "design-suite-evil", "file.png")
	_ = os.MkdirAll(filepath.Dir(sibling), 0o755)
	_ = os.WriteFile(sibling, []byte("evil"), 0o600)
	for id, file := range map[string]string{
		"ast_climb":   filepath.Join(dhome, "assets", "..", "..", "..", filepath.Base(filepath.Dir(outside)), "secret.txt"),
		"ast_abs":     outside,
		"ast_link":    link,
		"ast_sibling": sibling,
		"ast_rel":     "assets/ast_brush/file.png",
		"ast_dir":     filepath.Join(dhome, "assets"),
	} {
		r.design.put(map[string]any{"asset_id": id, "created_at": "2026-11-30T19:30:00Z", "kind": "raster", "format": "png", "file": file, "mime": "image/png", "parents": []string{}})
	}
	r.sync()
	for _, id := range []string{"ast_climb", "ast_abs", "ast_link", "ast_sibling", "ast_rel", "ast_dir"} {
		if res := get("/file/design/"+id, nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", id, res.StatusCode)
		}
	}
	// Positive control for the symlink check: a home that is itself a link still serves
	// what is really inside it.
	alias := filepath.Join(r.home, "design-link")
	if err := os.Symlink(dhome, alias); err != nil {
		t.Fatal(err)
	}
	r.setting("design_home", alias)
	if res := get("/file/design/ast_brush", nil); res.StatusCode != 200 {
		t.Fatalf("home through a link: %d", res.StatusCode)
	}
	// The home moved elsewhere: nothing of the old one is served.
	r.setting("design_home", filepath.Join(r.home, "audio-suite"))
	if res := get("/file/design/ast_brush", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("outside the configured home: %d", res.StatusCode)
	}
}

func TestAssetsOpenRunsViewerOpen(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	var got []map[string]any
	r.h.OnCommand("viewer.open", func(_ context.Context, args map[string]any) (any, error) {
		got = append(got, args)
		return map[string]any{"id": "w1"}, nil
	})
	out := r.tool("assets_open", `{"id":"aas_stroke"}`)
	if len(got) != 1 || got[0]["place"] != "home" || got[0]["path"] != "audio-suite/assets/aas_stroke/file.mp3" || out["path"] != "audio-suite/assets/aas_stroke/file.mp3" {
		t.Fatalf("viewer.open args %v, out %v", got, out)
	}
	// The page's route does the same.
	if code, body := r.h.Do("POST", "/open/design/ast_brush", ""); code != 200 || got[1]["path"] != "design-suite/assets/ast_brush/file.png" {
		t.Fatalf("route %d %s, args %v", code, body, got)
	}
	// A suite home outside the user's home: a clear error, and the Viewer is not asked.
	other := t.TempDir()
	_ = os.MkdirAll(filepath.Join(other, "assets", "ast_far"), 0o755)
	far := filepath.Join(other, "assets", "ast_far", "file.png")
	_ = os.WriteFile(far, []byte("x"), 0o600)
	r.design.put(map[string]any{"asset_id": "ast_far", "created_at": "2026-11-30T19:40:00Z", "kind": "raster", "format": "png", "file": far, "parents": []string{}})
	r.setting("design_home", other)
	r.sync()
	_, err := r.h.Tool("assets_open", `{"id":"ast_far"}`)
	if err == nil || !strings.Contains(err.Error(), "outside your home directory") || len(got) != 2 {
		t.Fatalf("err %v, calls %d", err, len(got))
	}
	if _, err := r.h.Tool("assets_open", `{"id":"ast_nope"}`); err == nil {
		t.Fatal("an unknown id opened")
	}
}

func TestVariationGoesThroughMediaWithTheSourceRequest(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	d, err := r.m.detail(context.Background(), "design", "ast_brush")
	if err != nil {
		t.Fatal(err)
	}
	v := d.Variation
	if v == nil || v.Tool != "media_image_generate" {
		t.Fatalf("variation %+v (%s)", v, d.VariationNote)
	}
	in := v.Input
	if in["prompt"] != "tiny pixel-art paintbrush icon, wooden handle" || in["provider"] != "retro-diffusion" || in["model"] != "rd_fast__default" ||
		in["size"] != "64x64" || in["n"] != 1 || in["transparent"] != false {
		t.Fatalf("input %v", in)
	}
	if _, ok := in["seed"]; ok {
		t.Fatal("a variation reused the seed")
	}
	if !d.FileAvailable || d.FileURL != "/api/m/assets/file/design/ast_brush" {
		t.Fatalf("file %v %s", d.FileAvailable, d.FileURL)
	}
	for _, c := range []struct{ suite, id, note string }{
		{"design", "ast_up", "design_edit.upscale"},
		{"design", "ast_logo", "raster"},
		{"audio", "aas_stroke", "raster"},
	} {
		d, _ := r.m.detail(context.Background(), c.suite, c.id)
		if d.Variation != nil || !strings.Contains(d.VariationNote, c.note) {
			t.Errorf("%s: %+v %q", c.id, d.Variation, d.VariationNote)
		}
	}
}

// The module syncs on Start in the background and again every sync_minutes.
func TestBackgroundSyncAtStartAndOnTheInterval(t *testing.T) {
	r := newRig(t)
	r.m.minute = 20 * time.Millisecond
	r.h = moduletest.New(t, r.m)
	r.configure()
	r.setting("sync_minutes", 1)
	r.library()
	if err := r.m.Start(context.Background(), r.h); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.m.Stop(context.Background()) })
	deadline := time.Now().Add(10 * time.Second)
	settled := func() bool {
		st := r.m.statuses()
		return r.design.count("design_assets_list") >= 3 && r.audio.count("audio_assets_list") >= 3 &&
			st[0].State == "ok" && st[1].State == "ok" && st[0].Present == 3 && st[1].Present == 2
	}
	for !settled() {
		if time.Now().After(deadline) {
			t.Fatalf("lists: design %d, audio %d; status %+v", r.design.count("design_assets_list"), r.audio.count("audio_assets_list"), r.m.statuses())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if r.design.totalGets() != 3 {
		t.Fatalf("manifests read %d times, want once each", r.design.totalGets())
	}
}

func TestManifestAndSettings(t *testing.T) {
	r := start(t)
	man := r.h.Manifest()
	if man.ID != "assets" || len(man.Views) != 1 || man.Views[0].Render.Entry != "assets/library" || !man.Views[0].Menu {
		t.Fatalf("manifest %+v", man)
	}
	levels := map[string]string{}
	for _, tl := range man.Tools {
		levels[tl.Name] = string(tl.Level)
	}
	if levels["assets_search"] != "read" || levels["assets_get"] != "read" || levels["assets_open"] != "act" || len(levels) != 3 {
		t.Fatalf("tools %v", levels)
	}
	for _, s := range man.Settings {
		if !s.Owner {
			t.Errorf("%s is not owner-only", s.Key)
		}
	}
	// moduletest's Set does not validate; the core does, with each setting's Validate.
	valid := map[string]func(any) error{}
	for _, s := range man.Settings {
		valid[s.Key] = s.Validate
	}
	for _, c := range []struct {
		k  string
		v  any
		ok bool
	}{{"design_url", "ftp://x", false}, {"design_url", "http://127.0.0.1:8110/design-suite", true}, {"design_home", "relative/path", false},
		{"design_home", "~/design-suite", true}, {"sync_minutes", -1, false}, {"sync_minutes", 10, true}, {"sync_minutes", 0, true}} {
		if err := valid[c.k](c.v); (err == nil) != c.ok {
			t.Errorf("%s=%v: %v", c.k, c.v, err)
		}
	}
	// The client refuses any suite tool but the reads, whatever asks.
	if _, err := r.m.suite("design").call(context.Background(), "design_generate", nil, time.Second); err == nil || r.design.count("design_generate") != 0 {
		t.Fatalf("a non-read call went out: %v", err)
	}
}

// An asset just made is fetched from its suite on demand (?fetch=1), without a full sync.
func TestFetchOneNotYetIndexed(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	r.asset("design", "ast_new", "2026-11-30T22:54:24Z", "png", map[string]any{"kind": "raster", "width": 128, "height": 128,
		"mime": "image/png", "provider": "retro-diffusion", "model": "rd_fast", "tool": "design_generate", "prompt": "music note", "cost_usd": 0.03})
	if code, _ := r.h.Do("GET", "/asset/design/ast_new", ""); code != http.StatusNotFound {
		t.Fatalf("without fetch: %d", code)
	}
	lists := r.design.count("design_assets_list")
	code, body := r.h.Do("GET", "/asset/design/ast_new?fetch=1", "")
	if code != http.StatusOK || !strings.Contains(body, `"prompt":"music note"`) || !strings.Contains(body, `"cost_usd":0.03`) {
		t.Fatalf("fetch: %d %s", code, body)
	}
	if got := r.design.count("design_assets_list"); got != lists {
		t.Fatalf("a full listing ran (%d → %d)", lists, got)
	}
	// It is in the index now; the next sync settles it without fuss.
	if code, _ := r.h.Do("GET", "/asset/design/ast_new", ""); code != http.StatusOK {
		t.Fatalf("after fetch: %d", code)
	}
	r.sync()
	// An id of another suite, or one the suite does not have, stays not found.
	for _, p := range []string{"/asset/design/aas_stroke?fetch=1", "/asset/design/ast_none?fetch=1", "/asset/video/vas_x?fetch=1"} {
		if code, _ := r.h.Do("GET", p, ""); code != http.StatusNotFound {
			t.Errorf("%s: %d", p, code)
		}
	}
}

// ids keeps only the listed assets (a project's, which the page reads from projects); an
// empty list matches nothing.
func TestSearchByIDs(t *testing.T) {
	r := start(t)
	r.library()
	r.sync()
	code, body := r.h.Do("GET", "/search?ids=design/ast_brush,audio/aas_stroke,design/ast_none", "")
	if code != http.StatusOK || !strings.Contains(body, `"total":2`) || !strings.Contains(body, "ast_brush") || !strings.Contains(body, "aas_stroke") {
		t.Fatalf("ids: %d %s", code, body)
	}
	if code, body := r.h.Do("GET", "/search?ids=", ""); code != http.StatusOK || !strings.Contains(body, `"total":0`) {
		t.Fatalf("empty ids: %d %s", code, body)
	}
	// With other filters, both apply.
	if code, body := r.h.Do("GET", "/search?ids=design/ast_brush,audio/aas_stroke&suite=audio", ""); code != http.StatusOK || !strings.Contains(body, `"total":1`) {
		t.Fatalf("ids and suite: %d %s", code, body)
	}
}
