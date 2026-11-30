package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run runs scripts/install-agent with SURFACE_AGENTS_DIR set to agents: always a temp dir.
func run(t *testing.T, agents string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(filepath.Join("..", "scripts", "install-agent"), args...) //nolint:gosec // the repo's own script
	cmd.Env = append(os.Environ(), "SURFACE_AGENTS_DIR="+agents, "HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func seat(t *testing.T) (agents, dir string) {
	t.Helper()
	agents = t.TempDir()
	dir = filepath.Join(agents, "studio")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"agent.md": "---\nname: studio\n---\nthe starter\n", "host.yaml": "kind: embedded\n", ".mcp.json": "{}\n", "agent-key": "secret\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return agents, dir
}

func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // the test's temp dir
		out[e.Name()] = string(b)
	}
	return out
}

func TestDryRunChangesNothing(t *testing.T) {
	agents, dir := seat(t)
	before := files(t, dir)
	out, err := run(t, agents, "--dry-run")
	if err != nil || !strings.Contains(out, "dry run") || !strings.Contains(out, "back up") {
		t.Fatalf("%v: %s", err, out)
	}
	after := files(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files %v", after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s changed", k)
		}
	}
}

func TestInstallBacksUpAndIsIdempotent(t *testing.T) {
	agents, dir := seat(t)
	want, _ := os.ReadFile(filepath.Join("studio", "agent.md"))
	out, err := run(t, agents)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := files(t, dir)
	if got["agent.md"] != string(want) {
		t.Fatal("agent.md not installed")
	}
	if got["host.yaml"] != "kind: embedded\n" || got[".mcp.json"] != "{}\n" || got["agent-key"] != "secret\n" {
		t.Fatalf("an app-owned file changed: %v", got)
	}
	var baks []string
	for name, body := range got {
		if strings.HasPrefix(name, "agent.md.") && strings.HasSuffix(name, ".bak") {
			baks = append(baks, name)
			if !strings.Contains(body, "the starter") {
				t.Fatalf("backup %s holds %q", name, body)
			}
		}
	}
	if len(baks) != 1 || len(got) != 5 {
		t.Fatalf("files %v", got)
	}
	// Again: already current, nothing changes and no second backup.
	out, err = run(t, agents)
	if err != nil || !strings.Contains(out, "already current") || len(files(t, dir)) != 5 {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestRefusesAMissingSeat(t *testing.T) {
	agents := t.TempDir()
	out, err := run(t, agents)
	if err == nil || !strings.Contains(out, "does not exist") {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(agents, "studio")); err == nil {
		t.Fatal("it created the seat directory")
	}
}
