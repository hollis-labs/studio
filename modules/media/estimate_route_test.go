package media

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func (r *rig) quote(body string) (int, Quote, string) {
	r.t.Helper()
	code, out := r.h.Do("POST", "/estimate", body)
	var q Quote
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(out), &q); err != nil {
			r.t.Fatalf("%s: %v", out, err)
		}
	}
	return code, q, out
}

// paidCalls counts every call to a suite tool that can spend: none may come from an estimate.
func (r *rig) paidCalls() int {
	n := 0
	for _, t := range []string{"design_generate", "design_edit", "design_vectorize"} {
		n += r.design.count(t)
	}
	for _, t := range []string{"audio_tts", "audio_sfx", "audio_music"} {
		n += r.audio.count(t)
	}
	return n
}

// POST /estimate gives the plan's figure for each kind of call, the day's spend and the limits,
// and never reaches a paid suite tool or the ledger.
func TestEstimateRouteQuotesWithoutCalling(t *testing.T) {
	r := start(t)
	cases := []struct {
		body  string
		usd   float64
		basis string
	}{
		{`{"tool":"media_image_generate","input":{"prompt":"a coin","provider":"retro-diffusion","model":"rd_fast__default","size":"64x64"}}`, 0.03, "Retro Diffusion"},
		{`{"tool":"media_image_generate","input":{"prompt":"a coin","provider":"retro-diffusion","model":"rd_fast__default","n":3}}`, 0.09, "x3"},
		{`{"tool":"media_image_generate","input":{"prompt":"an icon","provider":"openai-api","quality":"high","size":"1024x1536"}}`, 0.25, "OpenAI"},
		{`{"tool":"media_image_generate","input":{"prompt":"x","provider":"openrouter","model":"google/gemini-3.1-flash-image"}}`, 0.04, "design_models"},
		{`{"tool":"media_image_generate","input":{"prompt":"x"}}`, 0, "subscription"},
		{`{"tool":"media_sfx","input":{"prompt":"coin pickup","duration_s":1.5,"variations":2}}`, 0.04, "sound effect x2"},
		{`{"tool":"media_voice","input":{"text":"Hello there","provider":"kokoro"}}`, 0, "free"},
		{`{"tool":"media_music","input":{"prompt":"calm loop","provider":"elevenlabs","seconds":30}}`, 0.25, "per minute"},
		{`{"tool":"media_music","input":{"prompt":"calm loop","provider":"lyria"}}`, 0.04, "Lyria"},
		{`{"tool":"media_image_edit","input":{"asset_id":"ast_1","op":"upscale"}}`, 0, "free"},
	}
	for _, c := range cases {
		code, q, out := r.quote(c.body)
		if code != http.StatusOK {
			t.Fatalf("%s: status %d %s", c.body, code, out)
		}
		if q.EstimateUSD != c.usd || !strings.Contains(q.Basis, c.basis) || q.WouldAsk {
			t.Errorf("%s: %+v", c.body, q)
		}
		if q.DailyLimitUSD != 25 || q.PerCallLimitUSD != 10 || q.SpendTodayUSD != 0 || !strings.HasPrefix(q.Line, "Estimated $") {
			t.Errorf("%s: limits %+v", c.body, q)
		}
	}
	if n := r.paidCalls(); n != 0 {
		t.Fatalf("an estimate reached a paid suite tool %d times", n)
	}
	if r.design.count("design_models") != 1 {
		t.Fatalf("design_models read %d times, want 1 (openrouter)", r.design.count("design_models"))
	}
	if rows := r.rows(); len(rows) != 0 {
		t.Fatalf("an estimate wrote the ledger: %+v", rows)
	}
	if len(r.h.CardStore.Shown) != 0 {
		t.Fatal("an estimate showed a card")
	}
}

// The quote says when the gate would ask, and why, counting what today has already spent.
func TestEstimateRouteSaysWhenTheGateWouldAsk(t *testing.T) {
	r := start(t)
	r.design.set(func(f *fakeSuite) { f.cost, f.estimate = 0.03, 0.03 })
	if _, err := r.call("media_image_generate", `{"prompt":"a","provider":"retro-diffusion","model":"rd_fast__default","size":"64x64"}`); err != nil {
		t.Fatal(err)
	}
	r.setting("daily_limit_usd", 0)
	_, q, _ := r.quote(`{"tool":"media_image_generate","input":{"prompt":"b","provider":"retro-diffusion","model":"rd_fast__default"}}`)
	if !q.WouldAsk || !strings.Contains(q.Why, "daily limit") || q.SpendTodayUSD != 0.03 || q.RemainingUSD != 0 {
		t.Fatalf("daily: %+v", q)
	}
	r.setting("daily_limit_usd", 25)
	r.setting("per_call_limit_usd", 0)
	_, q, _ = r.quote(`{"tool":"media_music","input":{"prompt":"b","seconds":120}}`)
	if !q.WouldAsk || !strings.Contains(q.Why, "per-call limit") || q.EstimateUSD != 1 {
		t.Fatalf("per call: %+v", q)
	}
	// A free call is never held.
	_, q, _ = r.quote(`{"tool":"media_voice","input":{"text":"hi"}}`)
	if q.WouldAsk {
		t.Fatalf("free: %+v", q)
	}
	if n := r.design.count("design_generate"); n != 1 {
		t.Fatalf("submits %d, want only the one real call", n)
	}
}

// Missing required inputs are named but still quoted; other tools and bad bodies are a 400.
func TestEstimateRouteRefusesOtherTools(t *testing.T) {
	r := start(t)
	code, q, out := r.quote(`{"tool":"media_image_generate","input":{"provider":"retro-diffusion","model":"rd_fast__default"}}`)
	if code != http.StatusOK || q.EstimateUSD != 0.03 || len(q.Missing) != 1 || q.Missing[0] != "prompt" {
		t.Fatalf("status %d %s", code, out)
	}
	for _, body := range []string{
		`{"tool":"design_generate","input":{"prompt":"x"}}`,
		`{"tool":"media_spend","input":{}}`,
		`{"tool":"media_nope","input":{}}`,
		`{"tool":"","input":{}}`,
		`{"tool":"media_sfx","input":[1]}`,
		`{"tool":"media_sfx","input":"x"}`,
		`not json`,
	} {
		if code, out := r.h.Do("POST", "/estimate", body); code != http.StatusBadRequest || !strings.Contains(out, "error") {
			t.Errorf("%s: status %d %s, want 400", body, code, out)
		}
	}
	// A plan's own refusal is a 422, as for /run.
	if code, out := r.h.Do("POST", "/estimate", `{"tool":"media_image_edit","input":{"asset_id":"a","op":"melt"}}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d %s", code, out)
	}
	if n := r.paidCalls(); n != 0 {
		t.Fatalf("%d paid calls", n)
	}
}
