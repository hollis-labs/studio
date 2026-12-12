package media

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

// withProjects answers the projects module's commands as it would: current is the current
// project (nil: none), known the projects there are.
func (r *rig) withProjects(current *projectInfo, known ...projectInfo) {
	r.h.OnCommand("projects.current", func(context.Context, map[string]any) (any, error) {
		if current == nil {
			return map[string]any{}, nil
		}
		return map[string]any{"slug": current.Slug, "name": current.Name, "tags": current.Tags, "kit": current.Kit}, nil
	})
	r.h.OnCommand("projects.get", func(_ context.Context, args map[string]any) (any, error) {
		for _, p := range append(known, derefOr(current)...) {
			if p.Slug == args["slug"] {
				return map[string]any{"found": true, "slug": p.Slug, "name": p.Name, "tags": p.Tags, "kit": p.Kit, "status": "active"}, nil
			}
		}
		return map[string]any{"found": false}, nil
	})
}

func derefOr(p *projectInfo) []projectInfo {
	if p == nil {
		return nil
	}
	return []projectInfo{*p}
}

var (
	glitch = projectInfo{Slug: "glitch", Name: "Glitch / Channel 404", Tags: []string{"glitch", "video"}}
	game   = projectInfo{Slug: "game-dev-assets", Name: "Game dev assets", Tags: []string{"game-dev", "sandbox"}}
)

func TestCallIsRecordedUnderTheCurrentProject(t *testing.T) {
	r := start(t)
	r.withProjects(&glitch)
	res, err := r.call("media_sfx", `{"prompt":"glitch burst"}`)
	if err != nil {
		t.Fatal(err)
	}
	if res.Project != "glitch" || res.ProjectName != "Glitch / Channel 404" || strings.Join(res.Tags, ",") != "glitch,video" {
		t.Fatalf("result %+v", res)
	}
	if res.Cost != "Cost $0.04 · Glitch / Channel 404 (today $0.04 of $25.00)" {
		t.Fatalf("cost line %q", res.Cost)
	}
	row := r.rows()[0]
	if row.Project != "glitch" || strings.Join(row.Tags, ",") != "glitch,video" {
		t.Fatalf("ledger %+v", row)
	}
	// The project and tags are Studio's own: they never reach the suite.
	if _, ok := r.audio.args["audio_sfx"][0]["project"]; ok {
		t.Fatal("project reached the suite")
	}
}

