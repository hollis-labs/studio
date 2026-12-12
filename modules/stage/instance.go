package stage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// instanceHandle is a disposable Studio a run records: its base URL, its credentials, and how
// to stop it.
type instanceHandle interface {
	Base() string
	Credential() credential
	Stop()
}

// credential is how the runner is signed in to a disposable instance (Studio runs with
// auth: identity, so every /api call needs one). Both live only in memory and in the run's
// throwaway root, which is deleted with the run, and neither is ever logged.
type credential struct {
	// Key is an API key with studio.read and studio.use only: the bearer of the runner's own
	// calls (settings, the desk, api steps). Not the owner's "*".
	Key string
	// Session is the owner's session cookie, from /api/login: set in the browser before the
	// page loads, so the recording starts on the desk and never shows the sign-in.
	Session *http.Cookie
}

// browserHandle is the headless browser a run records with.
type browserHandle interface {
	// Page opens a new tab and returns its CDP WebSocket URL.
	Page(ctx context.Context) (string, error)
	Stop()
}

// disposableEnv marks a disposable instance: its own Stage refuses to record (no Stage inside
// Stage).
const disposableEnv = "STUDIO_STAGE_DISPOSABLE"

// dropped are the inherited variables a child of Stage never sees: the app's own configuration
// (data dir, address, agent config, the Warden and Tether credentials, including the suites'
// STUDIO_WARDEN_URL and STUDIO_WARDEN_CREDENTIAL) and the XDG dirs, which are set to the
// throwaway home instead.
var dropped = []string{"STUDIO_", "SURFACE_", "WARDENTOKEN", "TETHERLINK_", "XDG_", "HOME="}

// isolatedEnv is env without the dropped variables, with HOME and the XDG dirs in home, and
// the extra variables after.
func isolatedEnv(env []string, home string, extra ...string) []string {
	out := make([]string, 0, len(env)+8)
next:
	for _, kv := range env {
		for _, p := range dropped {
			if strings.HasPrefix(kv, p) {
				continue next
			}
		}
		out = append(out, kv)
	}
	out = append(out,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
	)
	return append(out, extra...)
}

// withTmp sets TMPDIR to dir, replacing any inherited one (the first of duplicates wins).
func withTmp(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "TMPDIR=") {
			out = append(out, kv)
		}
	}
	return append(out, "TMPDIR="+dir)
}

// freePort is a TCP port on the loopback that nothing listens on just now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// instance is a disposable Studio: this binary, with a throwaway HOME and data dir under the
// run's root, on a free port, in a process group of its own.
type instance struct {
	base string
	p    *proc
	log  *tail
	cred credential
}

func (in *instance) Base() string           { return in.base }
func (in *instance) Credential() credential { return in.cred }
func (in *instance) Stop()                  { in.p.stop(5 * time.Second) }

