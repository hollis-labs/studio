package stage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

// start is the module, started on a test host, with its throwaway directories in the test's.
func start(t *testing.T) (*mod, *moduletest.Host) {
	t.Helper()
	m := New().(*mod)
	m.tmpRoot = t.TempDir()
	m.noRealHome = true
	return m, moduletest.Start(t, m)
}

// finishedRun puts a finished run in the store with its files.
func finishedRun(t *testing.T, m *mod, at time.Time, files map[string]string) Run {
	t.Helper()
	ctx := context.Background()
	r, err := m.st.createRun(ctx, "", Snapshot{Title: "t", Width: 1280, Steps: []Step{{Op: "wait", MS: 1}}}, "owner", at)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(m.runsDir(), r.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.Status, r.FinishedAt, r.VideoRel, r.StepsRel = statusDone, ts(at), videoFile, stepsFile
	if err := m.st.finish(ctx, r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestManifest(t *testing.T) {
	m, h := start(t)
	man := h.Manifest()
	if man.ID != "stage" || len(man.Views) != 1 || man.Views[0].ID != "stage" || !man.Views[0].Menu || man.Views[0].Render.Entry != "stage/main" {
		t.Fatalf("manifest %+v", man.Views)
	}
	if man.Store == nil || man.Profile == nil || len(man.Slots) != 1 {
		t.Fatal("store, profile and slot")
	}
	keys := map[string]module.Setting{}
	for _, s := range man.Settings {
		keys[s.Key] = s
	}
	for _, k := range []string{"chrome_path", "ffmpeg_path", "keep_runs"} {
		if s, ok := keys[k]; !ok || !s.Owner {
			t.Errorf("setting %s: present and the owner's", k)
		}
	}
	if keys["keep_runs"].Default != defaultKeepRuns || keys["ffmpeg_path"].Default != "ffmpeg" {
		t.Fatal("defaults")
	}
	for _, bad := range []any{0, 1001, "ten", 2.5e9} {
		if validKeep(bad) == nil {
			t.Errorf("keep_runs %v is refused", bad)
		}
	}
	if validKeep(50) != nil || validKeep(float64(1)) != nil {
		t.Fatal("keep_runs 50 and 1")
	}
	if m.ffmpegPath() != "ffmpeg" {
		t.Fatal(m.ffmpegPath())
	}
}

// Every tool has its level, a JSON Schema object for input, and a description.
func TestToolLevelsAndSchemas(t *testing.T) {
	_, h := start(t)
	want := map[string]module.Level{
		"stage_scenarios": module.LevelRead, "stage_runs": module.LevelRead,
		"stage_save": module.LevelWrite, "stage_run": module.LevelAct, "stage_open": module.LevelAct,
	}
	tools := h.Manifest().Tools
	if len(tools) != len(want) {
		t.Fatalf("%d tools", len(tools))
	}
	for _, tl := range tools {
		lvl, ok := want[tl.Name]
		if !ok || tl.Level != lvl {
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
				t.Errorf("%s requires %s it does not describe", tl.Name, r)
			}
		}
		if tl.Description == "" || tl.Run == nil || tl.Describe == nil {
			t.Errorf("%s needs a description, a Describe and a Run", tl.Name)
		}
	}
}

func TestSaveListAndTools(t *testing.T) {
	m, h := start(t)
	// stage_save refuses bad steps, naming them.
	_, err := h.Tool("stage_save", `{"title":"x","steps":[{"op":"wait","ms":1},{"op":"api","method":"POST","path":"/api/m/media/run"}]}`)
	if err == nil || !strings.Contains(err.Error(), "step 2 (path): refused") {
		t.Fatalf("save: %v", err)
	}
	out, err := h.Tool("stage_save", `{"title":"Demo","description":"d","width":390,"steps":[{"op":"open","view":"create"},{"op":"wait","ms":500}]}`)
	if err != nil {
		t.Fatal(err)
	}
	sc := out.(map[string]any)["scenario"].(Scenario)
	if sc.CreatedBy != "agent" || sc.Width != 390 || len(sc.Steps) != 2 || !scenarioIDRe.MatchString(sc.ID) {
		t.Fatalf("saved %+v", sc)
	}
	// Update in place by id.
	if _, err := h.Tool("stage_save", `{"id":"`+sc.ID+`","title":"Demo 2","steps":[{"op":"wait","ms":2}]}`); err != nil {
		t.Fatal(err)
	}
	got, _ := m.st.scenario(context.Background(), sc.ID)
	if got.Title != "Demo 2" || got.Width != 1280 || len(got.Steps) != 1 || got.CreatedBy != "agent" {
		t.Fatalf("updated %+v", got)
	}
	if _, err := h.Tool("stage_save", `{"id":"sc_nothere1","title":"x","steps":[{"op":"wait","ms":2}]}`); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	list, err := h.Tool("stage_scenarios", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(list)
	if !strings.Contains(string(b), `"title":"Demo 2"`) || !strings.Contains(string(b), `"id":"example:tour-of-create"`) {
		t.Fatalf("scenarios %s", b)
	}
	ex, err := h.Tool("stage_scenarios", `{"id":"example:projects-on-a-phone"}`)
	if err != nil || ex.(Example).Width != 390 {
		t.Fatalf("example: %v %v", ex, err)
	}
	// The routes: list, validate, save through the page, delete.
	code, body := h.Do("GET", "/scenarios", "")
	if code != 200 || !strings.Contains(body, `"examples"`) {
		t.Fatalf("%d %s", code, body)
	}
	code, body = h.Do("POST", "/validate", `{"title":"x","width":1280,"steps":[{"op":"wait","ms":1},{"op":"click"}]}`)
	var v Validation
	_ = json.Unmarshal([]byte(body), &v)
	if code != 200 || v.OK || len(v.Errors) != 1 || v.Errors[0].Step != 2 {
		t.Fatalf("validate %d %s", code, body)
	}
	code, body = h.Do("POST", "/validate", `{"steps":[{"op":"wait","ms":1000}]}`)
	_ = json.Unmarshal([]byte(body), &v)
	if !v.OK || v.Count != 1 || v.EstimateMS != 1000+endHoldMS {
		t.Fatalf("validate ok %s", body)
	}
	code, body = h.Do("POST", "/scenarios", `{"title":"Owner's","steps":[{"op":"wait","ms":1}]}`)
	if code != 200 || !strings.Contains(body, `"created_by":"owner"`) {
		t.Fatalf("save route %d %s", code, body)
	}
	code, body = h.Do("POST", "/scenarios", `{"title":"Bad","steps":[{"op":"zoom"}]}`)
	if code != 422 || !strings.Contains(body, `"errors"`) {
		t.Fatalf("bad save route %d %s", code, body)
	}
	if code, _ := h.Do("DELETE", "/scenario/"+sc.ID, ""); code != 200 {
		t.Fatal(code)
	}
	if code, _ := h.Do("DELETE", "/scenario/"+sc.ID, ""); code != 404 {
		t.Fatal(code)
	}
	if code, _ := h.Do("POST", "/run", `{"scenario_id":"sc_nothere1"}`); code != 404 {
		t.Fatal(code)
	}
	if _, err := h.Tool("stage_open", `{"run_id":"run_nothere1"}`); err == nil || !strings.Contains(err.Error(), "no video") {
		t.Fatalf("open: %v", err)
	}
}

// The file route serves the three names inside the run's directory and nothing else: not a
// traversal, not a symlink out of the directory, not an unknown name or run.
func TestFileRouteContainment(t *testing.T) {
	m, h := start(t)
	r := finishedRun(t, m, time.Now(), map[string]string{videoFile: "0123456789", stepsFile: `{"steps":[]}`, posterFile: "\x89PNG"})
	code, body := h.Do("GET", "/run/"+r.ID+"/steps", "")
	if code != 200 || body != `{"steps":[]}` {
		t.Fatalf("steps %d %q", code, body)
	}
	// Range, type and nosniff on the video.
	req := httptest.NewRequest("GET", "/api/m/stage/run/"+r.ID+"/video", nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "2345" || rec.Header().Get("Content-Type") != "video/mp4" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("range %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	req = httptest.NewRequest("GET", "/api/m/stage/run/"+r.ID+"/video?download=1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("download")
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	notFound := func(path string) {
		t.Helper()
		// 404, or the mux's redirect to a cleaned path: never the file.
		if code, body := h.Do("GET", path, ""); (code != 404 && code != 307 && code != 301) || strings.Contains(body, "secret") {
			t.Errorf("%s: %d %q", path, code, body)
		}
	}
	notFound("/run/" + r.ID + "/secret")
	notFound("/run/" + r.ID + "/video.mp4")
	notFound("/run/" + r.ID + "/..")
	notFound("/run/" + r.ID + "/%2e%2e")
	notFound("/run/..%2f..%2fx/video")
	notFound("/run/run_nothere99/video")
	notFound("/run/" + strings.ToUpper(r.ID) + "/video")
	// A symlinked file pointing out of the run's directory.
	r2 := finishedRun(t, m, time.Now(), nil)
	if err := os.Symlink(secret, filepath.Join(m.runsDir(), r2.ID, videoFile)); err != nil {
		t.Fatal(err)
	}
	notFound("/run/" + r2.ID + "/video")
	// A run directory that is a symlink out of the runs directory.
	r3 := finishedRun(t, m, time.Now(), nil)
	dir3 := filepath.Join(m.runsDir(), r3.ID)
	_ = os.RemoveAll(dir3)
	if err := os.WriteFile(filepath.Join(outside, stepsFile), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir3); err != nil {
		t.Fatal(err)
	}
	notFound("/run/" + r3.ID + "/steps")
	// A directory where a file should be.
	r4 := finishedRun(t, m, time.Now(), nil)
	_ = os.Mkdir(filepath.Join(m.runsDir(), r4.ID, posterFile), 0o750)
	notFound("/run/" + r4.ID + "/poster")
	// A symlink inside the run's directory, to a file inside it, is fine.
	r5 := finishedRun(t, m, time.Now(), map[string]string{"real.json": `{"ok":1}`})
	if err := os.Symlink("real.json", filepath.Join(m.runsDir(), r5.ID, stepsFile)); err != nil {
		t.Fatal(err)
	}
	if code, body := h.Do("GET", "/run/"+r5.ID+"/steps", ""); code != 200 || body != `{"ok":1}` {
		t.Fatalf("inside symlink %d %q", code, body)
	}
}

// Open in Viewer: the video as a path in the home place, with viewer.open; a data dir outside
// the home is refused.
func TestOpenInViewer(t *testing.T) {
	m, h := start(t)
	r := finishedRun(t, m, time.Now(), map[string]string{videoFile: "mp4"})
	var got map[string]any
	h.OnCommand("viewer.open", func(_ context.Context, args map[string]any) (any, error) {
		got = args
		return map[string]any{"id": "w1"}, nil
	})
	t.Setenv("HOME", t.TempDir())
	if _, err := h.Tool("stage_open", `{"run_id":"`+r.ID+`"}`); err == nil || !strings.Contains(err.Error(), "outside your home directory") {
		t.Fatalf("outside home: %v", err)
	}
	t.Setenv("HOME", filepath.Dir(filepath.Dir(m.runsDir())))
	out, err := h.Tool("stage_open", `{"run_id":"`+r.ID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(m.runsDir())), "runs", r.ID, videoFile))
	if got["place"] != "home" || got["path"] != want || out.(map[string]any)["ref"] != "viewer:home:"+want {
		t.Fatalf("viewer.open %v, out %v, want path %s", got, out, want)
	}
	if code, body := h.Do("POST", "/run/"+r.ID+"/open", ""); code != 200 || !strings.Contains(body, `"place":"home"`) {
		t.Fatalf("open route %d %s", code, body)
	}
}

// Retention keeps the newest keep_runs finished runs, deletes the rest with their files (only
// inside the runs directory), and never touches a queued or running run.
func TestRetention(t *testing.T) {
	m, h := start(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var all []Run
	for i := range 5 {
		all = append(all, finishedRun(t, m, t0.Add(time.Duration(i)*time.Minute), map[string]string{videoFile: "v"}))
	}
	queued, err := m.st.createRun(ctx, "", Snapshot{Title: "q", Width: 1280}, "owner", t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	// The oldest's directory is a symlink to a directory outside: not followed, not deleted.
	outside := t.TempDir()
	keepMe := filepath.Join(outside, "keep.txt")
	_ = os.WriteFile(keepMe, []byte("x"), 0o600)
	oldest := filepath.Join(m.runsDir(), all[0].ID)
	_ = os.RemoveAll(oldest)
	if err := os.Symlink(outside, oldest); err != nil {
		t.Fatal(err)
	}
	if err := h.Settings.Set(ctx, "keep_runs", 2); err != nil {
		t.Fatal(err)
	}
	m.prune(ctx)
	left, _ := m.st.runs(ctx, "", 100)
	ids := map[string]bool{}
	for _, r := range left {
		ids[r.ID] = true
	}
	if !ids[all[3].ID] || !ids[all[4].ID] || !ids[queued.ID] || ids[all[1].ID] || ids[all[2].ID] {
		t.Fatalf("left %v", ids)
	}
	if !ids[all[0].ID] {
		t.Fatal("the run whose directory could not be deleted safely keeps its row")
	}
	for _, r := range all[1:3] {
		if _, err := os.Stat(filepath.Join(m.runsDir(), r.ID)); !os.IsNotExist(err) {
			t.Errorf("%s's directory is still there", r.ID)
		}
	}
	if _, err := os.Stat(keepMe); err != nil {
		t.Fatal("a file outside the runs directory was deleted")
	}
	if err := m.removeRunDir("../x"); err == nil {
		t.Fatal("a bad id is refused")
	}
}

// removeTmp deletes only a directory this module made in its temp root.
func TestRemoveTmpOnlyItsOwn(t *testing.T) {
	m, _ := start(t)
	mine, err := os.MkdirTemp(m.tmpRoot, tmpPrefix+"run_x-")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(m.tmpRoot, "someone-else")
	deeper := filepath.Join(mine, tmpPrefix+"nested")
	elsewhere := filepath.Join(t.TempDir(), tmpPrefix+"x")
	for _, d := range []string{other, deeper, elsewhere} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(m.tmpRoot, tmpPrefix+"link")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{other, elsewhere, deeper, link, m.tmpRoot, ""} {
		m.removeTmp(d)
	}
	for _, d := range []string{other, elsewhere, deeper} {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("%s was removed", d)
		}
	}
	m.removeTmp(mine)
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatal("its own was not removed")
	}
}

// A run left playing by a stopped process fails at the next start, and its throwaway directory goes.
func TestRecoverRuns(t *testing.T) {
	m, _ := start(t)
	// Start recovers before the runner starts; stop it here so it cannot pick up the queued run first.
	m.r.shutdown()
	ctx := context.Background()
	r, _ := m.st.createRun(ctx, "", Snapshot{Title: "x", Width: 1280}, "owner", time.Now())
	tmp, _ := os.MkdirTemp(m.tmpRoot, tmpPrefix+r.ID+"-")
	if err := m.st.markRunning(ctx, r.ID, tmp, time.Now()); err != nil {
		t.Fatal(err)
	}
	m.recoverRuns(ctx)
	got, _ := m.st.run(ctx, r.ID)
	if got.Status != statusFailed || !strings.Contains(got.Error, "Studio stopped") {
		t.Fatalf("run %+v", got)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("tmp left")
	}
}

// Stopping a process stops its whole group (a child it started too), and only that group.
func TestStopKillsTheGroup(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap "" TERM; sleep 60 & echo $!; wait`)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p, err := startProc("sh", cmd)
	if err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, _ := strconv.Atoi(strings.TrimSpace(line))
	if child == 0 || !groupAlive(p.pid()) {
		t.Fatalf("child %q, group alive %v", line, groupAlive(p.pid()))
	}
	start := time.Now()
	p.stop(300 * time.Millisecond) // the shell ignores TERM: the group is killed after the grace
	if time.Since(start) > 5*time.Second || !p.exited() {
		t.Fatal("not stopped")
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(child, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("the child %d outlived its group", child)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if groupAlive(p.pid()) {
		t.Fatal("group alive")
	}
	// Never a group that is not one of its own.
	if signalGroup(1, true) == nil || signalGroup(0, true) == nil || signalGroup(syscall.Getpgrp(), false) == nil {
		t.Fatal("signalGroup must refuse pgid 0, 1 and this process's own")
	}
}

func TestIsolatedEnv(t *testing.T) {
	env := isolatedEnv([]string{"PATH=/bin", "HOME=/x/owner", "STUDIO_DATA_DIR=/live", "SURFACE_AGENT_CONFIG=/c", "WARDENTOKEN_FILE=/w", "TETHERLINK_KEY=k", "XDG_CONFIG_HOME=/x/owner/.config", "HOMEBREW=1"},
		"/tmp/h", "STUDIO_ADDR=127.0.0.1:1")
	got := strings.Join(env, " ")
	for _, gone := range []string{"/live", "/c", "/w", "TETHERLINK_KEY", "HOME=/x/owner", "/x/owner/.config"} {
		if strings.Contains(got, gone) {
			t.Errorf("%s left in %s", gone, got)
		}
	}
	for _, kept := range []string{"PATH=/bin", "HOMEBREW=1", "HOME=/tmp/h", "XDG_CONFIG_HOME=/tmp/h/.config", "STUDIO_ADDR=127.0.0.1:1"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%s missing from %s", kept, got)
		}
	}
}

// A disposable Studio never inherits the live Warden configuration (STUDIO_WARDEN_URL and
// STUDIO_WARDEN_CREDENTIAL, a rotate-on-use parent credential): the process Stage starts gets
// neither, while it does get its own HOME (the positive control that the env was captured).
func TestDisposableInstanceGetsNoWardenCredential(t *testing.T) {
	t.Setenv("STUDIO_WARDEN_URL", "http://127.0.0.1:1/warden-sentinel")
	t.Setenv("STUDIO_WARDEN_CREDENTIAL", "/sentinel/warden.token")
	for _, kv := range isolatedEnv(os.Environ(), "/tmp/h") {
		if strings.HasPrefix(kv, "STUDIO_WARDEN_") || strings.Contains(kv, "sentinel") {
			t.Fatalf("isolatedEnv kept %s", kv)
		}
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "studio")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nenv >\"$(dirname \"$0\")/child.env\"\nexit 3\n"), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	if _, err := startInstance(context.Background(), exe, dir, 10*time.Second); err == nil {
		t.Fatal("the fake instance was taken for healthy")
	}
	got, err := os.ReadFile(filepath.Join(dir, "child.env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "HOME="+filepath.Join(dir, "home")+"\n") {
		t.Fatalf("not the child's env:\n%s", got)
	}
	for _, line := range strings.Split(string(got), "\n") {
		if strings.HasPrefix(line, "STUDIO_WARDEN_") || strings.Contains(line, "sentinel") {
			t.Fatalf("the disposable instance inherited %s", line)
		}
	}
}

// A disposable instance that dies at start is reported with what it said, and its group stopped.
func TestStartInstanceThatExits(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "studio")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho \"home is $HOME, data is $STUDIO_DATA_DIR\"\nexit 3\n"), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	_, err := startInstance(context.Background(), exe, dir, 10*time.Second)
	if err == nil || !strings.Contains(err.Error(), "exited before it was healthy") || !strings.Contains(err.Error(), "home is "+filepath.Join(dir, "home")) {
		t.Fatalf("err %v", err)
	}
}

// fakeIdentity is a disposable instance's sign-in routes: /api/setup says whether setup is
// open (404 for a binary without sign-in), /api/login takes stage and the password the fake
// CLI was given (root/got-password) and sets a session.
func fakeIdentity(t *testing.T, root string, withSignIn bool) *httptest.Server {
	mux := http.NewServeMux()
	if withSignIn {
		mux.HandleFunc("GET /api/setup", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"setup_required":true,"setup_over_http":false}`))
		})
		mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Username, Password string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			got, _ := os.ReadFile(filepath.Join(root, "got-password"))
			if in.Username != "stage" || in.Password == "" || in.Password != strings.TrimSpace(string(got)) || r.Header.Get("X-Requested-With") == "" || r.Header.Get("Origin") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "studio_session", Value: "sess", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// fakeCLI is a stand-in binary for `identity setup` and `identity key create`: it records what it
