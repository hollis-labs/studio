package projects

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

type rig struct {
	t *testing.T
	m *mod
	h *moduletest.Host
	// spend is what the fake media.spend answers, by its args' project+since+asset.
	spend map[string]map[string]any
	asked []map[string]any
}

func start(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, spend: map[string]map[string]any{}}
	r.m = New().(*mod)
	r.m.now = func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) }
	r.h = moduletest.Start(t, r.m)
	return r
}

// withMedia makes media.spend answer from r.spend, as the media module would.
func (r *rig) withMedia() {
	r.h.OnCommand("media.spend", func(_ context.Context, args map[string]any) (any, error) {
		r.asked = append(r.asked, args)
		k := key(args)
		if v, ok := r.spend[k]; ok {
			return v, nil
		}
		return map[string]any{"period_usd": 0, "period_calls": 0, "by_provider": []any{}, "by_project": []any{}, "by_tag": []any{}}, nil
	})
}

func key(args map[string]any) string {
	s := func(k string) string { v, _ := args[k].(string); return v }
	return s("project") + "|" + s("since") + "|" + s("asset")
}

func (r *rig) tool(name, in string) any {
	r.t.Helper()
	out, err := r.h.Tool(name, in)
	if err != nil {
		r.t.Fatalf("%s %s: %v", name, in, err)
	}
	return out
}

func asJSON(t *testing.T, v any, into any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatal(err)
	}
}

func TestStoreMakesSlugsAndNormalizesTags(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	p, err := r.m.st.create(ctx, "  Glitch / Channel 404 ", "", "the video series", []string{"Glitch", "video", "glitch", " Game Dev "}, r.m.now())
	if err != nil {
		t.Fatal(err)
	}
	if p.Slug != "glitch-channel-404" || p.Name != "Glitch / Channel 404" || strings.Join(p.Tags, ",") != "glitch,video,game-dev" || p.Status != "active" {
		t.Fatalf("created %+v", p)
	}
	q, err := r.m.st.create(ctx, "Glitch: Channel 404!", "", "", nil, r.m.now())
	if err != nil || q.Slug != "glitch-channel-404-2" {
		t.Fatalf("a second project of the same name gets its own slug: %+v %v", q, err)
	}
	if _, err := r.m.st.create(ctx, "Other", "glitch-channel-404", "", nil, r.m.now()); err == nil {
		t.Fatal("a slug given that is taken is refused")
	}
	for _, bad := range []string{"none", "all", "Has Spaces", "-x"} {
		if _, err := r.m.st.create(ctx, "X", bad, "", nil, r.m.now()); err == nil {
			t.Fatalf("slug %q is refused", bad)
		}
	}
	if _, err := r.m.st.create(ctx, "   ", "", "", nil, r.m.now()); err == nil {
		t.Fatal("a project needs a name")
	}
	got, err := r.m.st.get(ctx, "glitch-channel-404")
	if err != nil || got.Description != "the video series" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := r.m.st.get(ctx, "nope"); !errors.Is(err, errNotFound) {
		t.Fatalf("not found: %v", err)
	}
}

func TestUpdateArchiveAndCurrent(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	if _, err := r.m.st.create(ctx, "Game dev assets", "", "", []string{"game-dev", "sandbox"}, r.m.now()); err != nil {
		t.Fatal(err)
	}
	r.tool("projects_activate", `{"slug":"game-dev-assets"}`)
	cur, _ := r.h.RunCommand(ctx, "projects.current", nil)
	var b Brief
	asJSON(t, cur, &b)
	if b.Slug != "game-dev-assets" || b.Name != "Game dev assets" || strings.Join(b.Tags, ",") != "game-dev,sandbox" {
		t.Fatalf("projects.current: %+v", b)
	}
	r.tool("projects_update", `{"slug":"game-dev-assets","add_tags":["The City"],"remove_tags":["sandbox"],"description":"sprites and sfx"}`)
	p, _ := r.m.st.get(ctx, "game-dev-assets")
	if strings.Join(p.Tags, ",") != "game-dev,the-city" || p.Description != "sprites and sfx" {
		t.Fatalf("updated: %+v", p)
	}
	// Archiving the current project leaves none current; an archived one cannot be made current.
	r.tool("projects_update", `{"slug":"game-dev-assets","status":"archived"}`)
	cur, _ = r.h.RunCommand(ctx, "projects.current", nil)
	if m, ok := cur.(map[string]any); !ok || len(m) != 0 {
		t.Fatalf("no current project answers {}: %#v", cur)
	}
	if _, err := r.h.Tool("projects_activate", `{"slug":"game-dev-assets"}`); err == nil {
		t.Fatal("an archived project cannot be made current")
	}
	if _, err := r.h.Tool("projects_update", `{"slug":"game-dev-assets","status":"gone"}`); err == nil {
		t.Fatal("status is active or archived")
	}
	r.tool("projects_activate", `{"slug":""}`)
	if len(r.h.Bus.Published) == 0 || r.h.Bus.Published[len(r.h.Bus.Published)-1].Topic != "projects.changed" {
		t.Fatalf("changes publish projects.changed: %+v", r.h.Bus.Published)
	}
}

