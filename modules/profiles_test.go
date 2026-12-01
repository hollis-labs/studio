package modules_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hollis-labs/libs/agent/agentdir"
	"github.com/hollis-labs/nanite/agent/authored"
)

// standInHost is the host.yaml a profile is checked beside, as Surface's profile loader does
// (core/internal/agent/profile): the app's seat supplies the real one.
const standInHost = "kind: embedded\nlifetime: application\napplication_id: studio-profile-check\nruntime:\n  provider: anthropic\npermissions:\n  mode: default\n"

// appOwned are files a module profile may not carry: the app owns them.
var appOwned = []string{"host.yaml", ".mcp.json", "permissions.yaml", "providers.yaml", "identity.yaml"}

// checkAgentDir copies an agent directory's files beside a stand-in host.yaml and loads it
// the way the app will: libs agentdir, then Nanite's authored validators for variants and
// tool packages. It returns the skill names.
func checkAgentDir(t *testing.T, src string) []string {
	t.Helper()
	dir := withHost(t, src)
	snap, err := agentdir.Load(dir)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	if snap.Definition.Name == "" || strings.TrimSpace(snap.Definition.Description) == "" {
		t.Fatalf("%s: agent.md needs a name and a description", src)
	}
	if _, err := authored.LoadVariants(dir); err != nil {
		t.Fatalf("%s: variants: %v", src, err)
	}
	if _, err := authored.LoadTools(dir); err != nil {
		t.Fatalf("%s: tools: %v", src, err)
	}
	var skills []string
	for _, s := range snap.Skills {
		skills = append(skills, s.Name)
	}
	return skills
}

// Every module profile here loads as the app will load it, and carries nothing the app owns.
func TestModuleProfilesLoad(t *testing.T) {
	dirs, _ := filepath.Glob("*/profile")
	for _, want := range []string{"assets/profile", "bench/profile", "create/profile", "stage/profile"} {
		if !slices.Contains(dirs, want) {
			t.Fatalf("profiles %v, want %s", dirs, want)
		}
	}
	for _, d := range dirs {
		for _, f := range appOwned {
			if _, err := os.Stat(filepath.Join(d, f)); err == nil {
				t.Errorf("%s carries %s: the app owns it", d, f)
			}
		}
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			switch e.Name() {
			case "agent.md", "context", "skills", "variants", "tools", "steering.json", "evals", "README.md":
			default:
				t.Errorf("%s/%s is not part of a profile", d, e.Name())
			}
		}
		skills := checkAgentDir(t, d)
		t.Logf("%s: skills %v", d, skills)
	}
}

// Studio's own app agent definition (agent/studio, installed by scripts/install-agent) loads too.
func TestAppAgentDefinitionLoads(t *testing.T) {
	checkAgentDir(t, filepath.Join("..", "agent", "studio"))
}

// The Component Workbench's design reviewer loads with its two context files, and its
// instructions keep it to proposing: it never edits Surface or Studio.
func TestBenchProfileIsTheDesignReviewer(t *testing.T) {
	d := filepath.Join("bench", "profile")
	checkAgentDir(t, d)
	snap, err := agentdir.Load(withHost(t, d))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Definition.Name != "design-reviewer" {
		t.Fatalf("name %q", snap.Definition.Name)
	}
	for _, f := range []string{"context/workbench.md", "context/taste.md"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Error(err)
		}
	}
	body, _ := os.ReadFile(filepath.Join(d, "agent.md")) //nolint:gosec // the repo's own profile
	for _, want := range []string{"bench_source", "bench_mark", "bench_export", "never edit Surface or Studio files"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("agent.md does not say %q", want)
		}
	}
}

// Stage's director loads with its two context files (Studio's views, the step vocabulary), and its
// instructions keep it inside the disposable instance and its api steps to seeding.
func TestStageProfileIsTheDirector(t *testing.T) {
	d := filepath.Join("stage", "profile")
	checkAgentDir(t, d)
	snap, err := agentdir.Load(withHost(t, d))
	if err != nil {
		t.Fatal(err)
	}
	if snap.Definition.Name != "director" {
		t.Fatalf("name %q", snap.Definition.Name)
	}
	for _, f := range []string{"context/views.md", "context/steps.md"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Error(err)
		}
	}
	body, _ := os.ReadFile(filepath.Join(d, "agent.md")) //nolint:gosec // the repo's own profile
	for _, want := range []string{"stage_save", "stage_run", "stage_open", "20 to 60 seconds", "only seed data", "never record anything outside it", "Never click Generate"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("agent.md does not say %q", want)
		}
	}
	views, _ := os.ReadFile(filepath.Join(d, "context", "views.md")) //nolint:gosec // the repo's own profile
	for _, id := range []string{"`create`", "`projects`", "`assets`", "`stage`", "`surface.gallery`"} {
		if !strings.Contains(string(views), id) {
			t.Errorf("context/views.md does not list %s", id)
		}
	}
}

// withHost copies a profile beside the stand-in host.yaml, as checkAgentDir does, for a load
// whose snapshot the test reads.
func withHost(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		b, err := os.ReadFile(p) //nolint:gosec // G304: the repo's own profile files
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host.yaml"), []byte(standInHost), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
