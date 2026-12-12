package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// runRoute is POST /run {tool, input}: a view's way to make the calls the agent makes (the
// Assets page's Variations), through the very same code path: the tool's own Run, so the
// estimate, the spend gate and its approval card, the suite call and the ledger all apply.
// Only this module's media_* tools run; any other name is a 400 and reaches nothing.
//
// The call runs on a context detached from the request: a page that goes away mid-call
// does not cut a paid call off into an unknown outcome; the ledger settles it as for the
// agent.
func (m *mod) runRoute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool  string          `json:"tool"`
		Input json.RawMessage `json:"input"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the body must be {tool, input}"))
		return
	}
	tool, ok := m.runnable[req.Tool]
	if !ok || !strings.HasPrefix(req.Tool, "media_") {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%q is not a media tool", req.Tool))
		return
	}
	in := req.Input
	if len(in) == 0 || string(in) == "null" {
		in = json.RawMessage(`{}`)
	}
	var obj map[string]any
	if json.Unmarshal(in, &obj) != nil || obj == nil {
		writeErr(w, http.StatusBadRequest, errors.New("input must be a JSON object"))
		return
	}
	out, err := tool.Run(context.WithoutCancel(r.Context()), m.h, in)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// Quote is what POST /estimate returns: a generation tool's pre-call estimate, the day's spend
// and the limits, and whether the spend gate would ask the owner.
type Quote struct {
	Tool            string  `json:"tool"`
	SuiteTool       string  `json:"suite_tool"`
	Provider        string  `json:"provider"`
	Model           string  `json:"model,omitempty"`
	Summary         string  `json:"summary"`
	EstimateUSD     float64 `json:"estimate_usd"`
	Basis           string  `json:"basis"`
	SpendTodayUSD   float64 `json:"spend_today_usd"`
	PerCallLimitUSD float64 `json:"per_call_limit_usd"`
	DailyLimitUSD   float64 `json:"daily_limit_usd"`
	RemainingUSD    float64 `json:"remaining_today_usd"`
	Day             string  `json:"day"`
	// WouldAsk: the gate would show the owner an approval card first; Why says which limit.
	WouldAsk bool   `json:"would_ask"`
	Why      string `json:"why,omitempty"`
	// Missing names the inputs the tool requires that the input lacks: the estimate stands,
	// but the call itself would be refused.
	Missing []string `json:"missing,omitempty"`
	// Kit is the media Kit the call would be pinned to (slug@n), "" for none.
	Kit  string `json:"kit,omitempty"`
	Line string `json:"line"`
}

// estimateRoute is POST /estimate {tool, input}: the pre-call estimate of one generation tool,
// by the very plan the tool runs before its gate (spec.plan, the same narrowing of the input),
// with the day's spend, the limits and whether the gate would ask. It never calls the suite's
// generation tool, records nothing in the ledger and shows no card. The only suite calls it can
// make are free reads: the Kit (design_kit_get) and the plan's own (design_models, for openrouter).
func (m *mod) estimateRoute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool  string          `json:"tool"`
		Input json.RawMessage `json:"input"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the body must be {tool, input}"))
		return
	}
	var sp *spec
	for _, s := range m.specs() {
		if s.name == req.Tool {
			sp = &s
			break
		}
	}
	if sp == nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%q is not a media generation tool", req.Tool))
		return
	}
	in := map[string]any{}
	if len(req.Input) > 0 && string(req.Input) != "null" {
		if json.Unmarshal(req.Input, &in) != nil || in == nil {
			writeErr(w, http.StatusBadRequest, errors.New("input must be a JSON object"))
			return
		}
	}
	q, err := m.quote(r.Context(), *sp, in)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(q)
}

// quote is the estimate and the gate's verdict for one call, as generate would reach them.
func (m *mod) quote(ctx context.Context, sp spec, in map[string]any) (Quote, error) {
	var missing []string
	for _, k := range sp.required {
		if str(in, k) == "" {
			missing = append(missing, k)
		}
	}
	pr, err := m.prepare(ctx, sp, in)
	if err != nil {
		return Quote{}, err
	}
	p := pr.plan
	day, from, to, _ := m.today()
	perCall, daily := m.limits()
	spend, err := m.st.spend(ctx, from, to)
	if err != nil {
		return Quote{}, err
	}
	over := overLimits(p.est.USD, spend, perCall, daily)
	line := fmt.Sprintf("Estimated %s · today %s of %s", money(p.est.USD), money(spend), money(daily))
	return Quote{Tool: sp.name, SuiteTool: sp.suiteTool, Provider: p.provider, Model: p.model, Summary: p.summary, Kit: pr.kit,
		EstimateUSD: p.est.USD, Basis: p.est.Basis, SpendTodayUSD: round4(spend), PerCallLimitUSD: perCall, DailyLimitUSD: daily,
		RemainingUSD: round4(max(0, daily-spend)), Day: day, WouldAsk: over != "", Why: over, Missing: missing, Line: line}, nil
}