func TestCommands(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	r.tool("projects_create", `{"name":"Glitch / Channel 404","tags":["glitch","video"]}`)

	got, err := r.h.RunCommand(ctx, "projects.get", map[string]any{"slug": "glitch-channel-404"})
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Found bool
		Slug  string
		Tags  []string
	}
	asJSON(t, got, &g)
	if !g.Found || g.Slug != "glitch-channel-404" || len(g.Tags) != 2 {
		t.Fatalf("projects.get: %+v", g)
	}
	got, err = r.h.RunCommand(ctx, "projects.get", map[string]any{"slug": "nope"})
	asJSON(t, got, &g)
	if err != nil || g.Found {
		t.Fatalf("projects.get of nothing says found false, no error: %+v %v", g, err)
	}

	out, err := r.h.RunCommand(ctx, "projects.assign_asset", map[string]any{"project": "glitch-channel-404", "suite": "design", "asset_id": "ast_01"})
	if err != nil || out.(map[string]any)["added"] != true {
		t.Fatalf("assign: %v %v", out, err)
	}
	out, _ = r.h.RunCommand(ctx, "projects.assign_asset", map[string]any{"project": "glitch-channel-404", "suite": "design", "asset_id": "ast_01"})
	if out.(map[string]any)["added"] != false {
		t.Fatalf("assigning twice adds nothing: %v", out)
	}
	for _, bad := range []map[string]any{
		{"project": "nope", "suite": "design", "asset_id": "ast_01"},
		{"project": "glitch-channel-404", "suite": "Design!", "asset_id": "ast_01"},
		{"project": "glitch-channel-404", "suite": "design", "asset_id": "../etc"},
	} {
		if _, err := r.h.RunCommand(ctx, "projects.assign_asset", bad); err == nil {
			t.Fatalf("refused: %v", bad)
		}
	}

	// of_asset: assigned here, and made under a project (the media ledger says so).
	r.tool("projects_create", `{"name":"Game dev assets","tags":["game-dev"]}`)
	r.withMedia()
	r.spend["|all|design/ast_01"] = map[string]any{"by_project": []map[string]any{{"key": "game-dev-assets", "calls": 1, "usd": 0.03}, {"key": "", "calls": 1, "usd": 0}}}
	out, err = r.h.RunCommand(ctx, "projects.of_asset", map[string]any{"suite": "design", "asset_id": "ast_01"})
	if err != nil {
		t.Fatal(err)
	}
	var of struct{ Projects []AssetProject }
	asJSON(t, out, &of)
	if len(of.Projects) != 2 || of.Projects[0].Slug != "game-dev-assets" || !of.Projects[0].Made || of.Projects[0].Assigned ||
		of.Projects[1].Slug != "glitch-channel-404" || !of.Projects[1].Assigned || of.Projects[1].Name != "Glitch / Channel 404" {
		t.Fatalf("of_asset: %+v", of.Projects)
	}
	if r.asked[0]["since"] != "all" || r.asked[0]["asset"] != "design/ast_01" {
		t.Fatalf("of_asset asks the ledger for the asset, all time: %v", r.asked[0])
	}

	// projects.open opens the view on the project.
	if _, err := r.h.RunCommand(ctx, "projects.open", map[string]any{"slug": "glitch-channel-404"}); err != nil {
		t.Fatal(err)
	}
	ws := r.h.DeskState.Windows(ctx)
	if len(ws) != 1 || ws[0].View != "projects" || ws[0].Args["project"] != "glitch-channel-404" {
		t.Fatalf("opened: %+v", ws)
	}
}

