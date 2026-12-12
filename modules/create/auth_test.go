package create

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// With Warden configured, Create's reads carry the suite's token: design-suite to the design
// suite, audio-suite to the audio suite. Unconfigured, none.
func TestReadsCarryTheWardenToken(t *testing.T) {
	auth, mints := suiteauthtest.Fixed()
	r := startAuth(t, auth)
	r.design.gate.Require(suiteauthtest.Token("design-suite"))
	r.audio.gate.Require(suiteauthtest.Token("audio-suite"))
	if code, body := r.h.Do("GET", "/options", ""); code != http.StatusOK || !strings.Contains(body, "retro-diffusion") {
		t.Fatalf("options %d %s", code, body)
	}
	if _, err := r.m.suite(suiteAudio).call(context.Background(), "audio_voices", map[string]any{"provider": "kokoro"}); err != nil {
		t.Fatal(err)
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

func TestUnconfiguredReadsSendNoToken(t *testing.T) {
	r := start(t)
	if _, err := r.m.suite(suiteDesign).call(context.Background(), "design_providers", nil); err != nil {
		t.Fatal(err)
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
	// Positive control: a suite that requires a token refuses the same read.
	r.design.gate.Require("anything")
	if _, err := r.m.suite(suiteDesign).call(context.Background(), "design_models", nil); err == nil {
		t.Fatal("a suite requiring a token took a read without one")
	}
}