// startInstance starts exe as a disposable Studio under root, waits for /healthz, and signs in
// (signIn): its owner, a key for the runner's calls and a session for the browser.
func startInstance(ctx context.Context, exe, root string, timeout time.Duration) (*instance, error) {
	home, data := filepath.Join(root, "home"), filepath.Join(root, "data")
	for _, d := range []string{home, data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	addr := "127.0.0.1:" + strconv.Itoa(port)
	cmd := exec.Command(exe) //nolint:gosec // this binary (os.Executable)
	cmd.Dir = root
	env := isolatedEnv(os.Environ(), home, "STUDIO_DATA_DIR="+data, "STUDIO_ADDR="+addr, disposableEnv+"=1")
	cmd.Env = env
	log := newTail(8000)
	cmd.Stdout, cmd.Stderr = log, log
	p, err := startProc("studio", cmd)
	if err != nil {
		return nil, fmt.Errorf("start the disposable Studio: %w", err)
	}
	in := &instance{base: "http://" + addr, p: p, log: log}
	if err := waitHealthy(ctx, in, timeout); err != nil {
		in.Stop()
		return nil, err
	}
	cred, err := signIn(ctx, exe, in.base, env, root, cliTimeout)
	if err != nil {
		in.Stop()
		return nil, err
	}
	in.cred = cred
	return in, nil
}

// The disposable instance's owner: a fixed throwaway name (the password is random per run).
const (
	stageUser    = "stage"
	stageDisplay = "Stage"
	// The runner's key: Studio's two everyday scopes, and nothing of the owner's admin.
	stageKeyName = "stage-runner"
	cliTimeout   = 30 * time.Second
)

var stageKeyScopes = []string{"studio.read", "studio.use"}

// signIn bootstraps sign-in on a fresh disposable instance, as docs/identity.md's offline
// bootstrap does: the owner with `<exe> identity setup` (a random password on stdin), an API
// key with `<exe> identity key create --out <root>/auth/key`, then a session from /api/login
// for the browser. The commands run with the instance's own isolated env and data dir, beside
// the running instance. A binary without sign-in (no /api/setup) fails here, clearly.
func signIn(ctx context.Context, exe, base string, env []string, root string, timeout time.Duration) (credential, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	var setup struct {
		Required *bool `json:"setup_required"`
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/setup", nil)
	res, err := client.Do(req)
	if err != nil {
		return credential{}, fmt.Errorf("ask the disposable Studio about sign-in: %w", err)
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || json.Unmarshal(b, &setup) != nil || setup.Required == nil {
		return credential{}, fmt.Errorf("the disposable Studio has no sign-in (GET /api/setup answered %d): this binary predates auth: identity, and Stage needs one with it", res.StatusCode)
	}
	if !*setup.Required {
		return credential{}, errors.New("the disposable Studio already has an owner: its data dir is not new")
	}

	dir := filepath.Join(root, "auth")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return credential{}, err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return credential{}, err
	}
	password := base64.RawURLEncoding.EncodeToString(raw) // 32 characters; only in memory and on the CLI's stdin
	if err := runCLI(ctx, exe, root, env, password+"\n", timeout, "identity", "setup", "--username", stageUser, "--display-name", stageDisplay); err != nil {
		return credential{}, err
	}
	keyFile := filepath.Join(dir, "key")
	args := []string{"identity", "key", "create", "--name", stageKeyName, "--out", keyFile}
	for _, s := range stageKeyScopes {
		args = append(args, "--scope", s)
	}
	if err := runCLI(ctx, exe, root, env, "", timeout, args...); err != nil {
		return credential{}, err
	}
	kb, err := os.ReadFile(keyFile) //nolint:gosec // in the run's own throwaway root
	if err != nil {
		return credential{}, fmt.Errorf("read the disposable Studio's key: %w", err)
	}
	cred := credential{Key: strings.TrimSpace(string(kb))}
	if cred.Key == "" {
		return credential{}, errors.New("the disposable Studio's key file is empty")
	}

	body, _ := json.Marshal(map[string]string{"username": stageUser, "password": password})
	req, _ = http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	res, err = client.Do(req)
	if err != nil {
		return credential{}, fmt.Errorf("sign in to the disposable Studio: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return credential{}, fmt.Errorf("sign in to the disposable Studio: POST /api/login answered %d", res.StatusCode)
	}
	for _, c := range res.Cookies() {
		if c.Value != "" && strings.HasSuffix(c.Name, "_session") {
			cred.Session = c
		}
	}
	if cred.Session == nil {
		return credential{}, errors.New("sign in to the disposable Studio: /api/login set no session cookie")
	}
	return cred, nil
}

// runCLI runs `<exe> args…` with the instance's env, in a process group of its own, with stdin
// given, and waits at most timeout: a binary that does not know the command (and serves instead,
// or waits on a prompt) is stopped and reported, never waited on. Its output (which never holds
// the password or the key: docs/identity.md) is in the error.
func runCLI(ctx context.Context, exe, root string, env []string, stdin string, timeout time.Duration, args ...string) error {
	name := "studio"
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		name += " " + a
	}
	cmd := exec.Command(exe, args...) //nolint:gosec // this binary (os.Executable), fixed arguments
	cmd.Dir = root
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	log := newTail(2000)
	cmd.Stdout, cmd.Stderr = log, log
	p, err := startProc("studio-cli", cmd)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	select {
	case <-p.done:
	case <-time.After(timeout):
		p.stop(2 * time.Second)
		return fmt.Errorf("%s did not finish in %s (a binary without sign-in does not have it): %s", name, timeout, clip(log.String(), 400))
	case <-ctx.Done():
		p.stop(2 * time.Second)
		return context.Cause(ctx)
	}
	p.stop(0) // anything it left in its group
	if p.err != nil {
		return fmt.Errorf("%s failed (%v): %s", name, p.err, clip(log.String(), 400))
	}
	return nil
}

func waitHealthy(ctx context.Context, in *instance, timeout time.Duration) error {
	end := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, in.base+"/healthz", nil)
		if res, err := client.Do(req); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		if in.p.exited() {
			return fmt.Errorf("the disposable Studio exited before it was healthy: %s", clip(in.log.String(), 800))
		}
		if time.Now().After(end) {
			return fmt.Errorf("the disposable Studio was not healthy after %s: %s", timeout, clip(in.log.String(), 800))
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// deadURL is where the disposable instance's media endpoints point: a closed port, so nothing
// can be generated or spent.
const deadURL = "http://127.0.0.1:1"

// instanceSettings are what the disposable instance is set to before any step plays. media.*
// must take (the run stops otherwise); the others are set where the instance has them.
func instanceSettings(seatHost string, realHome string) (must, may map[string]any) {
	must = map[string]any{
		"media.design_url": deadURL + "/design-suite",
		"media.audio_url":  deadURL + "/audio-suite",
	}
	may = map[string]any{
		// The chat module's seat host: a stand-in with no seats, and no token file (its default is
		// a real token's path outside HOME).
		"chat.url":      seatHost,
		"chat.key_file": "",
		// The Browser's home page is the internet.
		"browser.home": "",
	}
	// The assets library serves files from the suites' homes (free reads): the real ones, so a
	// demo shows real pictures.
	if realHome != "" {
		for k, d := range map[string]string{"assets.design_home": "design-suite", "assets.audio_home": "audio-suite"} {
			if fi, err := os.Stat(filepath.Join(realHome, d)); err == nil && fi.IsDir() {
				may[k] = filepath.Join(realHome, d)
			}
		}
	}
	return must, may
}

// apiClient talks to the disposable instance as its owner's page does (Origin set to the
// instance), so its owner-only settings and the desk take the calls, with the runner's API key
// as the bearer.
type apiClient struct {
	base string
	key  string
	http *http.Client
}

func (a apiClient) do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Origin", a.base)
	if a.key != "" {
		req.Header.Set("Authorization", "Bearer "+a.key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return res.StatusCode, b, err
}

// json does a call and decodes a 2xx answer into out.
func (a apiClient) json(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = b
	}
	code, b, err := a.do(ctx, method, path, body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if code < 200 || code > 299 {
		return fmt.Errorf("%s %s: %d %s", method, path, code, clip(strings.TrimSpace(string(b)), 300))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// settingEntry is one of GET /api/settings.
type settingEntry struct {
	FullKey string `json:"full_key"`
	Value   any    `json:"value"`
	Set     bool   `json:"set"`
}

// prepareInstance sets the instance's settings (instanceSettings) and reads them back: a run
// stops here when media's endpoints are not the dead ones.
func prepareInstance(ctx context.Context, a apiClient, must, may map[string]any) error {
	var before []settingEntry
	if err := a.json(ctx, http.MethodGet, "/api/settings", nil, &before); err != nil {
		return err
	}
	has := map[string]bool{}
	for _, s := range before {
		has[s.FullKey] = true
	}
	for k, v := range must {
		if err := a.json(ctx, http.MethodPut, "/api/settings/"+k, map[string]any{"value": v}, nil); err != nil {
			return fmt.Errorf("set %s in the disposable instance: %w", k, err)
		}
	}
	for k, v := range may {
		if !has[k] {
			continue
		}
		if err := a.json(ctx, http.MethodPut, "/api/settings/"+k, map[string]any{"value": v}, nil); err != nil {
			return fmt.Errorf("set %s in the disposable instance: %w", k, err)
		}
	}
	var after []settingEntry
	if err := a.json(ctx, http.MethodGet, "/api/settings", nil, &after); err != nil {
		return err
	}
	now := map[string]settingEntry{}
	for _, s := range after {
		now[s.FullKey] = s
	}
	for k, v := range must {
		s, ok := now[k]
		if !ok || !s.Set || s.Value != v {
			return fmt.Errorf("the disposable instance's %s is %v, not %v: not recording", k, s.Value, v)
		}
	}
	for k, v := range may {
		if s, ok := now[k]; ok && s.Value != v {
			return fmt.Errorf("the disposable instance's %s is %v, not %v: not recording", k, s.Value, v)
		}
	}
	return nil
}

// seatHost is a stand-in chat seat host for the disposable instance: no seats, no approvals.
type seatHost struct {
	srv *http.Server
	url string
}

func startSeatHost() (*seatHost, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	empty := map[string]string{"/seats": "seats", "/approvals": "approvals", "/agencies": "agencies"}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if k, ok := empty[r.URL.Path]; ok && r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{k: []any{}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "stage_seat_host", "message": "a disposable instance has no seats"})
	})
	s := &seatHost{srv: &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}, url: "http://" + l.Addr().String()}
	go func() { _ = s.srv.Serve(l) }()
	return s, nil
}

func (s *seatHost) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.srv.Shutdown(ctx)
}

// chrome is the headless browser: its own process group, a throwaway profile and HOME under
// the run's root, its DevTools on a port it picks and writes to the profile.
type chrome struct {
	p    *proc
	port int
	log  *tail
	tmp  string // Chrome's own short TMPDIR, removed when it stops
}

func (c *chrome) Stop() {
	c.p.stop(3 * time.Second)
	removeChromeTmp(c.tmp)
}

// chromeTmpPrefix names Chrome's scratch dir: directly under the system temp dir and short,
// because Chrome puts a Unix socket in a com.google.Chrome.* dir under TMPDIR and socket paths
// are limited to 108 bytes (a dir inside the run root is too deep in tests).
const chromeTmpPrefix = "ssc-"

// removeChromeTmp removes Chrome's scratch dir, and only a dir this package made: directly
// in the system temp dir, with its prefix.
func removeChromeTmp(dir string) {
	if dir == "" {
		return
	}
	clean := filepath.Clean(dir)
	if filepath.Dir(clean) != filepath.Clean(os.TempDir()) || !strings.HasPrefix(filepath.Base(clean), chromeTmpPrefix) {
		return
	}
	if fi, err := os.Lstat(clean); err != nil || !fi.IsDir() {
		return
	}
	_ = os.RemoveAll(clean)
}

// chromeArgs are the browser's flags (those of scripts/e2e-smoke.mjs, plus a fixed window and
// scale, hidden scrollbars and no audio).
func chromeArgs(profile string, width, height int) []string {
	return []string{
		"--headless=new", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
		"--no-first-run", "--no-default-browser-check", "--disable-background-networking",
		"--disable-extensions", "--disable-sync", "--mute-audio", "--hide-scrollbars",
		"--force-device-scale-factor=1", fmt.Sprintf("--window-size=%d,%d", width, height),
		"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0",
		"--user-data-dir=" + profile, "about:blank",
	}
}

// chromePaths are tried in order when the chrome_path setting is empty.
var chromePaths = []string{"/usr/bin/google-chrome", "/usr/bin/chromium"}

func findChrome(setting string) (string, error) {
	if s := strings.TrimSpace(setting); s != "" {
		return s, nil
	}
	for _, p := range chromePaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no Chrome: install google-chrome or chromium, or set stage.chrome_path (tried %s)", strings.Join(chromePaths, ", "))
}

func startChrome(ctx context.Context, path, root string, width, height int, timeout time.Duration) (*chrome, error) {
	profile, home := filepath.Join(root, "chrome"), filepath.Join(root, "home")
	for _, d := range []string{profile, home} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	tmp, err := os.MkdirTemp("", chromeTmpPrefix)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, chromeArgs(profile, width, height)...) //nolint:gosec // the owner's chrome_path setting
	cmd.Dir = root
	// Chrome makes com.google.Chrome.* scratch dirs under TMPDIR and does not always remove
	// them; in a dir of its own they go when Chrome stops.
	cmd.Env = withTmp(isolatedEnv(os.Environ(), home), tmp)
	log := newTail(4000)
	cmd.Stdout, cmd.Stderr = log, log
	p, err := startProc("chrome", cmd)
	if err != nil {
		removeChromeTmp(tmp)
		return nil, fmt.Errorf("start Chrome (%s): %w", path, err)
	}
	c := &chrome{p: p, log: log, tmp: tmp}
	end := time.Now().Add(timeout)
	for {
		if port, ok := devToolsPort(filepath.Join(profile, "DevToolsActivePort")); ok {
			c.port = port
			return c, nil
		}
		if p.exited() {
			c.Stop() // its group may hold helpers; and its scratch dir goes
			return nil, fmt.Errorf("Chrome exited at start: %s", clip(log.String(), 600))
		}
		if time.Now().After(end) {
			c.Stop()
			return nil, fmt.Errorf("Chrome did not open its DevTools port in %s: %s", timeout, clip(log.String(), 600))
		}
		select {
		case <-ctx.Done():
			c.Stop()
			return nil, context.Cause(ctx)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// devToolsPort reads the port from Chrome's DevToolsActivePort file (the port, then the path).
func devToolsPort(file string) (int, bool) {
	b, err := os.ReadFile(file) //nolint:gosec // in the run's own Chrome profile
	if err != nil {
		return 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	port, err := strconv.Atoi(strings.TrimSpace(line))
	return port, err == nil && port > 0
}

// Page opens a tab (PUT /json/new) and returns its WebSocket debugger URL.
func (c *chrome) Page(ctx context.Context) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("http://127.0.0.1:%d/json/new?about:blank", c.port), nil)
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("open a tab: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	var t struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(res.Body).Decode(&t); err != nil || t.WS == "" {
		return "", errors.New("open a tab: Chrome gave no debugger URL")
	}
	return t.WS, nil
}
