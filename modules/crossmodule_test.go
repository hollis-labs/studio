package modules_test

import (
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/studio/modules/media"
	"github.com/hollis-labs/studio/modules/projects"
	"github.com/hollis-labs/surface/module/moduletest"
)

const studioModules = "github.com/hollis-labs/studio/modules/"

// siblings lists, for every non-test Go file under root, its imports of another Studio module.
// Modules talk through commands and routes, never through each other's code.
func siblings(t *testing.T, root string) []string {
	t.Helper()
	var bad []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "web" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); strings.HasPrefix(p, studioModules) {
				bad = append(bad, filepath.ToSlash(path)+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad
}

func TestModulesDoNotImportEachOther(t *testing.T) {
	for _, b := range siblings(t, ".") {
		t.Errorf("%s: a module reaches another through its commands (h.RunCommand) or routes, not its code", b)
	}
}

func TestSiblingCheckFindsAViolation(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(filepath.Join(dir, "x", "x.go"), "package x\n\nimport _ \""+studioModules+"media\"\n"); err != nil {
		t.Fatal(err)
	}
	if bad := siblings(t, dir); len(bad) != 1 {
		t.Fatalf("got %v, want the sibling import reported", bad)
	}
}

// The projects and media modules wired as the app wires them: each reaches the other only by
// running its commands. A call made with no suite to reach (the endpoint is a closed port) is
// still recorded under the current project with its tags, and the project reads its spend and
// what its calls made from the ledger through media.spend.
func TestProjectsAndMediaThroughCommands(t *testing.T) {
	ctx := context.Background()
	pm, mm := projects.New(), media.New()
	ph, mh := moduletest.Start(t, pm), moduletest.Start(t, mm)
	for _, id := range []string{"projects.current", "projects.get"} {
		mh.OnCommand(id, func(ctx context.Context, args map[string]any) (any, error) { return ph.RunCommand(ctx, id, args) })
	}
	ph.OnCommand("media.spend", func(ctx context.Context, args map[string]any) (any, error) {
		return mh.RunCommand(ctx, "media.spend", args)
	})
	for _, k := range []string{"design_url", "audio_url"} {
		if err := mh.Settings.Set(ctx, k, "http://127.0.0.1:1/suite"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ph.Tool("projects_create", `{"name":"Glitch / Channel 404","tags":["glitch","video"]}`); err != nil {
		t.Fatal(err)
	}
	if _, err := ph.Tool("projects_activate", `{"slug":"glitch-channel-404"}`); err != nil {
		t.Fatal(err)
	}
	// The suite is not there: the call fails, nothing is charged, and the row says the project.
	if _, err := mh.Tool("media_sfx", `{"prompt":"static burst","tags":["sandbox"]}`); err == nil {
		t.Fatal("a call to a closed port fails")
	}
	out, err := mh.RunCommand(ctx, "media.spend", map[string]any{"since": "all", "limit": 5})
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Recent []struct {
			Status, Project string
			Tags            []string
		}
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, &s); err != nil || len(s.Recent) != 1 {
		t.Fatalf("%s %v", b, err)
	}
	if r := s.Recent[0]; r.Status != "failed" || r.Project != "glitch-channel-404" || strings.Join(r.Tags, ",") != "glitch,video,sandbox" {
		t.Fatalf("ledger row %+v", r)
	}
	// A finished call, as the ledger keeps one, reaches the project's spend and assets.
	if _, err := mh.Store().Exec(`INSERT INTO calls (id, created_at, day, suite, tool, provider, status, estimate_usd, actual_usd, asset_ids, project, tags, updated_at)
		VALUES ('mc_x', strftime('%Y-%m-%dT%H:%M:%fZ','now'), date('now'), 'design', 'design_generate', 'retro-diffusion', 'done', 0.03, 0.03, '["ast_1"]', 'glitch-channel-404', '["glitch","video"]', strftime('%Y-%m-%dT%H:%M:%fZ','now'))`); err != nil {
		t.Fatal(err)
	}
	got, err := ph.Tool("projects_get", `{"slug":"glitch-channel-404"}`)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Spend *struct {
			TodayUSD   float64                     `json:"today_usd"`
			AllUSD     float64                     `json:"all_usd"`
			ByProvider []struct{ Provider string } `json:"by_provider"`
			ByTag      []struct{ Key string }      `json:"by_tag"`
		}
		Assets []struct {
			Suite   string
			AssetID string `json:"asset_id"`
			Made    bool
		}
	}
	b, _ = json.Marshal(got)
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if d.Spend == nil || d.Spend.AllUSD != 0.03 || d.Spend.TodayUSD != 0.03 || len(d.Spend.ByProvider) != 1 || len(d.Spend.ByTag) != 2 {
		t.Fatalf("spend through media.spend: %s", b)
	}
	if len(d.Assets) != 1 || d.Assets[0].AssetID != "ast_1" || !d.Assets[0].Made {
		t.Fatalf("assets made under it: %s", b)
	}
	of, err := ph.RunCommand(ctx, "projects.of_asset", map[string]any{"suite": "design", "asset_id": "ast_1"})
	b, _ = json.Marshal(of)
	if err != nil || !strings.Contains(string(b), `"slug":"glitch-channel-404"`) || !strings.Contains(string(b), `"made":true`) {
		t.Fatalf("of_asset: %s %v", b, err)
	}
}