func TestWithoutMediaNothingBreaks(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	r.tool("projects_create", `{"name":"Glitch","tags":["glitch"]}`)
	r.tool("projects_assign_asset", `{"slug":"glitch","suite":"audio","asset_id":"aas_9"}`)
	l, err := r.m.list(ctx, listFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Projects) != 1 || l.Projects[0].Spend != nil || l.Projects[0].AssetCount != 1 || l.SpendNote == "" {
		t.Fatalf("no media module: no spend, a note, assigned assets still counted: %+v", l)
	}
	d, err := r.m.detail(ctx, "glitch")
	if err != nil || d.Spend != nil || len(d.Assets) != 1 || !d.Assets[0].Assigned || d.SpendNote == "" {
		t.Fatalf("detail without media: %+v %v", d, err)
	}
	of, err := r.m.ofAsset(ctx, "audio", "aas_9")
	if err != nil || len(of) != 1 || of[0].Slug != "glitch" {
		t.Fatalf("of_asset without media: %+v %v", of, err)
	}
}

func TestListAndDetailCarrySpendAndAssets(t *testing.T) {
	r := start(t)
	r.withMedia()
	r.tool("projects_create", `{"name":"Glitch / Channel 404","tags":["glitch","video"]}`)
	r.tool("projects_create", `{"name":"Game dev assets","tags":["game-dev","sandbox"]}`)
	r.tool("projects_create", `{"name":"Old","tags":["sandbox"]}`)
	r.tool("projects_update", `{"slug":"old","status":"archived"}`)
	r.tool("projects_activate", `{"slug":"glitch-channel-404"}`)
	r.tool("projects_assign_asset", `{"slug":"glitch-channel-404","suite":"design","asset_id":"ast_old"}`)
	r.tool("projects_assign_asset", `{"slug":"glitch-channel-404","suite":"design","asset_id":"ast_a"}`)
	r.tool("projects_link", `{"slug":"glitch-channel-404","ref":"tesseract:01JABC","label":"brief"}`)

	r.spend["|today|"] = map[string]any{"by_project": []map[string]any{{"key": "glitch-channel-404", "calls": 1, "usd": 0.2}, {"key": "", "calls": 2, "usd": 0.06}}}
	r.spend["|7d|"] = map[string]any{"by_project": []map[string]any{{"key": "glitch-channel-404", "calls": 3, "usd": 0.5}}}
	r.spend["|all|"] = map[string]any{"by_project": []map[string]any{{"key": "glitch-channel-404", "calls": 4, "usd": 1.25}}}
	r.spend["glitch-channel-404|all|"] = map[string]any{"period_usd": 1.25, "period_calls": 4,
		"by_provider": []map[string]any{{"suite": "design", "provider": "retro-diffusion", "calls": 4, "usd": 1.25}},
		"by_tag":      []map[string]any{{"key": "glitch", "calls": 4, "usd": 1.25}, {"key": "video", "calls": 4, "usd": 1.25}},
		"assets": []map[string]any{{"suite": "design", "asset_id": "ast_a", "created_at": "2026-12-01T11:00:00.000Z"},
			{"suite": "design", "asset_id": "ast_b", "created_at": "2026-12-01T10:00:00.000Z"}}}
	r.spend["glitch-channel-404|today|"] = map[string]any{"period_usd": 0.2}
	r.spend["glitch-channel-404|7d|"] = map[string]any{"period_usd": 0.5}

	out := r.tool("projects_list", `{}`)
	var l List
	asJSON(t, out, &l)
	if l.Current != "glitch-channel-404" || len(l.Projects) != 2 {
		t.Fatalf("list: %+v", l)
	}
	g := l.Projects[1]
	if g.Slug != "glitch-channel-404" || !g.Current || g.Spend == nil || g.Spend.TodayUSD != 0.2 || g.Spend.WeekUSD != 0.5 || g.Spend.AllUSD != 1.25 ||
		g.AssetCount != 3 || g.LinkCount != 1 {
		t.Fatalf("the current project's row: %+v %+v", g, g.Spend)
	}
	if l.Projects[0].Current || l.Projects[0].Spend == nil || l.Projects[0].Spend.AllUSD != 0 {
		t.Fatalf("a project with no calls: %+v", l.Projects[0])
	}
	if l.NoProject == nil || l.NoProject.TodayUSD != 0.06 {
		t.Fatalf("the calls under no project: %+v", l.NoProject)
	}
	if len(l.Tags) != 4 || l.Tags[0].Tag != "sandbox" || l.Tags[0].Projects != 2 {
		t.Fatalf("tags with counts, archived projects' too: %+v", l.Tags)
	}
	asJSON(t, r.tool("projects_list", `{"tag":"sandbox","status":"all"}`), &l)
	if len(l.Projects) != 2 {
		t.Fatalf("by tag, all statuses: %+v", l.Projects)
	}
	asJSON(t, r.tool("projects_list", `{"query":"channel"}`), &l)
	if len(l.Projects) != 1 || l.Projects[0].Slug != "glitch-channel-404" {
		t.Fatalf("by query: %+v", l.Projects)
	}

	var d Detail
	asJSON(t, r.tool("projects_get", `{"slug":"glitch-channel-404"}`), &d)
	if d.Ref != "studio.project:glitch-channel-404" || !d.Current || len(d.Links) != 1 || d.Links[0].AddedBy != "agent" || d.Links[0].Label != "brief" {
		t.Fatalf("detail: %+v", d)
	}
	if d.Spend == nil || d.Spend.AllUSD != 1.25 || d.Spend.TodayUSD != 0.2 || d.Spend.WeekUSD != 0.5 || len(d.Spend.ByProvider) != 1 || len(d.Spend.ByTag) != 2 {
		t.Fatalf("detail spend: %+v", d.Spend)
	}
	// ast_a was made under it and assigned: once, both. Newest first.
	if len(d.Assets) != 3 || d.Assets[0].AssetID != "ast_old" && d.Assets[0].AssetID != "ast_a" {
		t.Fatalf("assets: %+v", d.Assets)
	}
	for _, a := range d.Assets {
		if a.AssetID == "ast_a" && !(a.Made && a.Assigned) || a.AssetID == "ast_b" && (!a.Made || a.Assigned) || a.AssetID == "ast_old" && (a.Made || !a.Assigned) {
			t.Fatalf("how each belongs: %+v", d.Assets)
		}
	}
}