// was given in root and writes the key where --out says.
const fakeCLI = `#!/bin/sh
echo "$HOME $STUDIO_DATA_DIR $*" >> "$ROOT/calls"
case "$1 $2" in
"identity setup") read -r pw; printf '%s\n' "$pw" > "$ROOT/got-password"; echo "owner stage created" ;;
"identity key")
  while [ $# -gt 0 ]; do [ "$1" = "--out" ] && out="$2"; shift; done
  echo "key_fake" > "$out"; echo "cred_1" ;;
*) sleep 60 ;;
esac
`

// signIn makes the owner and the key with the instance's own env, then a session; a binary
// without sign-in fails clearly, and one that never answers is stopped, not waited on.
func TestSignIn(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "studio")
	if err := os.WriteFile(exe, []byte(fakeCLI), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	env := isolatedEnv(os.Environ(), filepath.Join(root, "home"), "STUDIO_DATA_DIR="+filepath.Join(root, "data"), "ROOT="+root)

	srv := fakeIdentity(t, root, true)
	cred, err := signIn(context.Background(), exe, srv.URL, env, root, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if cred.Key != "key_fake" || cred.Session == nil || cred.Session.Value != "sess" {
		t.Fatalf("cred %+v", cred)
	}
	calls, _ := os.ReadFile(filepath.Join(root, "calls"))
	want := filepath.Join(root, "home") + " " + filepath.Join(root, "data") + " identity "
	for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		if !strings.HasPrefix(line, want) {
			t.Errorf("not the instance's env: %q", line)
		}
	}
	if !strings.Contains(string(calls), "identity setup --username stage") || !strings.Contains(string(calls), "--scope studio.read --scope studio.use") || strings.Contains(string(calls), "*") {
		t.Errorf("calls %s", calls)
	}
	if fi, err := os.Stat(filepath.Join(root, "auth")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("auth dir %v %v", fi, err)
	}

	// A binary without sign-in: no /api/setup.
	old := fakeIdentity(t, root, false)
	if _, err := signIn(context.Background(), exe, old.URL, env, root, 10*time.Second); err == nil || !strings.Contains(err.Error(), "predates auth: identity") {
		t.Fatalf("old binary: %v", err)
	}
	// A binary that does not know the command and keeps running: stopped at the timeout.
	stuck := filepath.Join(root, "stuck")
	if err := os.WriteFile(stuck, []byte("#!/bin/sh\nsleep 60\n"), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}
	began := time.Now()
	if _, err := signIn(context.Background(), stuck, srv.URL, env, root, time.Second); err == nil || !strings.Contains(err.Error(), "studio identity setup did not finish") {
		t.Fatalf("stuck: %v", err)
	}
	if d := time.Since(began); d > 8*time.Second {
		t.Fatalf("waited %s on a stuck command", d)
	}
}

