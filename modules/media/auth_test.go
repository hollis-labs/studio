package media

import (
	"errors"
	"strings"
	"testing"

	"github.com/hollis-labs/studio/internal/suiteauth"
	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// With Warden configured, every request to a suite carries `Authorization: Bearer <token>` for
// that suite's audience, and one token serves many requests.
func TestSuiteCallsCarryTheWardenToken(t *testing.T) {
	auth, mints := suiteauthtest.Fixed()
	r := startAuth(t, auth)
	r.design.gate.Require(suiteauthtest.Token("design-suite"))
	r.audio.gate.Require(suiteauthtest.Token("audio-suite"))
	for _, c := range [][2]string{
		{"media_image_generate", `{"prompt":"a red fox","provider":"openrouter","model":"google/gemini-3.1-flash-image"}`},
		{"media_sfx", `{"prompt":"coin pickup"}`},
		{"media_voice", `{"text":"hello"}`},
	} {
		if res, err := r.call(c[0], c[1]); err != nil || res.Status != StatusDone {
			t.Fatalf("%s: %+v %v", c[0], res, err)
		}
	}
	for suite, f := range map[string]*fakeSuite{"design-suite": r.design, "audio-suite": r.audio} {
		seen := f.gate.Seen()
		if len(seen) < 3 {
			t.Fatalf("%s saw %d requests", suite, len(seen))
		}
		for _, h := range seen {
			if h != "Bearer "+suiteauthtest.Token(suite) {
				t.Fatalf("%s saw Authorization %q", suite, h)
			}
		}
		if n := mints.Of(suite); n != 1 {
			t.Fatalf("%d mints for %s, want 1 for all its calls", n, suite)
		}
	}
}

// Unconfigured, no header is sent; a suite that requires one refuses the call (the positive
// control: the gate does see a missing token).
func TestUnconfiguredSendsNoToken(t *testing.T) {
	r := start(t)
	if res, err := r.call("media_sfx", `{"prompt":"coin pickup"}`); err != nil || res.Status != StatusDone {
		t.Fatalf("%+v %v", res, err)
	}
	seen := r.audio.gate.Seen()
	if len(seen) == 0 {
		t.Fatal("the suite saw no request")
	}
	for _, h := range seen {
		if h != "" {
			t.Fatalf("the suite saw Authorization %q", h)
		}
	}
	r.audio.gate.Require("anything")
	if _, err := r.call("media_sfx", `{"prompt":"coin pickup"}`); err == nil {
		t.Fatal("a suite requiring a token took a call without one")
	}
}

// When no token can be minted the call fails with that reason, nothing reaches the suite, and
// the row is failed at no charge.
func TestNoTokenFailsTheCallWithNothingSent(t *testing.T) {
	r := startAuth(t, suiteauthtest.Failing(errors.New("warden: the outcome of the last parent rotation is unknown")))
	_, err := r.call("media_image_generate", `{"prompt":"y","provider":"pixellab"}`)
	if !errors.Is(err, suiteauth.ErrNoToken) || !strings.Contains(err.Error(), "no Warden token could be minted for design-suite") ||
		!strings.Contains(err.Error(), "outcome of the last parent rotation is unknown") {
		t.Fatalf("err %v", err)
	}
	if n := len(r.design.gate.Seen()); n != 0 {
		t.Fatalf("%d requests reached the suite", n)
	}
	rows := r.rows()
	if len(rows) != 1 || rows[0].Status != StatusFailed || !strings.Contains(rows[0].CostNote, "no Warden token") || r.spend() != 0 {
		t.Fatalf("rows %+v spend %v", rows, r.spend())
	}
}
