package bench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

// fakeRegistry answers the module's HTTP client in place of the network: it records every URL
// asked for and serves what the test put in files (by URL), 404 otherwise.
type fakeRegistry struct {
	mu    sync.Mutex
	asked []string
	files map[string]string
	down  bool
}

func (f *fakeRegistry) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, r.URL.String())
	if f.down {
		return nil, errors.New("dial tcp: connection refused")
	}
	body, ok := f.files[r.URL.String()]
	code := http.StatusOK
	if !ok {
		code, body = http.StatusNotFound, "404: Not Found"
	}
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func (f *fakeRegistry) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

// pinnedRef is the Surface tag the embedded catalogue was generated at (it moves with every
// version-line bump, so tests read it rather than naming a version).
var pinnedRef = func() string {
	c, err := loadCatalogue(catalogueJSON)
	if err != nil {
		panic(err)
	}
	return c.Registry.Ref
}()

var buttonURL = "https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json"

type rig struct {
	m        *mod
	h        *moduletest.Host
	reg      *fakeRegistry
	mu       sync.Mutex
	commands []map[string]any
}

func start(t *testing.T) *rig {
	t.Helper()
	r := &rig{m: New().(*mod), reg: &fakeRegistry{files: map[string]string{
		buttonURL: `{"$schema":"https://ui.shadcn.com/schema/registry-item.json","name":"button","title":"Button","type":"registry:ui",` +
			`"dependencies":["@base-ui/react@1.9.0"],"files":[{"path":"registry/ui/button.tsx","type":"registry:ui","content":"export function Button() {}"}]}`,
	}}}
	r.m.httpClient = &http.Client{Transport: r.reg, CheckRedirect: noRedirects}
	r.m.now = func() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) }
	r.h = moduletest.Start(t, r.m)
	r.h.OnCommand("notes.new", func(_ context.Context, args map[string]any) (any, error) {
		r.mu.Lock()
		r.commands = append(r.commands, args)
		r.mu.Unlock()
		return map[string]any{"window": "notes-1", "path": "Workbench note"}, nil
	})
	return r
}