// fakeStudio is a stand-in for the disposable instance: the routes a run uses, and a page with
// one desk window. ignore lists settings it will not take (to check the run refuses to record).
type fakeStudio struct {
	mu       sync.Mutex
	settings map[string]any
	set      map[string]bool
	ignore   map[string]bool
	calls    []string
	// noSession: the instance gives the runner a session the page does not take.
	noSession bool
}

// The fake's credentials: its /api answers only the key, and its page draws the desk only for
// the session (the sign-in otherwise), as Studio's do with auth: identity.
const (
	fakeKey     = "key_fake-runner"
	fakeSession = "fake-session"
)

const fakeSignIn = `<!doctype html><html><head><title>Fake Studio</title></head><body>
<h1>Sign in</h1><form><input name="username"><input type="password" name="password"><button>Sign in</button></form></body></html>`

const fakePage = `<!doctype html><html><head><title>Fake Studio</title></head><body style="margin:0;font:16px sans-serif">
<div data-layout="free">
<div data-window="w1" style="padding:20px">
  <h1>Demo window</h1>
  <label for="n">Name</label> <input id="n" style="width:200px">
  <button aria-label="Close" onclick="document.getElementById('out').textContent='closed'">x</button>
  <button onclick="document.getElementById('out').textContent='Saved '+document.getElementById('n').value">Save</button>
  <p id="out"></p>
  <div style="height:1800px;background:linear-gradient(#eee,#456)"></div>
  <p>Bottom line</p>
</div></div></body></html>`

