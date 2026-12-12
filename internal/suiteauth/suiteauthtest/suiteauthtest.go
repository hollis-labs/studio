// Package suiteauthtest has test doubles for suiteauth: a gate in front of a fake suite that
// records and (optionally) requires the Bearer token, and a Provider with fixed tokens.
package suiteauthtest

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

// Gate stands in for a suite's Warden check. It records every request's Authorization header;
// once Require is called, a request without exactly `Bearer <token>` is refused with 401, as a
// suite in enforce mode refuses it.
type Gate struct {
	mu   sync.Mutex
	want string
	seen []string
}

// Wrap puts the gate in front of h.
func (g *Gate) Wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		g.mu.Lock()
		g.seen = append(g.seen, got)
		want := g.want
		g.mu.Unlock()
		if want != "" && got != "Bearer "+want {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			http.Error(w, `{"error":"invalid_token","message":"a Warden token is required"}`, http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Require makes the gate refuse any request that does not carry token.
func (g *Gate) Require(token string) {
	g.mu.Lock()
	g.want = token
	g.mu.Unlock()
}

// Seen is the Authorization header of every request so far ("" for none).
func (g *Gate) Seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.seen...)
}

// Token is the token Fixed hands out for audience.
func Token(audience string) string { return "tok-" + audience }

// Mints counts the mints of a Fixed provider, per audience.
type Mints struct {
	mu sync.Mutex
	n  map[string]int
}

// Of is how many tokens were minted for audience.
func (m *Mints) Of(audience string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[audience]
}

// Fixed is a Provider that mints Token(audience), valid 15 minutes, and counts the mints.
func Fixed() (*suiteauth.Provider, *Mints) {
	m := &Mints{n: map[string]int{}}
	p := suiteauth.NewWithMint(func(_ context.Context, aud string) (string, time.Time, error) {
		m.mu.Lock()
		m.n[aud]++
		m.mu.Unlock()
		return Token(aud), time.Now().Add(suiteauth.TokenTTL), nil
	}, nil)
	return p, m
}

// Failing is a Provider whose every mint fails with err.
func Failing(err error) *suiteauth.Provider {
	return suiteauth.NewWithMint(func(context.Context, string) (string, time.Time, error) { return "", time.Time{}, err }, nil)
}