func (r *rig) tool(t *testing.T, name, in string) map[string]any {
	t.Helper()
	out, err := r.h.Tool(name, in)
	if err != nil {
		t.Fatalf("%s %s: %v", name, in, err)
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// The embedded catalogue is the gallery's: about 210 specimens, every one in a known section,
// with the palettes and the registry template the lock names.
func TestCatalogueLoads(t *testing.T) {
	c, err := loadCatalogue(catalogueJSON)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(c.Specimens); n < 200 || n > 260 {
		t.Fatalf("%d specimens, want about 210", n)
	}
	s, ok := c.Specimen("controls/button-outline")
	if !ok || s.Item != "button" || s.Variant != "outline" || s.Section != "controls" {
		t.Fatalf("controls/button-outline = %+v, %v", s, ok)
	}
	sections := map[string]bool{}
	for _, x := range c.Sections {
		sections[x.ID] = true
	}
	for _, x := range c.Specimens {
		if !sections[x.Section] || !strings.HasPrefix(x.ID, x.Section+"/") || x.Title == "" {
			t.Errorf("specimen %+v", x)
		}
	}
	if p, ok := c.Palette("nord"); !ok || p.Mode != "dark" {
		t.Errorf("nord = %+v", p)
	}
	if c.Registry.Ref == "" || !strings.Contains(c.Registry.URL, "{ref}") || !strings.Contains(c.Registry.URL, "{name}") {
		t.Errorf("registry %+v", c.Registry)
	}
	// It names the Surface version go.mod and package.json pin (they are kept equal by ui:verify).
	if "v"+c.Surface != c.Registry.Ref {
		t.Errorf("catalogue from surface-page %s, registry ref %s", c.Surface, c.Registry.Ref)
	}
}

// The catalogue's ids are the Surface release's own published list (web/src/gallery/specimen-ids.json
// in the Surface module this repository requires): a stale catalogue.json fails here as well as in CI.
func TestCatalogueMatchesSurface(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/hollis-labs/surface").Output()
	if err != nil {
		t.Fatalf("go list the Surface module: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "web", "src", "gallery", "specimen-ids.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	c, _ := loadCatalogue(catalogueJSON)
	var have []string
	for _, s := range c.Specimens {
		have = append(have, s.ID)
	}
	sort.Strings(want)
	sort.Strings(have)
	if strings.Join(want, "\n") != strings.Join(have, "\n") {
		t.Fatalf("catalogue.json (%d ids) differs from Surface's specimen-ids.json (%d): run make generate", len(have), len(want))
	}
}

func TestSearch(t *testing.T) {
	c, _ := loadCatalogue(catalogueJSON)
	if got := c.Search("button outline", "", ""); len(got) != 1 || got[0].ID != "controls/button-outline" {
		t.Errorf("button outline: %v", got)
	}
	if got := c.Search("", "", "card-approval"); len(got) < 20 {
		t.Errorf("card-approval: %d", len(got))
	}
	if got := c.Search("EXPIRED", "cards", ""); len(got) == 0 {
		t.Error("expired: none")
	}
	if got := c.Search("no such thing at all", "", ""); len(got) != 0 {
		t.Errorf("nonsense: %v", got)
	}
}

// Every tool has its level, a JSON Schema object for input, and a description.
func TestToolLevelsAndSchemas(t *testing.T) {
	want := map[string]module.Level{
		"bench_open": module.LevelAct, "bench_specimens": module.LevelRead, "bench_marks": module.LevelRead,
		"bench_mark": module.LevelWrite, "bench_export": module.LevelAct, "bench_source": module.LevelRead,
	}
	man := New().Manifest()
	if len(man.Tools) != len(want) {
		t.Fatalf("%d tools, want %d", len(man.Tools), len(want))
	}
	for _, tl := range man.Tools {
		lvl, ok := want[tl.Name]
		if !ok {
			t.Errorf("unexpected tool %s", tl.Name)
			continue
		}
		if tl.Level != lvl {
			t.Errorf("%s level %s, want %s", tl.Name, tl.Level, lvl)
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(tl.Input, &schema); err != nil || schema.Type != "object" || len(schema.Properties) == 0 {
			t.Errorf("%s schema: %v %s", tl.Name, err, tl.Input)
		}
		for _, r := range schema.Required {
			if _, ok := schema.Properties[r]; !ok {
				t.Errorf("%s requires %s, which it does not describe", tl.Name, r)
			}
		}
		if len(tl.Description) < 40 || tl.Describe == nil || tl.Run == nil {
			t.Errorf("%s: description, Describe and Run", tl.Name)
		}
	}
	if len(man.Slots) != 1 || len(man.Slots[0].Tools) != len(want) || man.Profile == nil {
		t.Errorf("slot %+v, profile %v", man.Slots, man.Profile != nil)
	}
}

// bench_source fetches only Surface's registry files at the pinned ref on the one host.
func TestSourceAllowList(t *testing.T) {
	ref := pinnedRef
	ok := []string{buttonURL, "https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/card-approval.json"}
	for _, u := range ok {
		if err := allowedSource(u, ref); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	refused := []string{
		"http://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json",               // not https
		"https://raw.githubusercontent.com.evil.example/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json", // another host
		"https://example.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json",
		"https://user@raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json",
		"https://raw.githubusercontent.com/hollis-labs/surface/main/registry/r/button.json",                     // not the pinned ref
		"https://raw.githubusercontent.com/hollis-labs/surface/v0.27.7/registry/r/button.json",                  // another ref
		"https://raw.githubusercontent.com/hollis-labs/other/" + pinnedRef + "/registry/r/button.json",          // another repo
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/button.json",          // another path
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/../../go.mod",       // a walk out
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/%2e%2e/secret.json", // an escaped walk
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json?x=1",
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/Button.json",
		"https://raw.githubusercontent.com/hollis-labs/surface/" + pinnedRef + "/registry/r/button.txt",
		"https://raw.githubusercontent.com:8443/hollis-labs/surface/" + pinnedRef + "/registry/r/button.json",
	}
	for _, u := range refused {
		if err := allowedSource(u, ref); err == nil {
			t.Errorf("%s allowed", u)
		}
	}
	if err := allowedSource(buttonURL, "main"); err == nil {
		t.Error("a ref that is not a release tag allowed")
	}

	// An item name that is not one, and a catalogue whose template points elsewhere, are refused
	// before anything is fetched.
	r := start(t)
	for _, item := range []string{"../go.mod", "button.json", "Button", "a/b", "", "button?x=1"} {
		if _, err := r.h.Tool("bench_source", `{"item":`+jsonString(item)+`}`); err == nil {
			t.Errorf("item %q fetched", item)
		}
	}
	r.m.cat.Registry.URL = "https://example.com/{ref}/{name}.json"
	if _, err := r.h.Tool("bench_source", `{"item":"button"}`); err == nil || !strings.Contains(err.Error(), "reads only") {
		t.Errorf("another template: %v", err)
	}
	if n := r.reg.count(); n != 0 {
		t.Fatalf("%d requests made for refused sources", n)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// The source of a specimen's item is read once and kept; a missing item, a registry that is down
// and an answer that is not the item fail with a message, and are not kept.
func TestSourceCacheAndErrors(t *testing.T) {
	r := start(t)
	out := r.tool(t, "bench_source", `{"specimen":"controls/button-outline"}`)
	files, _ := out["files"].([]any)
	if out["item"] != "button" || out["url"] != buttonURL || len(files) != 1 || !strings.Contains(files[0].(map[string]any)["content"].(string), "Button") {
		t.Fatalf("source %v", out)
	}
	if out["installed_as"].([]any)[0] != "web/src/components/ui/button.tsx" {
		t.Errorf("installed_as %v", out["installed_as"])
	}
	r.tool(t, "bench_source", `{"item":"button"}`)
	if n := r.reg.count(); n != 1 {
		t.Fatalf("%d fetches for two reads, want 1 (cached)", n)
	}

	if _, err := r.h.Tool("bench_source", `{"item":"no-such-item"}`); err == nil || !strings.Contains(err.Error(), "has no item") {
		t.Errorf("missing item: %v", err)
	}
	if _, err := r.h.Tool("bench_source", `{"specimen":"workflows/golden-samples"}`); err == nil || !strings.Contains(err.Error(), "composition") {
		t.Errorf("composition: %v", err)
	}
	r.reg.files["https://raw.githubusercontent.com/hollis-labs/surface/"+pinnedRef+"/registry/r/badge.json"] = `<html>not json`
	if _, err := r.h.Tool("bench_source", `{"item":"badge"}`); err == nil || !strings.Contains(err.Error(), "not a registry item") {
		t.Errorf("bad json: %v", err)
	}
	r.reg.files["https://raw.githubusercontent.com/hollis-labs/surface/"+pinnedRef+"/registry/r/kbd.json"] = `{"name":"input","files":[{"path":"x","content":"y"}]}`
	if _, err := r.h.Tool("bench_source", `{"item":"kbd"}`); err == nil || !strings.Contains(err.Error(), "not that item") {
		t.Errorf("wrong item: %v", err)
	}
	r.reg.down = true
	if _, err := r.h.Tool("bench_source", `{"item":"badge"}`); err == nil || !strings.Contains(err.Error(), "could not be reached") {
		t.Errorf("down: %v", err)
	}
	// The cached item still answers while the registry is down.
	r.tool(t, "bench_source", `{"item":"button"}`)
}

func addMark(t *testing.T, r *rig, specimen, body, author string, a Anchor) module.Mark {
	t.Helper()
	b, _ := json.Marshal(a)
	mk, err := r.h.MarkStore.Add(context.Background(), module.Mark{Ref: ref(specimen), Anchor: b, Body: body, Author: author})
	if err != nil {
		t.Fatal(err)
	}
	return mk
}

// Export builds the Markdown from the specimen's marks and makes it a note with notes.new.
func TestExportMakesANote(t *testing.T) {
	r := start(t)
	const sp = "controls/button-outline"
	m1 := addMark(t, r, sp, "The disabled label is too faint.\nIt reads as missing.", "owner",
		Anchor{Specimen: sp, Palette: "nord", Theme: "dark", Type: "mixed", Viewport: 1280, X: 0.5, Y: 0.1, W: 0.2, H: 0.3})
	if _, err := r.h.MarkStore.Reply(context.Background(), m1.ID, module.MarkReply{Body: "Agreed: use the disabled token.", Author: "agent"}); err != nil {
		t.Fatal(err)
	}
	m2 := addMark(t, r, sp, "Fixed already", "owner", Anchor{Specimen: sp, Palette: "nord", Theme: "dark", Type: "mixed", Viewport: 390, X: 0.1, Y: 0.1})
	_ = r.h.MarkStore.Resolve(context.Background(), m2.ID)
	addMark(t, r, "controls/kbd", "Another specimen's mark", "owner", Anchor{Specimen: "controls/kbd", Palette: "nord", Type: "mixed", Viewport: 1280})

	code, body := r.h.Do("POST", "/export", `{"specimen":"`+sp+`","a":{"palette":"nord","theme":"dark","type":"mixed","viewport":1280},"b":{"palette":"audit-light","type":"mono","viewport":390}}`)
	if code != http.StatusOK {
		t.Fatalf("export %d %s", code, body)
	}
	if len(r.commands) != 1 {
		t.Fatalf("notes.new called %d times", len(r.commands))
	}
	args := r.commands[0]
	if args["title"] != "Workbench: Button, outline, in every size" {
		t.Errorf("title %v", args["title"])
	}
	text, _ := args["text"].(string)
	for _, want := range []string{
		"# Workbench: Button, outline, in every size",
		"- **Specimen:** `controls/button-outline` (Controls)",
		"- **Registry item:** `button` at Surface " + pinnedRef,
		"- **Variant:** outline",
		"- **Frame A:** 1280 px, Nord (nord), dark, mixed type",
		"- **Frame B:** 390 px, Light audit fixture (audit-light), light (the palette's own), mono type",
		"## Open marks (1)",
		"### 1. The disabled label is too faint.",
		"- **Where:** a box at x 50%, y 10%, 20% wide, 30% high of the frame; 1280 px, Nord, dark, mixed type",
		"- **By:** owner,",
		"> The disabled label is too faint.\n> It reads as missing.",
		"**agent** (",
		"> Agreed: use the disabled token.",
		"1 resolved mark(s) not listed.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("markdown lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"Fixed already", "Another specimen"} {
		if strings.Contains(text, not) {
			t.Errorf("markdown has %q", not)
		}
	}

	// Copy as markdown is the same text, without a note.
	code, body = r.h.Do("POST", "/markdown", `{"specimen":"`+sp+`","a":{"palette":"nord","theme":"dark","type":"mixed","viewport":1280},"b":{"palette":"audit-light","type":"mono","viewport":390}}`)
	var f Feedback
	if code != http.StatusOK || json.Unmarshal([]byte(body), &f) != nil || f.Markdown != text || f.Open != 1 || f.Resolved != 1 {
		t.Errorf("markdown %d %s", code, body)
	}
	if len(r.commands) != 1 {
		t.Error("markdown made a note")
	}

	// The tool exports the bench window's specimen in its looks.
	r.tool(t, "bench_open", `{"specimen":"`+sp+`","palette":"nord","theme":"dark","viewport":768}`)
	out := r.tool(t, "bench_export", `{}`)
	if out["title"] != "Workbench: Button, outline, in every size" || len(r.commands) != 2 {
		t.Fatalf("bench_export %v", out)
	}
	if !strings.Contains(r.commands[1]["text"].(string), "- **Settings:** 768 px, Nord (nord), dark, mixed type") {
		t.Errorf("tool export settings:\n%s", r.commands[1]["text"])
	}

	// Errors are said: an unknown specimen, a bad look.
	if code, _ := r.h.Do("POST", "/export", `{"specimen":"nope/nope","a":{}}`); code == http.StatusOK {
		t.Error("unknown specimen exported")
	}
	if code, _ := r.h.Do("POST", "/markdown", `{"specimen":"`+sp+`","a":{"viewport":500}}`); code != http.StatusBadRequest {
		t.Error("viewport 500 accepted")
	}
}

func TestOpenMarkAndDescribe(t *testing.T) {
	r := start(t)
	out := r.tool(t, "bench_open", `{"specimen":"controls/button-outline","palette":"nord","viewport":1280,"compare":{"palette":"audit-light","theme":"light","viewport":390}}`)
	if out["frame_b"] != "390 px, Light audit fixture (audit-light), light, mixed type" {
		t.Errorf("open %v", out)
	}
	ws := r.h.DeskState.Windows(context.Background())
	if len(ws) != 1 || ws[0].View != "bench" {
		t.Fatalf("windows %+v", ws)
	}
	a := argsOf(ws[0].Args)
	if a.Specimen != "controls/button-outline" || a.A.Palette != "nord" || !a.Compare || a.B == nil || a.B.Viewport != 390 {
		t.Fatalf("args %+v", a)
	}
	if _, err := r.h.Tool("bench_open", `{"specimen":"controls/button-outline","palette":"no-such"}`); err == nil {
		t.Error("unknown palette opened")
	}
	if _, err := r.h.Tool("bench_open", `{"specimen":"nope"}`); err == nil {
		t.Error("unknown specimen opened")
	}

	// A mark takes the window's look when it gives none.
	mk := r.tool(t, "bench_mark", `{"specimen":"controls/button-outline","comment":"Too tight","x":0.1,"y":0.2,"w":0.3,"h":0.4}`)
	if !strings.Contains(mk["where"].(string), "1280 px, Nord, dark, mixed type") {
		t.Errorf("mark %v", mk)
	}
	ms, _ := r.h.MarkStore.List(context.Background(), "bench:controls/button-outline")
	an, ok := anchorOf(ms[0])
	if len(ms) != 1 || ms[0].Author != "agent" || !ok || an.Palette != "nord" || an.Theme != "dark" || an.Viewport != 1280 || an.W != 0.3 {
		t.Fatalf("marks %+v", ms)
	}
	// ...and its own look when it gives one.
	r.tool(t, "bench_mark", `{"specimen":"controls/button-outline","comment":"Pin","x":0.5,"y":0.5,"w":0,"h":0,"viewport":390,"theme":"light"}`)
	for _, bad := range []string{
		`{"specimen":"controls/button-outline","comment":"x","x":0.9,"y":0,"w":0.2,"h":0.1}`,
		`{"specimen":"controls/button-outline","comment":"x","x":-1,"y":0,"w":0.2,"h":0.1}`,
		`{"specimen":"controls/button-outline","comment":"x","x":0.1,"y":0}`,
		`{"specimen":"controls/button-outline","comment":"","x":0.1,"y":0,"w":0,"h":0}`,
		`{"specimen":"nope","comment":"x","x":0.1,"y":0,"w":0,"h":0}`,
	} {
		if _, err := r.h.Tool("bench_mark", bad); err == nil {
			t.Errorf("mark %s accepted", bad)
		}
	}

	marks := r.tool(t, "bench_marks", `{}`)
	rows, _ := marks["marks"].([]any)
	if marks["open"] != float64(2) || len(rows) != 2 || !strings.HasPrefix(rows[1].(map[string]any)["where"].(string), "a pin at x 50%, y 50%") {
		t.Errorf("marks %v", marks)
	}

	wc, err := r.m.describe(context.Background(), r.h, ws[0])
	if err != nil || wc.Ref != "bench:controls/button-outline" || wc.Kind != "data" || wc.Extra["item"] != "button" ||
		wc.Extra["frame_b"] == nil || wc.Extra["open_marks"] != 2 {
		t.Errorf("describe %+v %v", wc, err)
	}

	specs := r.tool(t, "bench_specimens", `{"query":"button","section":"controls","limit":3}`)
	if specs["count"] != float64(3) || specs["total"].(float64) < 7 || len(specs["palettes"].([]any)) < 2 {
		t.Errorf("specimens %v", specs)
	}
}

func TestCatalogueRoute(t *testing.T) {
	r := start(t)
	code, body := r.h.Do("GET", "/catalogue", "")
	var c Catalogue
	if code != http.StatusOK || json.Unmarshal([]byte(body), &c) != nil || len(c.Specimens) < 200 {
		t.Fatalf("catalogue %d %.200s", code, body)
	}
}