func newFakeStudio(t *testing.T) (*fakeStudio, *httptest.Server) {
	f := &fakeStudio{settings: map[string]any{"media.design_url": "http://127.0.0.1:8110/design-suite", "media.audio_url": "http://127.0.0.1:8112/audio-suite", "chat.url": "http://127.0.0.1:8790", "chat.key_file": "/real/token"},
		set: map[string]bool{}, ignore: map[string]bool{}}
	mux := http.NewServeMux()
	j := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { j(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []settingEntry
		for k, v := range f.settings {
			out = append(out, settingEntry{FullKey: k, Value: v, Set: f.set[k]})
		}
		j(w, out)
	})
	mux.HandleFunc("PUT /api/settings/{key}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Value any }
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		defer f.mu.Unlock()
		k := r.PathValue("key")
		f.calls = append(f.calls, "PUT "+k+" "+r.Header.Get("Origin"))
		if !f.ignore[k] {
			f.settings[k], f.set[k] = in.Value, true
		}
		j(w, []any{})
	})
	mux.HandleFunc("GET /api/app", func(w http.ResponseWriter, _ *http.Request) {
		j(w, map[string]any{"views": []appView{{ID: "demo", Title: "Demo", Module: "demo", Menu: true}, {ID: "shell", Module: "terminal", Menu: true}}})
	})
	mux.HandleFunc("GET /api/desk", func(w http.ResponseWriter, _ *http.Request) {
		j(w, map[string]any{"wins": []map[string]string{{"id": "old"}}})
	})
	mux.HandleFunc("POST /api/desk/actions", func(w http.ResponseWriter, r *http.Request) {
		var a map[string]any
		_ = json.NewDecoder(r.Body).Decode(&a)
		f.mu.Lock()
		f.calls = append(f.calls, "desk "+a["type"].(string))
		f.mu.Unlock()
		j(w, map[string]any{"window": map[string]string{"id": "w1"}})
	})
	mux.HandleFunc("POST /api/m/demo/seed", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, "seed")
		f.mu.Unlock()
		j(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, err := r.Cookie("studio_session"); err != nil || c.Value != fakeSession {
			_, _ = w.Write([]byte(fakeSignIn))
			return
		}
		_, _ = w.Write([]byte(fakePage))
	})
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("Authorization") != "Bearer "+fakeKey {
			f.mu.Lock()
			f.calls = append(f.calls, "401 "+r.Method+" "+r.URL.Path)
			f.mu.Unlock()
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(guard)
	t.Cleanup(srv.Close)
	return f, srv
}

