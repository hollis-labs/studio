package suiteauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/warden/client"
)

// fakeWarden is Warden's /v1/token (rotate-on-use parents, grants per audience) and
// /api/v1/requests (a self request for a media suite is granted at once, as the
// media-<suite> policy rules do). Nothing leaves the process.
type fakeWarden struct {
	t   *testing.T
	srv *httptest.Server
	now func() time.Time

	mu         sync.Mutex
	parent     string
	n          int
	grants     map[string]bool // audience -> a live grant (warden: always, the base grant)
	grantAtReq bool            // a request is granted at once
	broken     bool            // /v1/token answers 502 after rotating (the outcome is unknown to the client)
	tokenCalls map[string]int  // audience -> /v1/token requests
	scopes     map[string]string
	ttls       map[string]string
	requests   []client.RequestInput
	reqBearer  []string
}

func newFakeWarden(t *testing.T, now func() time.Time) *fakeWarden {
	t.Helper()
	w := &fakeWarden{t: t, now: now, parent: "wdn_p_0", grants: map[string]bool{"warden": true, "design-suite": true, "audio-suite": true, "video-suite": true}, grantAtReq: true,
		tokenCalls: map[string]int{}, scopes: map[string]string{}, ttls: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/token", w.token)
	mux.HandleFunc("POST /api/v1/requests", w.request)
	w.srv = httptest.NewServer(mux)
	t.Cleanup(w.srv.Close)
	return w
}

func oauthErr(rw http.ResponseWriter, code, desc string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(rw).Encode(map[string]string{"error": code, "error_description": desc})
}

func (w *fakeWarden) token(rw http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	aud := r.PostForm.Get("audience")
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tokenCalls[aud]++
	w.scopes[aud], w.ttls[aud] = r.PostForm.Get("scope"), r.PostForm.Get("ttl_seconds")
	if r.PostForm.Get("refresh_token") != w.parent {
		oauthErr(rw, "invalid_grant", "parent credential reuse detected; the credential family is revoked")
		return
	}
	if !w.grants[aud] {
		oauthErr(rw, "invalid_scope", "no live grant covers audience "+aud+" with those scopes")
		return
	}
	w.n++
	w.parent = fmt.Sprintf("wdn_p_%d", w.n)
	if w.broken {
		http.Error(rw, "bad gateway", http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(rw).Encode(client.Token{AccessToken: fmt.Sprintf("at-%s-%d", aud, w.n), ExpiresAt: w.now().Add(TokenTTL),
		Audience: aud, Scope: r.PostForm.Get("scope"), RefreshToken: w.parent})
}

func (w *fakeWarden) request(rw http.ResponseWriter, r *http.Request) {
	var in client.RequestInput
	_ = json.NewDecoder(r.Body).Decode(&in)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, in)
	w.reqBearer = append(w.reqBearer, r.Header.Get("Authorization"))
	status := "pending"
	if w.grantAtReq && in.Principal == "" && strings.HasSuffix(in.Audience, "-suite") {
		w.grants[in.Audience], status = true, "approved"
	}
	_ = json.NewEncoder(rw).Encode(client.Request{ID: fmt.Sprintf("req_%d", len(w.requests)), Audience: in.Audience,
		Scopes: in.Scopes, Status: status, Rule: "media-" + in.Audience, Tier: "ground"})
}

func (w *fakeWarden) calls(aud string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.tokenCalls[aud]
}

// recorder is a fake suite that records each request's Authorization header.
type recorder struct {
	mu   sync.Mutex
	seen []string
	srv  *httptest.Server
}

func newRecorder(t *testing.T) *recorder {
	t.Helper()
	r := &recorder{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.seen = append(r.seen, req.Header.Get("Authorization"))
		r.mu.Unlock()
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *recorder) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	w     *fakeWarden
	p     *Provider
	file  string
	clock *clock
	logs  *bytes.Buffer
}

func newRig(t *testing.T) *rig {
	t.Helper()
	c := &clock{t: time.Now()}
	w := newFakeWarden(t, c.now)
	file := filepath.Join(t.TempDir(), "warden.token")
	if err := os.WriteFile(file, []byte("wdn_p_0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(&lockedWriter{b: logs}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	p := New(Config{URL: w.srv.URL, CredentialFile: file, Log: log})
	p.now = c.now
	r := &rig{w: w, p: p, file: file, clock: c, logs: logs}
	t.Cleanup(func() {
		// Never a credential in a log line.
		if s := logs.String(); strings.Contains(s, "wdn_p_") || strings.Contains(s, "at-") {
			t.Errorf("a log line carries a credential:\n%s", s)
		}
	})
	return r
}

type lockedWriter struct {
	mu sync.Mutex
	b  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (r *rig) parentOnDisk(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(r.file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// One mint serves many calls: through Token and through the Client's transport, from several
// goroutines at once. The token asks for the audience's three scopes and a 15-minute life.
func TestTokenIsCachedAcrossCalls(t *testing.T) {
	r := newRig(t)
	rec := newRecorder(t)
	suite := rec.srv
	hc := r.p.Client(&http.Client{}, "design-suite")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := hc.Get(suite.URL)
			if err != nil {
				t.Error(err)
				return
			}
			_ = res.Body.Close()
		}()
	}
	wg.Wait()
	for range 5 {
		if tok, err := r.p.Token(context.Background(), "design-suite"); err != nil || tok != "at-design-suite-1" {
			t.Fatalf("token %q %v", tok, err)
		}
	}
	if n := r.w.calls("design-suite"); n != 1 {
		t.Fatalf("%d mints for 13 calls, want 1", n)
	}
	seen := rec.got()
	if len(seen) != 8 {
		t.Fatalf("the suite saw %d requests", len(seen))
	}
	for _, h := range seen {
		if h != "Bearer at-design-suite-1" {
			t.Fatalf("suite saw Authorization %q", h)
		}
	}
	if s := r.w.scopes["design-suite"]; s != "design-suite.read design-suite.write design-suite.generate" {
		t.Fatalf("scopes asked %q", s)
	}
	if ttl := r.w.ttls["design-suite"]; ttl != "900" {
		t.Fatalf("ttl asked %q", ttl)
	}
	if got := r.parentOnDisk(t); got != "wdn_p_1" {
		t.Fatalf("parent on disk %q: the successor was not saved", got)
	}
	// Each audience has its own token, from the same parent file.
	if tok, err := r.p.Token(context.Background(), "audio-suite"); err != nil || tok != "at-audio-suite-2" {
		t.Fatalf("audio token %q %v", tok, err)
	}
}

// The token is renewed once less than the renewal margin is left, not before.
func TestTokenIsRenewedNearExpiry(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.p.Token(ctx, "audio-suite"); err != nil {
		t.Fatal(err)
	}
	r.clock.add(TokenTTL - renewMargin - time.Minute) // four minutes left
	if tok, _ := r.p.Token(ctx, "audio-suite"); tok != "at-audio-suite-1" || r.w.calls("audio-suite") != 1 {
		t.Fatalf("renewed too early: %q, %d mints", tok, r.w.calls("audio-suite"))
	}
	r.clock.add(2 * time.Minute) // two minutes left
	if tok, err := r.p.Token(ctx, "audio-suite"); err != nil || tok != "at-audio-suite-2" || r.w.calls("audio-suite") != 2 {
		t.Fatalf("not renewed near expiry: %q %v, %d mints", tok, err, r.w.calls("audio-suite"))
	}
	if tok, _ := r.p.Token(ctx, "audio-suite"); tok != "at-audio-suite-2" || r.w.calls("audio-suite") != 2 {
		t.Fatal("the renewed token is not cached")
	}
}

// No grant for the audience: exactly one grant request (self, the three scopes, the most the
// rule allows, with a warden.request token), then one more mint, which succeeds.
func TestNoGrantFilesOneRequestThenRetries(t *testing.T) {
	r := newRig(t)
	delete(r.w.grants, "design-suite")
	tok, err := r.p.Token(context.Background(), "design-suite")
	if err != nil || tok == "" {
		t.Fatalf("token %q %v", tok, err)
	}
	if len(r.w.requests) != 1 {
		t.Fatalf("%d grant requests, want 1", len(r.w.requests))
	}
	in := r.w.requests[0]
	if in.Principal != "" || in.Audience != "design-suite" || strings.Join(in.Scopes, " ") != "design-suite.read design-suite.write design-suite.generate" ||
		in.TTLSeconds != int64((2160*time.Hour)/time.Second) {
		t.Fatalf("request %+v", in)
	}
	if !strings.HasPrefix(r.w.reqBearer[0], "Bearer at-warden-") || r.w.scopes["warden"] != "warden.request" {
		t.Fatalf("the request went with %q (scopes %q), want a warden.request token", r.w.reqBearer[0], r.w.scopes["warden"])
	}
	// Refused once (no grant, nothing rotated), then minted.
	if r.w.calls("design-suite") != 2 || r.w.calls("warden") != 1 {
		t.Fatalf("token calls: design-suite %d, warden %d", r.w.calls("design-suite"), r.w.calls("warden"))
	}
	if !strings.Contains(r.logs.String(), "filed a Warden grant request") || !strings.Contains(r.logs.String(), "req_1") {
		t.Fatalf("the request is not logged:\n%s", r.logs.String())
	}
	if _, err := os.Stat(r.file + client.MarkerSuffix); err == nil {
		t.Fatal("a marker was left after a definite refusal")
	}
}

// A request that is not granted at once fails the call after one retry, and later calls do not
// file another request (within the hour), nor mint in a loop.
func TestPendingGrantFailsWithoutRequestingAgain(t *testing.T) {
	r := newRig(t)
	r.w.grantAtReq = false
	delete(r.w.grants, "audio-suite")
	_, err := r.p.Token(context.Background(), "audio-suite")
	if !errors.Is(err, ErrNoToken) || !client.IsCode(err, "invalid_scope") || !strings.Contains(err.Error(), "no Warden token could be minted for audio-suite") {
		t.Fatalf("got %v", err)
	}
	if len(r.w.requests) != 1 || r.w.calls("audio-suite") != 2 {
		t.Fatalf("%d requests, %d mints", len(r.w.requests), r.w.calls("audio-suite"))
	}
	// Within the back-off: the same error, nothing sent.
	if _, err2 := r.p.Token(context.Background(), "audio-suite"); err2 == nil || r.w.calls("audio-suite") != 2 {
		t.Fatalf("retried within the back-off: %v, %d mints", err2, r.w.calls("audio-suite"))
	}
	// After it: one mint, refused, and no second request.
	r.clock.add(failureBackoff + time.Second)
	if _, err2 := r.p.Token(context.Background(), "audio-suite"); err2 == nil || !strings.Contains(err2.Error(), "was requested at") {
		t.Fatalf("got %v", err2)
	}
	if len(r.w.requests) != 1 || r.w.calls("audio-suite") != 3 {
		t.Fatalf("%d requests, %d mints", len(r.w.requests), r.w.calls("audio-suite"))
	}
}

// A rotation with an unknown outcome fails the call with a MintError carrying the
// RotationUncertainError, and nothing retries: later calls fail at once, and the Minter sends
// nothing more from that file.
func TestUncertainRotationFailsWithoutRetry(t *testing.T) {
	r := newRig(t)
	r.w.broken = true
	_, err := r.p.Token(context.Background(), "video-suite")
	var ue *client.RotationUncertainError
	if !errors.Is(err, ErrNoToken) || !errors.As(err, &ue) || !strings.Contains(err.Error(), "no Warden token could be minted for video-suite") {
		t.Fatalf("got %v", err)
	}
	if r.w.calls("video-suite") != 1 || len(r.w.requests) != 0 {
		t.Fatalf("%d mints, %d requests", r.w.calls("video-suite"), len(r.w.requests))
	}
	// The suite call through the client fails too, with nothing sent to the suite.
	rec := newRecorder(t)
	if _, err := r.p.Client(nil, "video-suite").Get(rec.srv.URL); !errors.Is(err, ErrNoToken) || len(rec.got()) != 0 {
		t.Fatalf("suite call: %v, reached the suite %d times", err, len(rec.got()))
	}
	r.clock.add(failureBackoff + time.Second)
	if _, err := r.p.Token(context.Background(), "video-suite"); !errors.As(err, &ue) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.p.Token(context.Background(), "design-suite"); !errors.As(err, &ue) {
		t.Fatalf("another audience on the same file: %v", err)
	}
	if n := r.w.calls("video-suite") + r.w.calls("design-suite"); n != 1 {
		t.Fatalf("%d requests reached Warden after the uncertain rotation, want only the first", n)
	}
	if _, err := os.Stat(r.file + client.MarkerSuffix); err != nil {
		t.Fatal("the in-flight marker is gone")
	}
}

// A failed renewal keeps the current token while it has life left.
func TestFailedRenewalKeepsTheCurrentToken(t *testing.T) {
	n := 0
	p := NewWithMint(func(context.Context, string) (string, time.Time, error) {
		n++
		if n > 1 {
			return "", time.Time{}, errors.New("warden is away")
		}
		return "first", time.Now().Add(TokenTTL), nil
	}, slog.New(slog.DiscardHandler))
	c := &clock{t: time.Now()}
	p.now = c.now
	if tok, _ := p.Token(context.Background(), "design-suite"); tok != "first" {
		t.Fatal(tok)
	}
	c.add(TokenTTL - time.Minute)
	if tok, err := p.Token(context.Background(), "design-suite"); tok != "first" || err != nil || n != 2 {
		t.Fatalf("%q %v after %d mints", tok, err, n)
	}
	c.add(time.Minute)
	if _, err := p.Token(context.Background(), "design-suite"); !errors.Is(err, ErrNoToken) {
		t.Fatalf("an expired token was used: %v", err)
	}
}

// Unconfigured: no token, no header, the client unchanged.
func TestUnconfiguredSendsNoHeader(t *testing.T) {
	logs := &bytes.Buffer{}
	p := FromEnv(func(string) string { return "" }, slog.New(slog.NewTextHandler(logs, nil)))
	if p.Enabled() {
		t.Fatal("enabled with nothing set")
	}
	if !strings.Contains(logs.String(), "carry no Warden token") {
		t.Fatalf("mode not logged: %s", logs.String())
	}
	if tok, err := p.Token(context.Background(), "design-suite"); tok != "" || err != nil {
		t.Fatalf("%q %v", tok, err)
	}
	base := &http.Client{}
	if p.Client(base, "design-suite") != base {
		t.Fatal("the client was wrapped")
	}
	rec := newRecorder(t)
	res, err := p.Client(base, "design-suite").Get(rec.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := rec.got(); len(got) != 1 || got[0] != "" {
		t.Fatalf("suite saw %q", got)
	}
}

// Half a configuration fails every call, naming what is missing; a full one is enabled.
func TestFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	quiet := slog.New(slog.DiscardHandler)
	for _, m := range []map[string]string{
		{EnvURL: "http://127.0.0.1:1"},
		{EnvCredential: "/nowhere/warden.token"},
		{EnvURL: "not a url", EnvCredential: "/nowhere/warden.token"},
	} {
		p := FromEnv(env(m), quiet)
		if _, err := p.Token(context.Background(), "design-suite"); !errors.Is(err, ErrNoToken) {
			t.Errorf("%v: %v", m, err)
		}
	}
	p := FromEnv(env(map[string]string{EnvURL: "http://127.0.0.1:1", EnvCredential: "/nowhere/warden.token"}), quiet)
	if !p.Enabled() {
		t.Fatal("not enabled")
	}
	// A missing parent file fails the call before anything is sent.
	if _, err := p.Token(context.Background(), "design-suite"); !errors.Is(err, ErrNoToken) || !strings.Contains(err.Error(), "parent credential") {
		t.Fatalf("got %v", err)
	}
}

// A redirect to another host does not carry the token.
func TestRedirectElsewhereDropsTheToken(t *testing.T) {
	p := NewWithMint(func(context.Context, string) (string, time.Time, error) { return "tok", time.Now().Add(TokenTTL), nil }, nil)
	elsewhere, here := newRecorder(t), newRecorder(t)
	target := strings.Replace(elsewhere.srv.URL, "127.0.0.1", "localhost", 1)
	suite := httptest.NewServer(http.RedirectHandler(target, http.StatusFound))
	defer suite.Close()
	res, err := p.Client(nil, "design-suite").Get(suite.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := elsewhere.got(); len(got) != 1 || got[0] != "" {
		t.Fatalf("the other host saw %q", got)
	}
	// Positive control: the same client sends it to the suite itself.
	res, err = p.Client(nil, "design-suite").Get(here.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := here.got(); len(got) != 1 || got[0] != "Bearer tok" {
		t.Fatalf("the suite saw %q", got)
	}
}