func TestLinks(t *testing.T) {
	r := start(t)
	r.tool("projects_create", `{"name":"Glitch"}`)
	r.tool("projects_link", `{"slug":"glitch","ref":"align:ap_123","label":"pitch"}`)
	r.tool("projects_link", `{"slug":"glitch","ref":"align:ap_123","label":"the pitch"}`)
	r.tool("projects_link", `{"slug":"glitch","ref":"studio.project:other"}`)
	ls, _ := r.m.st.links(context.Background(), "glitch")
	if len(ls) != 2 || ls[0].Label != "the pitch" {
		t.Fatalf("a ref is kept once, its label changed: %+v", ls)
	}
	for _, bad := range []string{`{"slug":"glitch","ref":""}`, `{"slug":"glitch","ref":"a\nb"}`, `{"slug":"nope","ref":"x"}`, `{"slug":"glitch","ref":"studio.project:glitch"}`} {
		if _, err := r.h.Tool("projects_link", bad); err == nil {
			t.Fatalf("refused: %s", bad)
		}
	}
	out := r.tool("projects_link", `{"slug":"glitch","ref":"align:ap_123","remove":true}`)
	if out.(map[string]any)["removed"] != true {
		t.Fatalf("removed: %v", out)
	}
	// From the page: the owner adds.
	code, body := r.h.Do("POST", "/project/glitch/links", `{"ref":"notes/glitch/plan.md","label":"plan"}`)
	if code != http.StatusOK || !strings.Contains(body, `"added_by":"owner"`) {
		t.Fatalf("route link: %d %s", code, body)
	}
	code, body = r.h.Do("DELETE", "/project/glitch/links?ref=notes/glitch/plan.md", "")
	if code != http.StatusOK || !strings.Contains(body, `"removed":true`) {
		t.Fatalf("route unlink: %d %s", code, body)
	}
}

