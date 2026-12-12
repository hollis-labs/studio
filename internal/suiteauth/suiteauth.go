// Package suiteauth gives Studio's suite clients (modules/media, modules/create, modules/assets)
// the Warden access token each media suite requires: `Authorization: Bearer <token>`, an EdDSA JWT
// Warden issued for the suite's audience (design-suite, audio-suite, video-suite) with the scopes
// <aud>.read, <aud>.write and <aud>.generate.
//
// Tokens are minted with the public Warden client (github.com/hollis-labs/warden/client) from a
// parent-credential file. That file is rotate-on-use: every mint answers the next parent, and
// presenting a spent one revokes the whole family. It is shared with Surface core's own minter
// (the embedded agent's llm-gateway tokens) in the same process; that is safe because both take
// the flock on <file>.lock and honour <file>.inflight. This package never reads or writes the file
// itself: client.Minter does, and a token is minted only when the cached one for its audience is
// near its end, never per request.
//
// Configuration is read once, from the environment (FromEnv, Default): STUDIO_WARDEN_URL (Warden's
// base URL) and STUDIO_WARDEN_CREDENTIAL (the parent-credential file). Unset, no header is sent
// (development, tests, suites in warn mode). Neither a token nor the parent is ever logged.
package suiteauth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/warden/client"
)

// The environment variables Default reads.
const (
	EnvURL        = "STUDIO_WARDEN_URL"
	EnvCredential = "STUDIO_WARDEN_CREDENTIAL"
)

const (
	// TokenTTL is the life asked for each suite token.
	TokenTTL = 15 * time.Minute
	// GrantTTL is the life asked for a suite grant: the most the media-<suite> policy rules allow.
	GrantTTL = 2160 * time.Hour
	// renewMargin: a token is re-minted once less than this is left (a suite call runs up to
	// three minutes, and every HTTP request in it presents the token).
	renewMargin = 3 * time.Minute
	// minLeft: after a failed renewal the current token is still used while this much is left.
	minLeft = 30 * time.Second
	// failureBackoff: after a failed mint, calls for that audience fail at once with the same
	// error for this long instead of minting again, so nothing retries in a loop.
	failureBackoff = 30 * time.Second
	// grantRequestEvery: at most one grant request per audience in this time.
	grantRequestEvery = time.Hour
	// grantRetryAfterFailure: a grant request that could not be filed is tried again after this.
	grantRetryAfterFailure = 5 * time.Minute
	// requestTokenTTL is the life of the Warden token (audience warden, scope warden.request)
	// used only to file a grant request.
	requestTokenTTL = 5 * time.Minute
)

// ErrNoToken is the class of every mint failure (errors.Is): the suite call was not sent.
var ErrNoToken = errors.New("no Warden token could be minted")

// MintError says no token could be minted for a suite's audience, so the call was not sent.
type MintError struct {
	Audience string
	Err      error
}

func (e *MintError) Error() string {
	return fmt.Sprintf("no Warden token could be minted for %s, so nothing was sent to the suite: %v", e.Audience, e.Err)
}

// Unwrap makes errors.Is(err, ErrNoToken) true and exposes the cause (for example a
// *client.RotationUncertainError).
func (e *MintError) Unwrap() []error { return []error{ErrNoToken, e.Err} }

// Audience is the Warden audience of the suite whose settings and tools carry prefix
// ("design" -> "design-suite").
func Audience(suite string) string { return suite + "-suite" }

// Scopes are the scopes asked for an audience: read (no spend), write (Kit edits and picks) and
// generate (anything that may spend).
func Scopes(audience string) []string {
	return []string{audience + ".read", audience + ".write", audience + ".generate"}
}

// MintFunc mints one token for an audience.
type MintFunc func(ctx context.Context, audience string) (token string, expiresAt time.Time, err error)

// Provider hands out tokens per audience, cached until shortly before they expire. A nil
// Provider, or one made without a mint function, is unconfigured: Token returns "" and Client
// returns its argument, so no header is sent. Safe for concurrent use.
type Provider struct {
	mint MintFunc
	log  *slog.Logger
	now  func() time.Time

	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	mu       sync.Mutex // one mint at a time per audience
	token    string
	renewAt  time.Time
	expires  time.Time
	failErr  error
	failedAt time.Time
}

// NewWithMint is a Provider over mint (tests, or another minter). log nil: slog.Default().
func NewWithMint(mint MintFunc, log *slog.Logger) *Provider {
	if log == nil {
		log = slog.Default()
	}
	return &Provider{mint: mint, log: log, now: time.Now, entries: map[string]*entry{}}
}