type fakeInstance struct {
	base    string
	session string
}

func (f fakeInstance) Base() string { return f.base }
func (fakeInstance) Stop()          {}
func (f fakeInstance) Credential() credential {
	return credential{Key: fakeKey, Session: &http.Cookie{Name: "studio_session", Value: f.session, HttpOnly: true, SameSite: http.SameSiteStrictMode}}
}

// recordingModule is the module with a fake disposable instance and the real Chrome and
// ffmpeg (skipped when either is missing). It keeps the browser each run started.
func recordingModule(t *testing.T) (*mod, *moduletest.Host, *fakeStudio, *[]*chrome) {
	t.Helper()
	needTool(t, "ffmpeg")
	if _, err := findChrome(""); err != nil {
		t.Skip(err)
	}
	m, h := start(t)
	f, srv := newFakeStudio(t)
	m.startInstance = func(context.Context, string) (instanceHandle, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.noSession {
			return fakeInstance{srv.URL, "not-the-session"}, nil
		}
		return fakeInstance{srv.URL, fakeSession}, nil
	}
	var browsers []*chrome
	var mu sync.Mutex
	m.startBrowser = func(ctx context.Context, root string, w, hh int) (browserHandle, error) {
		b, err := m.realBrowser(ctx, root, w, hh)
		if err == nil {
			mu.Lock()
			browsers = append(browsers, b.(*chrome))
			mu.Unlock()
		}
		return b, err
	}
	return m, h, f, &browsers
}