func TestRoutes(t *testing.T) {
	r := start(t)
	code, body := r.h.Do("POST", "/projects", `{"name":"Glitch / Channel 404","description":"the series","tags":["glitch","video"]}`)
	if code != http.StatusCreated || !strings.Contains(body, `"slug":"glitch-channel-404"`) {
		t.Fatalf("create: %d %s", code, body)
	}
	if code, _ := r.h.Do("POST", "/projects", `{"name":""}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("no name: %d", code)
	}
	if code, _ := r.h.Do("POST", "/projects", `not json`); code != http.StatusBadRequest {
		t.Fatalf("bad body: %d", code)
	}
	code, body = r.h.Do("POST", "/project/glitch-channel-404", `{"tags":["glitch","video","the city"]}`)
	if code != http.StatusOK || !strings.Contains(body, `"the-city"`) {
		t.Fatalf("patch: %d %s", code, body)
	}
	if code, _ := r.h.Do("GET", "/project/nope", ""); code != http.StatusNotFound {
		t.Fatalf("not found: %d", code)
	}
	code, body = r.h.Do("POST", "/current", `{"slug":"glitch-channel-404"}`)
	if code != http.StatusOK || !strings.Contains(body, `"slug":"glitch-channel-404"`) {
		t.Fatalf("set current: %d %s", code, body)
	}
	code, body = r.h.Do("GET", "/list", "")
	if code != http.StatusOK || !strings.Contains(body, `"current":"glitch-channel-404"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	code, body = r.h.Do("POST", "/project/glitch-channel-404/assets", `{"suite":"design","asset_id":"ast_1"}`)
	if code != http.StatusOK || !strings.Contains(body, `"added":true`) {
		t.Fatalf("assign: %d %s", code, body)
	}
	code, body = r.h.Do("GET", "/of_asset/design/ast_1", "")
	if code != http.StatusOK || !strings.Contains(body, `"slug":"glitch-channel-404"`) {
		t.Fatalf("of asset: %d %s", code, body)
	}
	code, body = r.h.Do("DELETE", "/project/glitch-channel-404/assets?suite=design&asset_id=ast_1", "")
	if code != http.StatusOK || !strings.Contains(body, `"removed":true`) {
		t.Fatalf("unassign: %d %s", code, body)
	}
	code, body = r.h.Do("POST", "/current", `{"slug":""}`)
	if code != http.StatusOK || !strings.Contains(body, `"current":null`) {
		t.Fatalf("clear current: %d %s", code, body)
	}
	if code, _ := r.h.Do("POST", "/current", `{"slug":"nope"}`); code != http.StatusNotFound {
		t.Fatalf("current of nothing: %d", code)
	}
}

func TestRefKind(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	r.withMedia()
	r.spend["|all|"] = map[string]any{"by_project": []map[string]any{{"key": "glitch", "calls": 2, "usd": 0.4}}}
	r.spend["glitch|all|"] = map[string]any{"period_usd": 0.4, "period_calls": 2}
	r.tool("projects_create", `{"name":"Glitch","description":"the series","tags":["glitch","video"]}`)
	r.tool("projects_link", `{"slug":"glitch","ref":"tesseract:01JABC","label":"brief"}`)
	r.tool("projects_activate", `{"slug":"glitch"}`)
	refs := r.h.Manifest().Refs
	if len(refs) != 1 || refs[0].Kind != "studio.project" || !module.ValidRefKind(refs[0].Kind) {
		t.Fatalf("refs: %+v", refs)
	}
	k := refs[0]
	if !k.ID.MatchString("glitch") || k.ID.MatchString("Glitch!") || k.ID.MatchString("") {
		t.Fatal("the id is a slug")
	}
	got, err := k.Resolve(ctx, r.h, []string{"glitch", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	e, ok := got["glitch"]
	if !ok || len(got) != 1 {
		t.Fatalf("resolve finds glitch and leaves nope out: %+v", got)
	}
	if e.Title != "Glitch" || e.ChipLabel != "Project: Glitch" || e.Status.Label != "current" || e.Open == nil || e.Open.Command != "projects.open" || e.Open.Args["slug"] != "glitch" {
		t.Fatalf("entity: %+v", e)
	}
	fields := map[string]string{}
	for _, f := range e.Fields {
		fields[f.Label] = f.Value
	}
	if fields["Tags"] != "glitch, video" || fields["Spend, all time"] != "$0.40" || fields["Ref"] != "studio.project:glitch" {
		t.Fatalf("fields: %+v", fields)
	}
	rec, err := k.Record(ctx, r.h, "glitch")
	if err != nil || !strings.Contains(rec.Body, "# Glitch") || !strings.Contains(rec.Body, "brief: tesseract:01JABC") || !strings.Contains(rec.Body, "all time $0.40") {
		t.Fatalf("record: %+v %v", rec, err)
	}
	if _, err := k.Record(ctx, r.h, "nope"); !errors.Is(err, module.ErrRefNotFound) {
		t.Fatalf("record of nothing: %v", err)
	}
}

func TestAroundSaysTheCurrentProject(t *testing.T) {
	r := start(t)
	if s, _ := r.h.Around(); s != "" {
		t.Fatalf("no projects, nothing said: %q", s)
	}
	r.tool("projects_create", `{"name":"Glitch / Channel 404","tags":["glitch","video"]}`)
	s, _ := r.h.Around()
	if !strings.Contains(s, "No current project (active: glitch-channel-404)") {
		t.Fatalf("none current: %q", s)
	}
	r.tool("projects_activate", `{"slug":"glitch-channel-404"}`)
	s, _ = r.h.Around()
	if !strings.Contains(s, "Current project: Glitch / Channel 404 (studio.project:glitch-channel-404; tags glitch, video)") {
		t.Fatalf("current: %q", s)
	}
}

func TestDescribeReportsTheProjectInFront(t *testing.T) {
	r := start(t)
	ctx := context.Background()
	r.tool("projects_create", `{"name":"Glitch"}`)
	r.tool("projects_activate", `{"slug":"glitch"}`)
	v := r.h.Manifest().Views[0]
	wc, err := v.Describe(ctx, r.h, module.Window{State: map[string]any{"ref": "studio.project:glitch"}})
	if err != nil || wc.Kind != "data" || wc.Ref != "studio.project:glitch" || wc.Extra["current_project"] != "glitch" {
		t.Fatalf("describe: %+v %v", wc, err)
	}
	wc, _ = v.Describe(ctx, r.h, module.Window{})
	if wc.Ref != "projects:list" {
		t.Fatalf("describe the list: %+v", wc)
	}
}

func TestToolsLevelsAndSchemas(t *testing.T) {
	r := start(t)
	want := map[string]module.Level{
		"projects_list": module.LevelRead, "projects_get": module.LevelRead,
		"projects_create": module.LevelWrite, "projects_update": module.LevelWrite, "projects_link": module.LevelWrite, "projects_assign_asset": module.LevelWrite,
		"projects_activate": module.LevelAct,
	}
	tools := r.h.Manifest().Tools
	if len(tools) != len(want) {
		t.Fatalf("tools: %d", len(tools))
	}
	for _, tl := range tools {
		if want[tl.Name] != tl.Level {
			t.Fatalf("%s is %s, want %s", tl.Name, tl.Level, want[tl.Name])
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(tl.Input, &schema); err != nil || schema.Type != "object" {
			t.Fatalf("%s schema: %v", tl.Name, err)
		}
		for _, req := range schema.Required {
			if _, ok := schema.Properties[req]; !ok {
				t.Fatalf("%s requires %s it does not describe", tl.Name, req)
			}
		}
		if tl.Description == "" || tl.Run == nil {
			t.Fatalf("%s needs a description and a Run", tl.Name)
		}
	}
	for _, c := range r.h.Manifest().Commands {
		if c.ID != "projects.open" && !c.Hidden {
			t.Fatalf("%s is for other modules: hidden", c.ID)
		}
	}
}