// Config configures a Warden-backed Provider.
type Config struct {
	// URL is Warden's base URL.
	URL string
	// CredentialFile is the parent-credential file. Only client.Minter touches it.
	CredentialFile string
	// HTTP is the client for Warden; it must not retry. Default: a plain client, 30s timeout.
	HTTP *http.Client
	// TokenTTL is the life asked for each token; default TokenTTL.
	TokenTTL time.Duration
	// Log gets operator messages (never a credential); default slog.Default().
	Log *slog.Logger
}

// New is a Provider that mints from Warden with client.Minter. When a mint is refused because
// the principal holds no grant for the audience (invalid_scope), it files a grant request for
// itself (the audience's three scopes, GrantTTL) and mints once more.
func New(cfg Config) *Provider {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = TokenTTL
	}
	w := &wardenMinter{client: &client.Client{BaseURL: cfg.URL, HTTP: cfg.HTTP}, file: cfg.CredentialFile, ttl: cfg.TokenTTL,
		log: cfg.Log, now: time.Now, requested: map[string]time.Time{}}
	return NewWithMint(w.mint, cfg.Log)
}

// Enabled reports whether suite calls carry a token.
func (p *Provider) Enabled() bool { return p != nil && p.mint != nil }

// Token is the token for audience, minted when there is none or it is near its end. Unconfigured,
// it is "" with no error. A failure is a *MintError (errors.Is ErrNoToken).
func (p *Provider) Token(ctx context.Context, audience string) (string, error) {
	if !p.Enabled() {
		return "", nil
	}
	p.mu.Lock()
	e := p.entries[audience]
	if e == nil {
		e = &entry{}
		p.entries[audience] = e
	}
	p.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	now := p.now()
	if e.token != "" && now.Before(e.renewAt) {
		return e.token, nil
	}
	usable := e.token != "" && e.expires.Sub(now) > minLeft
	if e.failErr != nil && now.Sub(e.failedAt) < failureBackoff {
		if usable {
			return e.token, nil
		}
		return "", e.failErr
	}
	tok, exp, err := p.mint(ctx, audience)
	if err != nil {
		merr := &MintError{Audience: audience, Err: err}
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return "", merr // the caller gave up before a mint started: not a failure to remember
		}
		e.failErr, e.failedAt = merr, now
		if usable {
			p.log.Warn("suiteauth: renewing the Warden token failed; using the current one until it expires",
				"audience", audience, "expires", e.expires.UTC().Format(time.RFC3339), "err", err)
			return e.token, nil
		}
		p.log.Error("suiteauth: no Warden token could be minted; suite calls for this audience fail",
			"audience", audience, "err", err)
		return "", merr
	}
	if tok == "" {
		merr := &MintError{Audience: audience, Err: errors.New("Warden answered no token")}
		e.failErr, e.failedAt = merr, now
		return "", merr
	}
	if exp.IsZero() {
		exp = now.Add(TokenTTL)
	}
	margin := renewMargin
	if life := exp.Sub(now); life/3 < margin {
		margin = life / 3
	}
	e.token, e.expires, e.renewAt, e.failErr = tok, exp, exp.Add(-margin), nil
	p.log.Debug("suiteauth: minted a suite token", "audience", audience, "expires", exp.UTC().Format(time.RFC3339))
	return tok, nil
}

// Client is base with a transport that adds `Authorization: Bearer <token>` for audience to every
// request (not to a redirect to another host). Unconfigured, it is base itself.
func (p *Provider) Client(base *http.Client, audience string) *http.Client {
	if !p.Enabled() {
		return base
	}
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	c.Transport = &transport{p: p, audience: audience, base: base.Transport}
	return &c
}

type transport struct {
	p        *Provider
	audience string
	base     http.RoundTripper
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	if req.Response != nil && req.Response.Request != nil && req.Response.Request.URL.Host != req.URL.Host {
		return base.RoundTrip(req) // a redirect elsewhere: the token stays with the suite
	}
	tok, err := t.p.Token(req.Context(), t.audience)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	return base.RoundTrip(r)
}

// wardenMinter mints with client.Minter and files a grant request when there is no grant.
type wardenMinter struct {
	client *client.Client
	file   string
	ttl    time.Duration
	log    *slog.Logger
	now    func() time.Time

	mu        sync.Mutex
	requested map[string]time.Time // audience -> when a grant request was last filed
}

func (w *wardenMinter) minter(audience string, scopes []string, ttl time.Duration) *client.Minter {
	return &client.Minter{Client: w.client, ParentFile: w.file, Audience: audience, Scopes: scopes, TTL: ttl, Log: w.log}
}

