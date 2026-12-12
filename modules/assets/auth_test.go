package assets

import (
	"strings"
	"testing"

	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// With Warden configured, the index's reads carry each suite's token (design-suite,
// audio-suite); unconfigured, none.
func TestSyncCarriesTheWardenToken(t *testing.T) {
	auth, mints := suiteauthtest.Fixed()
	r := startAuth(t, auth)
	r.design.gate.Require(suiteauthtest.Token("design-suite"))
	r.audio.gate.Require(suiteauthtest.Token("audio-suite"))
	r.library()
	st := r.sync()
	if st[0].State != "ok" || st[1].State != "ok" || st[0].Read != 3 || st[1].Read != 2 {
		t.Fatalf("status %+v", st)
	}
	for suite, f := range map[string]*fakeSuite{"design-suite": r.design, "audio-suite": r.audio} {
		seen := f.gate.Seen()
		if len(seen) == 0 {
			t.Fatalf("%s saw no request", suite)
		}
		for _, h := range seen {
			if h != "Bearer "+suiteauthtest.Token(suite) {
				t.Fatalf("%s saw Authorization %q", suite, h)
			}
		}
		if mints.Of(suite) != 1 {
			t.Fatalf("%d mints for %s", mints.Of(suite), suite)
		}
	}
}

func TestUnconfiguredSyncSendsNoToken(t *testing.T) {
	r := start(t)
	r.library()
	if st := r.sync(); st[0].State != "ok" {
		t.Fatalf("status %+v", st)
	}
	seen := r.design.gate.Seen()
	if len(seen) == 0 {
		t.Fatal("the suite saw no request")
	}
	for _, h := range seen {
		if h != "" {
			t.Fatalf("the suite saw Authorization %q", h)
		}
	}
	// Positive control: a suite requiring a token is down for the index.
	r.design.gate.Require("anything")
	if st := r.sync(); st[0].State != "down" || !strings.Contains(st[0].Error, "could not be reached") {
		t.Fatalf("status %+v", st[0])
	}
}