func TestExplicitProjectWinsAndTagsAreAUnion(t *testing.T) {
	r := start(t)
	r.withProjects(&glitch, game)
	res, err := r.call("media_sfx", `{"prompt":"coin","project":"game-dev-assets","tags":["Homebrew","sandbox","The City"]}`)
	if err != nil {
		t.Fatal(err)
	}
	row := r.rows()[0]
	if row.Project != "game-dev-assets" || strings.Join(row.Tags, ",") != "game-dev,sandbox,homebrew,the-city" || res.ProjectName != "Game dev assets" {
		t.Fatalf("explicit project, its tags then the call's, each once: %+v", row)
	}
	// Tags as one comma-separated string, under the current project.
	if _, err := r.call("media_sfx", `{"prompt":"coin","tags":"homebrew, video"}`); err != nil {
		t.Fatal(err)
	}
	if row := r.rows()[0]; row.Project != "glitch" || strings.Join(row.Tags, ",") != "glitch,video,homebrew" {
		t.Fatalf("current project plus tags: %+v", row)
	}
	// project "" (Create's None) is no project, whatever is current; the tags stay.
	res, err = r.call("media_sfx", `{"prompt":"coin","project":"","tags":["sandbox"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if row := r.rows()[0]; row.Project != "" || strings.Join(row.Tags, ",") != "sandbox" || res.Project != "" || strings.Contains(res.Cost, "·") {
		t.Fatalf("no project: %+v %q", row, res.Cost)
	}
	if _, err := r.call("media_sfx", `{"prompt":"coin","project":"none"}`); err != nil || r.rows()[0].Project != "" {
		t.Fatalf("project none: %+v %v", r.rows()[0], err)
	}
}

func TestUnknownExplicitProjectIsRefusedBeforeAnything(t *testing.T) {
	r := start(t)
	r.withProjects(nil, game)
	_, err := r.call("media_sfx", `{"prompt":"coin","project":"nope"}`)
	if err == nil || !strings.Contains(err.Error(), `no project "nope"`) {
		t.Fatalf("err %v", err)
	}
	if r.audio.count("audio_sfx") != 0 || len(r.rows()) != 0 {
		t.Fatal("a refused call reaches nothing and records nothing")
	}
}

func TestWithoutTheProjectsModuleCallsCarryOn(t *testing.T) {
	r := start(t) // no projects.* commands: moduletest answers "no command"
	res, err := r.call("media_sfx", `{"prompt":"coin","tags":["sandbox"]}`)
	if err != nil || res.Status != "done" || res.Project != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if row := r.rows()[0]; row.Project != "" || strings.Join(row.Tags, ",") != "sandbox" {
		t.Fatalf("ledger %+v", row)
	}
	// An explicit project that cannot be looked up is kept as given.
	if _, err := r.call("media_sfx", `{"prompt":"coin","project":"Glitch"}`); err != nil {
		t.Fatal(err)
	}
	if row := r.rows()[0]; row.Project != "glitch" {
		t.Fatalf("kept as given: %+v", row)
	}
	// A projects module that fails does not stop a call either.
	r.h.OnCommand("projects.current", func(context.Context, map[string]any) (any, error) { return nil, errors.New("broken") })
	if res, err := r.call("media_sfx", `{"prompt":"coin"}`); err != nil || res.Status != "done" || r.rows()[0].Project != "" {
		t.Fatalf("%+v %v", res, err)
	}
	// Nor one that hangs: the lookup is bounded.
	r.h.OnCommand("projects.current", func(ctx context.Context, _ map[string]any) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	began := time.Now()
	if res, err := r.call("media_sfx", `{"prompt":"coin"}`); err != nil || res.Status != "done" {
		t.Fatalf("%+v %v", res, err)
	}
	if time.Since(began) > projectLookup+2*time.Second {
		t.Fatal("a hanging projects module held the call")
	}
}

func TestDeniedCallKeepsItsProject(t *testing.T) {
	r := start(t)
	r.withProjects(&glitch)
	r.setting("daily_limit_usd", 0)
	stop := r.answer("reject")
	res, err := r.call("media_sfx", `{"prompt":"coin","timeout_seconds":5}`)
	stop()
	if err != nil || res.Status != "denied" || res.Project != "glitch" {
		t.Fatalf("%+v %v", res, err)
	}
	if row := r.rows()[0]; row.Status != StatusDenied || row.Project != "glitch" {
		t.Fatalf("ledger %+v", row)
	}
}

// seed records finished calls straight into the ledger: cost, project, tags, assets, when.
func (r *rig) seed(at time.Time, usd float64, project string, tags []string, assets ...string) {
	r.t.Helper()
	v := usd
	if _, err := r.m.st.insert(context.Background(), Call{Day: at.Format("2006-01-02"), Suite: "design", Tool: "design_generate", Provider: "retro-diffusion",
		EstimateUSD: usd, ActualUSD: &v, Status: StatusDone, Project: project, Tags: tags, AssetIDs: assets}, at); err != nil {
		r.t.Fatal(err)
	}
}

func TestSpendBreakdownsAndFilters(t *testing.T) {
	r := start(t)
	now := r.clock.now()
	r.seed(now.Add(-time.Hour), 0.20, "glitch", []string{"glitch", "video"}, "ast_g1")
	r.seed(now.Add(-2*time.Hour), 0.05, "game-dev-assets", []string{"game-dev", "sandbox"}, "ast_d1", "ast_d2")
	r.seed(now.Add(-3*time.Hour), 0.01, "", []string{"sandbox"})
	r.seed(now.AddDate(0, 0, -3), 1.00, "glitch", []string{"glitch"}, "ast_g0")
	r.seed(now.AddDate(0, 0, -30), 2.00, "game-dev-assets", nil)

	sum := func(f Filter) Summary {
		t.Helper()
		s, err := r.m.summary(context.Background(), 50, f)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	group := func(gs []GroupSpend) map[string]float64 {
		out := map[string]float64{}
		for _, g := range gs {
			out[g.Key] = g.USD
		}
		return out
	}

	s := sum(Filter{})
	if s.SpendTodayUSD != 0.26 || s.PeriodUSD != 0.26 || s.Filter.Since != "today" || len(s.Recent) != 5 {
		t.Fatalf("today: %+v", s)
	}
	if g := group(s.ByProject); len(g) != 3 || g["glitch"] != 0.2 || g["game-dev-assets"] != 0.05 || g[""] != 0.01 {
		t.Fatalf("by project today: %+v", s.ByProject)
	}
	if g := group(s.ByTag); len(g) != 4 || g["sandbox"] != 0.06 || g["video"] != 0.2 {
		t.Fatalf("by tag today (a call counts under each of its tags): %+v", s.ByTag)
	}

	s = sum(Filter{Since: "all"})
	if s.PeriodUSD != 3.26 || s.PeriodCalls != 5 || group(s.ByProject)["game-dev-assets"] != 2.05 {
		t.Fatalf("all: %+v", s)
	}
	s = sum(Filter{Since: "7d"})
	if s.PeriodUSD != 1.26 || group(s.ByProject)["glitch"] != 1.2 {
		t.Fatalf("7 days: %+v", s)
	}

	s = sum(Filter{Project: "glitch", Since: "all"})
	if s.PeriodUSD != 1.2 || len(s.ByProject) != 1 || len(s.Recent) != 2 || s.SpendTodayUSD != 0.26 {
		t.Fatalf("one project (the day's spend stays the whole day's): %+v", s)
	}
	if len(s.Assets) != 2 || s.Assets[0].AssetID != "ast_g1" || s.Assets[1].AssetID != "ast_g0" || s.Assets[0].Suite != "design" {
		t.Fatalf("what the project's calls made, newest first: %+v", s.Assets)
	}
	s = sum(Filter{Project: "none", Since: "all"})
	if s.PeriodUSD != 0.01 || s.Assets != nil {
		t.Fatalf("no project: %+v", s)
	}
	s = sum(Filter{Tag: "Sandbox", Since: "all"})
	if s.PeriodUSD != 0.06 || s.Filter.Tag != "sandbox" || len(s.Recent) != 2 {
		t.Fatalf("by tag: %+v", s)
	}
	s = sum(Filter{Asset: "design/ast_d2", Since: "all"})
	if len(s.ByProject) != 1 || s.ByProject[0].Key != "game-dev-assets" || len(s.Assets) != 2 {
		t.Fatalf("the calls that made an asset: %+v", s)
	}
	s = sum(Filter{Since: now.AddDate(0, 0, -3).Add(-time.Minute).Format("2006-01-02")})
	if s.PeriodUSD != 1.26 {
		t.Fatalf("since a date: %+v", s)
	}
	if _, err := r.m.summary(context.Background(), 0, Filter{Since: "soon"}); err == nil {
		t.Fatal("a bad since is refused")
	}

	// The tool, the route and the command give the same.
	out, err := r.h.Tool("media_spend", `{"project":"glitch","since":"all"}`)
	if err != nil || out.(Summary).PeriodUSD != 1.2 {
		t.Fatalf("tool: %+v %v", out, err)
	}
	code, body := r.h.Do("GET", "/spend?tag=video&since=all", "")
	if code != http.StatusOK || !strings.Contains(body, `"period_usd":0.2`) || !strings.Contains(body, `"by_tag"`) {
		t.Fatalf("route: %d %s", code, body)
	}
	if code, _ := r.h.Do("GET", "/spend?since=soon", ""); code != http.StatusBadRequest {
		t.Fatalf("route, bad since: %d", code)
	}
	cmd, err := r.h.RunCommand(context.Background(), "media.spend", map[string]any{"project": "game-dev-assets", "since": "all"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cmd)
	if !strings.Contains(string(b), `"period_usd":2.05`) || !strings.Contains(string(b), `"asset_id":"ast_d1"`) {
		t.Fatalf("command: %s", b)
	}
	var hidden bool
	for _, c := range r.h.Manifest().Commands {
		hidden = hidden || (c.ID == "media.spend" && c.Hidden)
	}
	if !hidden {
		t.Fatal("media.spend is a hidden command")
	}
}

func TestGenerationToolsTakeProjectAndTags(t *testing.T) {
	r := start(t)
	for _, tl := range r.h.Manifest().Tools {
		if !strings.HasPrefix(tl.Name, "media_") || tl.Name == "media_spend" || tl.Name == "media_estimate" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tl.Input, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["project"].Type != "string" || schema.Properties["tags"].Type != "array" {
			t.Fatalf("%s: %+v", tl.Name, schema.Properties)
		}
	}
}

// oldLedger is the module with only its first migration: a ledger from before projects.
type oldLedger struct{ module.Base }

func (oldLedger) Manifest() module.Manifest {
	sub, _ := fs.Sub(migrations, "migrations")
	return module.Manifest{ID: "media", Store: &module.Store{Migrations: firstOnly{sub}}}
}

type firstOnly struct{ fs.FS }

func (f firstOnly) ReadDir(name string) ([]fs.DirEntry, error) {
	all, err := fs.ReadDir(f.FS, name)
	if err != nil || len(all) == 0 {
		return all, err
	}
	return all[:1], nil
}

func TestMigrationKeepsOldRows(t *testing.T) {
	h := moduletest.New(t, oldLedger{})
	db := h.Store()
	if _, err := db.Exec(`INSERT INTO calls (id, created_at, day, suite, tool, status, actual_usd, asset_ids, updated_at)
		VALUES ('mc_old', '2026-11-29T10:00:00.000Z', '2026-11-29', 'design', 'design_generate', 'done', 0.5, '["ast_x"]', '2026-11-29T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"migrations/0002_project_tags.sql", "migrations/0003_kit.sql"} {
		up, err := fs.ReadFile(migrations, f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(up)); err != nil {
			t.Fatal(err)
		}
	}
	st := &store{db: db}
	rows, err := st.recent(context.Background(), 10, match{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	if c := rows[0]; c.ID != "mc_old" || c.Project != "" || c.Kit != "" || len(c.Tags) != 0 || c.Tags == nil || *c.ActualUSD != 0.5 || c.AssetIDs[0] != "ast_x" {
		t.Fatalf("old row: %+v", c)
	}
	g, err := st.byProject(context.Background(), match{})
	if err != nil || len(g) != 1 || g[0].Key != "" || g[0].USD != 0.5 {
		t.Fatalf("an old row counts under no project: %+v %v", g, err)
	}
}