func (w *wardenMinter) mint(ctx context.Context, audience string) (string, time.Time, error) {
	m := w.minter(audience, Scopes(audience), w.ttl)
	t, err := m.MintToken(ctx)
	if err == nil {
		return t.AccessToken, t.ExpiresAt, nil
	}
	if !noGrant(err) {
		return "", time.Time{}, err
	}
	w.mu.Lock()
	last, filed := w.requested[audience]
	if filed && w.now().Sub(last) < grantRequestEvery {
		w.mu.Unlock()
		return "", time.Time{}, fmt.Errorf("%w (a grant for %s was requested at %s and is not live yet)", err, audience, last.UTC().Format(time.RFC3339))
	}
	w.requested[audience] = w.now()
	w.mu.Unlock()
	w.log.Info("suiteauth: no Warden grant covers this suite; requesting one", "audience", audience, "scopes", strings.Join(Scopes(audience), " "))
	if rerr := w.requestGrant(ctx, audience); rerr != nil {
		w.mu.Lock()
		w.requested[audience] = w.now().Add(grantRetryAfterFailure - grantRequestEvery) // filing failed: try again sooner
		w.mu.Unlock()
		return "", time.Time{}, fmt.Errorf("%w; requesting a grant failed: %w", err, rerr)
	}
	t, err = m.MintToken(ctx) // once: a grant still not live fails the call
	if err != nil {
		return "", time.Time{}, err
	}
	return t.AccessToken, t.ExpiresAt, nil
}

// requestGrant files a request, for this principal, of the audience's three scopes for GrantTTL.
// The management API takes a Warden token for audience warden with scope warden.request, every
// principal's base grant.
func (w *wardenMinter) requestGrant(ctx context.Context, audience string) error {
	wt, err := w.minter("warden", []string{"warden.request"}, requestTokenTTL).MintToken(ctx)
	if err != nil {
		return fmt.Errorf("a token for Warden's request API could not be minted: %w", err)
	}
	c := *w.client
	c.Bearer = func(context.Context) (string, error) { return wt.AccessToken, nil }
	r, err := c.CreateRequest(ctx, client.RequestInput{Audience: audience, Scopes: Scopes(audience),
		TTLSeconds: int64(GrantTTL / time.Second),
		Purpose:    "Studio's suite clients: media generation, Create's reads and the Assets index on " + audience})
	if err != nil {
		return err
	}
	w.log.Info("suiteauth: filed a Warden grant request", "audience", audience, "request", r.ID, "status", r.Status,
		"rule", r.Rule, "tier", r.Tier, "grant", r.GrantID)
	return nil
}

// noGrant reports whether Warden refused a mint because no live grant covers the audience and
// scopes (OAuth invalid_scope: it refuses before rotating, so the parent is unchanged).
func noGrant(err error) bool { return client.IsCode(err, "invalid_scope") }

// FromEnv is the Provider getenv configures (EnvURL, EnvCredential); it logs which mode is
// active. Both unset: unconfigured (no header). Only one set, or an unusable URL: every suite
// call fails with a *MintError naming the problem, rather than going out without a token.
func FromEnv(getenv func(string) string, log *slog.Logger) *Provider {
	if log == nil {
		log = slog.Default()
	}
	u, file := strings.TrimSpace(getenv(EnvURL)), strings.TrimSpace(getenv(EnvCredential))
	if u == "" && file == "" {
		log.Info("suiteauth: " + EnvURL + " and " + EnvCredential + " are unset: suite calls carry no Warden token")
		return nil
	}
	misconfigured := func(why string) *Provider {
		log.Error("suiteauth: Warden is misconfigured; suite calls fail until it is fixed", "why", why)
		err := errors.New(why)
		return NewWithMint(func(context.Context, string) (string, time.Time, error) { return "", time.Time{}, err }, log)
	}
	if u == "" || file == "" {
		return misconfigured("set both " + EnvURL + " and " + EnvCredential + " (only one is set)")
	}
	if pu, err := url.Parse(u); err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
		return misconfigured(EnvURL + " is not an http(s) URL")
	}
	if rest, ok := strings.CutPrefix(file, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			file = filepath.Join(home, rest)
		}
	}
	log.Info("suiteauth: suite calls carry Warden tokens", "warden", u, "credential_file", file,
		"token_ttl", TokenTTL.String())
	return New(Config{URL: u, CredentialFile: file, Log: log})
}

var (
	defaultOnce sync.Once
	defaultP    *Provider
)

// Default is the process-wide Provider, configured from the environment on first use (each
// suite module asks for it as it starts), so every module shares one token cache.
func Default() *Provider {
	defaultOnce.Do(func() { defaultP = FromEnv(os.Getenv, nil) })
	return defaultP
}