func awaitRun(t *testing.T, m *mod, id string, d time.Duration) Run {
	t.Helper()
	r, err := m.waitRun(context.Background(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	if !finished(r.Status) {
		t.Fatalf("run %s still %s after %s", id, r.Status, d)
	}
	return r
}

func reportOf(t *testing.T, m *mod, r Run) Report {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.runsDir(), r.ID, stepsFile))
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

func noLeftovers(t *testing.T, m *mod, browsers []*chrome) {
	t.Helper()
	entries, _ := os.ReadDir(m.tmpRoot)
	if len(entries) != 0 {
		t.Errorf("throwaway directories left: %v", entries)
	}
	for _, b := range browsers {
		if groupAlive(b.p.pid()) {
			t.Errorf("Chrome's group %d is still alive", b.p.pid())
		}
	}
}

// A whole run: every op played on a page in real Chrome, recorded by real ffmpeg; the
// instance's media endpoints set dead first; everything started is stopped; the throwaway
// directory goes.
func TestRunLifecycle(t *testing.T) {
	m, h, f, browsers := recordingModule(t)
	out, err := h.Tool("stage_run", `{"title":"Lifecycle","width":1280,"wait_seconds":90,"steps":[
		{"op":"api","method":"POST","path":"/api/m/demo/seed","body":{"x":1}},
		{"op":"open","view":"demo"},
		{"op":"caption","text":"Hello from Stage","ms":800},
		{"op":"type","label":"Name","text":"Ada"},
		{"op":"click","text":"Save"},
		{"op":"wait_text","text":"Saved Ada","timeout_ms":3000},
		{"op":"point","text":"Demo window"},
		{"op":"click","label":"Close"},
		{"op":"key","key":"Tab"},
		{"op":"scroll","to":"bottom"},
		{"op":"scroll","text":"Demo window"},
		{"op":"wait","ms":200}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	rv := out.(RunView)
	if rv.Status != statusDone || rv.Error != "" || rv.VideoURL == "" || rv.PosterURL == "" || rv.Report == nil {
		t.Fatalf("run %+v", rv)
	}
	rep := rv.Report
	if len(rep.Steps) != 12 || rep.StepsTotal != 12 || rep.FPS != 30 {
		t.Fatalf("report %+v", rep)
	}
	var last int64 = -1
	for _, s := range rep.Steps {
		if !s.OK || s.TMS < last || s.EndMS < s.TMS {
			t.Fatalf("step %+v", s)
		}
		last = s.TMS
	}
	// The video: H.264, 30 fps, as long as the run (the steps, the caption, the hold at the end).
	p := probe(t, filepath.Join(m.runsDir(), rv.ID, videoFile))
	if p.Codec != "h264" || p.Rate != "30/1" || p.PixFmt != "yuv420p" || p.Width != 1280 || p.Height != 800 {
		t.Fatalf("video %+v", p)
	}
	if want := float64(rv.DurationMS) / 1000; p.Duration < want-0.1 || p.Duration > want+0.1 || p.Duration*1000 < float64(rep.Steps[11].EndMS) {
		t.Fatalf("duration %.2f s, run %d ms, last step ended %d ms", p.Duration, rv.DurationMS, rep.Steps[11].EndMS)
	}
	f.mu.Lock()
	calls := strings.Join(f.calls, ",")
	settings := f.settings
	f.mu.Unlock()
	if settings["media.design_url"] != "http://127.0.0.1:1/design-suite" || settings["media.audio_url"] != "http://127.0.0.1:1/audio-suite" || settings["chat.key_file"] != "" {
		t.Fatalf("settings %v", settings)
	}
	// The settings went in before anything else, as the owner's page (Origin set) with the key;
	// the desk was cleared.
	if strings.Contains(calls, "401 ") || !strings.HasPrefix(calls, "PUT ") || !strings.Contains(calls, "PUT media.design_url http://127.0.0.1:") || !strings.Contains(calls, "desk open,desk focus") || strings.Index(calls, "desk close") > strings.Index(calls, "desk open") || !strings.Contains(calls, "seed") {
		t.Fatalf("calls %s", calls)
	}
	noLeftovers(t, m, *browsers)

	// A failing step fails the run, says which and why, and keeps the video so far.
	out, err = h.Tool("stage_run", `{"title":"Fails","steps":[{"op":"open","view":"demo"},{"op":"wait","ms":300},{"op":"click","text":"No such button"},{"op":"wait","ms":100}],"wait_seconds":90}`)
	if err != nil {
		t.Fatal(err)
	}
	rv = out.(RunView)
	if rv.Status != statusFailed || !strings.Contains(rv.Error, `step 3 (click): did not find the text "No such button" on the page`) || rv.VideoURL == "" {
		t.Fatalf("failed run %+v", rv.Run)
	}
	if rep := rv.Report; len(rep.Steps) != 3 || !rep.Steps[1].OK || rep.Steps[2].OK || rep.StepsTotal != 4 {
		t.Fatalf("failed report %+v", rep)
	}
	if p := probe(t, filepath.Join(m.runsDir(), rv.ID, videoFile)); p.Codec != "h264" || p.Duration < 0.5 {
		t.Fatalf("partial video %+v", p)
	}
	// An open of a view the instance does not have, or of a terminal it does: refused at the step.
	out, _ = h.Tool("stage_run", `{"title":"No view","steps":[{"op":"open","view":"nope"}],"wait_seconds":90}`)
	if rv = out.(RunView); rv.Status != statusFailed || !strings.Contains(rv.Error, `no view "nope" (the menu's views: demo, shell)`) {
		t.Fatalf("no view %+v", rv.Run)
	}
	out, _ = h.Tool("stage_run", `{"title":"Shell","steps":[{"op":"open","view":"shell"}],"wait_seconds":90}`)
	if rv = out.(RunView); rv.Status != statusFailed || !strings.Contains(rv.Error, "Stage does not open terminal") {
		t.Fatalf("shell %+v", rv.Run)
	}
	noLeftovers(t, m, *browsers)
}

// Cancel stops the playing run, keeps what it recorded, and a queued run behind it is cancelled
// before it starts.
func TestCancel(t *testing.T) {
	m, h, _, browsers := recordingModule(t)
	ctx := context.Background()
	steps := json.RawMessage(`[{"op":"open","view":"demo"},{"op":"wait","ms":10000},{"op":"wait","ms":10000}]`)
	snap, errs := checkScenario(ScenarioInput{Title: "Long", Steps: steps})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	first, _ := m.enqueue(ctx, "", &snap, "owner")
	second, _ := m.enqueue(ctx, "", &snap, "owner")
	deadline := time.Now().Add(60 * time.Second)
	for {
		r, _ := m.st.run(ctx, first.ID)
		if r.Status == statusRunning {
			if _, err := os.Stat(filepath.Join(r.TmpDir, "chrome")); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("never running: %+v", r)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if code, body := h.Do("POST", "/run/"+second.ID+"/cancel", ""); code != 200 || !strings.Contains(body, `"status":"cancelled"`) {
		t.Fatalf("cancel queued %d %s", code, body)
	}
	time.Sleep(3 * time.Second) // into the long wait
	if code, _ := h.Do("POST", "/run/"+first.ID+"/cancel", ""); code != 200 {
		t.Fatal(code)
	}
	r := awaitRun(t, m, first.ID, 60*time.Second)
	if r.Status != statusCancelled || !strings.Contains(r.Error, "step 2 (wait): cancelled") || r.VideoRel == "" {
		t.Fatalf("cancelled %+v", r)
	}
	if r2, _ := m.st.run(ctx, second.ID); r2.Status != statusCancelled || r2.StartedAt != "" {
		t.Fatalf("queued %+v", r2)
	}
	if rep := reportOf(t, m, r); len(rep.Steps) != 2 || rep.Status != statusCancelled {
		t.Fatalf("report %+v", rep)
	}
	noLeftovers(t, m, *browsers)
}

// The run stops before any step when the instance's media endpoints do not take the dead ones.
func TestRunRefusesWhenMediaIsNotDead(t *testing.T) {
	m, h, f, browsers := recordingModule(t)
	f.mu.Lock()
	f.ignore["media.audio_url"] = true
	f.mu.Unlock()
	out, err := h.Tool("stage_run", `{"title":"x","steps":[{"op":"wait","ms":1}],"wait_seconds":60}`)
	if err != nil {
		t.Fatal(err)
	}
	rv := out.(RunView)
	if rv.Status != statusFailed || !strings.Contains(rv.Error, "media.audio_url") || !strings.Contains(rv.Error, "not recording") || rv.VideoURL != "" {
		t.Fatalf("run %+v", rv.Run)
	}
	if len(*browsers) != 0 {
		t.Fatal("Chrome started before the settings were checked")
	}
	noLeftovers(t, m, *browsers)
}

// A browser the instance does not take as signed in shows the sign-in: the run stops before it
// records anything, and says why.
func TestRunRefusesWhenNotSignedIn(t *testing.T) {
	m, h, f, browsers := recordingModule(t)
	f.mu.Lock()
	f.noSession = true
	f.mu.Unlock()
	out, err := h.Tool("stage_run", `{"title":"x","steps":[{"op":"wait","ms":1}],"wait_seconds":90}`)
	if err != nil {
		t.Fatal(err)
	}
	rv := out.(RunView)
	if rv.Status != statusFailed || !strings.Contains(rv.Error, "shows its sign-in") || rv.VideoURL != "" {
		t.Fatalf("run %+v", rv.Run)
	}
	noLeftovers(t, m, *browsers)
}

// A disposable instance's Stage does not record.
func TestDisposableDoesNotRecord(t *testing.T) {
	t.Setenv(disposableEnv, "1")
	_, h := start(t)
	if _, err := h.Tool("stage_run", `{"title":"x","steps":[{"op":"wait","ms":1}]}`); err == nil || !strings.Contains(err.Error(), "does not record") {
		t.Fatalf("err %v", err)
	}
}
