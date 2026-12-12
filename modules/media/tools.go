package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

// A call's two waits: for the owner on a card, and for the suite's job to finish.
const (
	defaultOwnerWait = 10 * time.Minute
	maxOwnerWait     = time.Hour
	defaultJobWait   = 5 * time.Minute
	maxJobWait       = 30 * time.Minute
	jobPollStep      = 60 // seconds per job_get (the suites cap a wait at 120)
)

// waitProps are in every generation tool's schema.
const waitProps = `"timeout_seconds":{"type":"integer","description":"How long to wait for the owner when the call needs their approval (over a spend limit). Default 600, at most 3600."},` +
	`"wait_seconds":{"type":"integer","description":"How long to wait for the suite's job to finish. Default 300, at most 1800. A job still running then is returned with status running and its job_id; the ledger records its cost when it ends."}`

// projectProps are in every generation tool's schema too: what the call is recorded under.
const projectProps = `"project":{"type":"string","description":"The slug of the project the call is for (projects_list names them). Absent: the current project, if any. \"\" or \"none\": no project."},` +
	`"tags":{"type":"array","items":{"type":"string"},"description":"Tags for the call (buckets such as sandbox, homebrew, game-dev), recorded with the project's own tags."},`

// kitImageProps and kitVoiceProps are in the schemas of the tools that take a media Kit.
const kitImageProps = `"kit":{"type":"string","description":"A media Kit (the project's style bible, design_kit_list names them): slug or slug@n. Absent: the project's Kit, if it has one. \"none\": no Kit. The Kit's image_defaults fill provider, model, size, quality and seed you leave out. media_image_edit: op edit only."},` +
	`"identity":{"type":"string","description":"With a Kit: the identity id (a character, mascot, location or prop) whose block and reference images go with the prompt."},` +
	`"variant":{"type":"string","description":"With a Kit: the style variant id (default: the Kit's default variant)."},` +
	`"framing":{"type":"string","description":"With a Kit: the framing guide id (default: the guide whose aspect matches the size)."},`

const kitVoiceProps = `"kit":{"type":"string","description":"A media Kit: slug or slug@n. Absent: the project's Kit, if it has one. \"none\": no Kit."},` +
	`"character":{"type":"string","description":"With a Kit: the voice_cast id; its provider, voice, model and settings fill what you leave out."},`

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// spec is one generation tool: which suite tool it calls, the arguments it passes through
// (named as the suite names them), and how it estimates and describes a call.
type spec struct {
	name, suite, suiteTool string
	pass                   []string
	required               []string
	// kit is how the call uses a media Kit: kitImage, kitEdit (op edit only), kitVoice, or ""
	// (the suite tool takes no kit: it is never sent).
	kit string
	// plan reads the input (already narrowed to pass) and returns the provider and model it
	// names, a short summary of the request and the estimate. An error refuses the call.
	plan func(ctx context.Context, in map[string]any) (plan, error)
}

type plan struct {
	provider, model, summary string
	est                      Estimate
}

func str(in map[string]any, k string) string {
	s, _ := in[k].(string)
	return strings.TrimSpace(s)
}

func num(in map[string]any, k string) float64 {
	f, _ := in[k].(float64)
	return f
}

func intOr(in map[string]any, k string, d int) int {
	if f, ok := in[k].(float64); ok {
		return int(f)
	}
	return d
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func (m *mod) specs() []spec {
	return []spec{
		{name: "media_image_generate", suite: suiteDesign, suiteTool: "design_generate", required: []string{"prompt"}, kit: kitImage,
			pass: []string{"prompt", "provider", "model", "size", "transparent", "n", "style", "quality", "output", "seed"},
			plan: func(ctx context.Context, in map[string]any) (plan, error) {
				p := or(str(in, "provider"), "codex-imagegen")
				n := clampN(intOr(in, "n", 1), 1, 4)
				est := m.imageEstimate(ctx, p, str(in, "model"), str(in, "quality"), or(str(in, "size"), "1024x1024"), str(in, "output"), n)
				return plan{provider: p, model: str(in, "model"), est: est,
					summary: fmt.Sprintf("%s (%s, %s x%d)", clip(str(in, "prompt"), 120), p, or(str(in, "size"), "1024x1024"), n)}, nil
			}},
		{name: "media_image_edit", suite: suiteDesign, suiteTool: "design_edit", required: []string{"asset_id", "op"}, kit: kitEdit,
			pass: []string{"asset_id", "op", "prompt", "mask_asset_id", "provider", "model", "quality", "method", "tolerance", "color", "factor"},
			plan: func(ctx context.Context, in map[string]any) (plan, error) {
				op := str(in, "op")
				switch op {
				case "remove_bg", "upscale":
					return plan{provider: "local", model: op, summary: op + " " + str(in, "asset_id"),
						est: Estimate{0, "local operation in the design suite: free"}}, nil
				case "edit":
					if str(in, "prompt") == "" {
						return plan{}, errors.New("op edit needs a prompt")
					}
					p := or(str(in, "provider"), "openai-api")
					// The suite estimates an edit as one image of the provider's default size.
					est := m.imageEstimate(ctx, p, str(in, "model"), str(in, "quality"), "1024x1024", "raster", 1)
					return plan{provider: p, model: str(in, "model"), est: est,
						summary: fmt.Sprintf("edit %s: %s (%s)", str(in, "asset_id"), clip(str(in, "prompt"), 110), p)}, nil
				}
				return plan{}, errors.New("op must be edit, remove_bg or upscale")
			}},
		{name: "media_vectorize", suite: suiteDesign, suiteTool: "design_vectorize", required: []string{"asset_id"},
			pass: []string{"asset_id", "method", "options"},
			plan: func(_ context.Context, in map[string]any) (plan, error) {
				meth := or(str(in, "method"), "vtracer")
				return plan{provider: "local", model: meth, summary: "vectorize " + str(in, "asset_id") + " (" + meth + ")",
					est: Estimate{0, "local tracing in the design suite: free"}}, nil
			}},
		{name: "media_voice", suite: suiteAudio, suiteTool: "audio_tts", required: []string{"text"}, kit: kitVoice,
			pass: []string{"text", "provider", "voice", "speed", "instructions", "model", "lang", "stability", "style"},
			plan: func(_ context.Context, in map[string]any) (plan, error) {
				p := or(str(in, "provider"), "kokoro")
				return plan{provider: p, model: str(in, "model"), est: ttsEstimate(p, str(in, "text")),
					summary: fmt.Sprintf("%s (%s, %s, %d chars)", clip(str(in, "text"), 100), p, or(str(in, "voice"), "default voice"), len([]rune(str(in, "text"))))}, nil
			}},
		{name: "media_sfx", suite: suiteAudio, suiteTool: "audio_sfx", required: []string{"prompt"},
			pass: []string{"prompt", "duration_s", "loop", "variations", "prompt_influence"},
			plan: func(_ context.Context, in map[string]any) (plan, error) {
				n := clampN(intOr(in, "variations", 1), 1, 4)
				return plan{provider: "elevenlabs", model: "eleven_text_to_sound_v2", est: sfxEstimate(n),
					summary: fmt.Sprintf("%s (x%d)", clip(str(in, "prompt"), 120), n)}, nil
			}},
		{name: "media_music", suite: suiteAudio, suiteTool: "audio_music", required: []string{"prompt"},
			pass: []string{"prompt", "provider", "seconds", "vocals", "model"},
			plan: func(_ context.Context, in map[string]any) (plan, error) {
				p := or(str(in, "provider"), "elevenlabs")
				secs := num(in, "seconds")
				length := "default length"
				if secs > 0 {
					length = fmt.Sprintf("%gs", secs)
				}
				return plan{provider: p, model: str(in, "model"), est: musicEstimate(p, str(in, "model"), secs),
					summary: fmt.Sprintf("%s (%s, %s)", clip(str(in, "prompt"), 110), p, length)}, nil
			}},
	}
}

var toolText = map[string]struct{ desc, props string }{
	"media_image_generate": {
		"Generate images with the design suite (design_generate). The only way to make paid images: the call is estimated, checked against the owner's spend limits (over a limit, the owner is asked on a card first) and recorded with its cost. " +
			"provider: codex-imagegen (default, subscription, no per-call cost), openrouter (any image model, set model; see design_models), openai-api, google-api, recraft (output vector gives SVG), retro-diffusion and pixellab (pixel art). " +
			"retro-diffusion takes its style in model, not style: rd_fast__default ($0.03), rd_plus__default (default, $0.06) or rd_pro__default ($0.18); sizes up to 256x256. " +
			"Waits for the job and returns the assets with cost_usd, cost_is_estimate, spend_today_usd and a one-line cost.",
		`"prompt":{"type":"string"},"provider":{"type":"string","description":"codex-imagegen (default), openrouter, openai-api, google-api, recraft, retro-diffusion, pixellab"},` +
			`"model":{"type":"string","description":"openrouter: the image model (see design_models); retro-diffusion: the style, e.g. rd_fast__default; google-api: the model"},"size":{"type":"string","description":"WxH, e.g. 1024x1024 (default)"},"transparent":{"type":"boolean"},` +
			`"n":{"type":"integer","description":"Images, 1-4. Default 1."},"style":{"type":"string"},"quality":{"type":"string","description":"openai-api: low, medium (default) or high"},` +
			`"output":{"type":"string","description":"recraft: vector (default) or raster"},"seed":{"type":"integer"},` + kitImageProps},
	"media_image_edit": {
		"Edit a design-suite asset (design_edit), within the owner's spend limits. op edit (a model edit with a prompt; paid; add mask_asset_id to inpaint) or the free local ops remove_bg and upscale. Returns the new asset with its cost.",
		`"asset_id":{"type":"string"},"op":{"type":"string","enum":["edit","remove_bg","upscale"]},"prompt":{"type":"string"},"mask_asset_id":{"type":"string"},` +
			`"provider":{"type":"string","description":"op edit: openai-api (default), google-api, openrouter"},"model":{"type":"string"},"quality":{"type":"string"},` +
			`"method":{"type":"string","description":"remove_bg: color or alpha; upscale: nearest, lanczos or mitchell"},"tolerance":{"type":"integer"},"color":{"type":"string"},"factor":{"type":"integer"},` + kitImageProps},
	"media_vectorize": {
		"Trace a raster design-suite asset into SVG (design_vectorize; local and free, recorded in the ledger at $0).",
		`"asset_id":{"type":"string"},"method":{"type":"string","description":"vtracer (default, colour) or potrace (silhouette)"},"options":{"type":"object"},`},
	"media_voice": {
		"Speak text with the audio suite (audio_tts), within the owner's spend limits. provider kokoro (default, local, free), elevenlabs (best; paid per character), gemini, openai. Returns the audio asset with its cost.",
		`"text":{"type":"string"},"provider":{"type":"string","description":"kokoro (default), elevenlabs, gemini, openai"},"voice":{"type":"string"},"speed":{"type":"number"},` +
			`"instructions":{"type":"string","description":"openai: delivery"},"model":{"type":"string"},"lang":{"type":"string"},"stability":{"type":"number"},"style":{"type":"number"},` + kitVoiceProps},
	"media_sfx": {
		"Make sound effects with the audio suite (audio_sfx, ElevenLabs; paid per take), within the owner's spend limits. Be specific about material, size, distance and character. Returns the assets with their cost.",
		`"prompt":{"type":"string"},"duration_s":{"type":"number","description":"0.5-30"},"loop":{"type":"boolean"},"variations":{"type":"integer","description":"1-4 takes"},"prompt_influence":{"type":"number"},`},
	"media_music": {
		"Make music with the audio suite (audio_music), within the owner's spend limits. provider elevenlabs (default; 3-600 s, paid per minute) or lyria (about 30 s clips). Instrumental unless vocals is true. Returns the asset with its cost.",
		`"prompt":{"type":"string"},"provider":{"type":"string","description":"elevenlabs (default) or lyria"},"seconds":{"type":"number"},"vocals":{"type":"boolean"},"model":{"type":"string"},`},
}

func (m *mod) tools() []module.Tool {
	var out []module.Tool
	for _, sp := range m.specs() {
		txt := toolText[sp.name]
		req, _ := json.Marshal(sp.required)
		// Act level on purpose: the policy decides when the owner is asked (the approval card
		// over a limit). At write level the chat would ask before every call as well.
		out = append(out, module.Tool{
			Name: sp.name, Level: module.LevelAct, Description: txt.desc,
			Input: raw(`{"type":"object","required":` + string(req) + `,"properties":{` + txt.props + projectProps + waitProps + `}}`),
			Describe: func(in json.RawMessage) string {
				var a map[string]any
				_ = json.Unmarshal(in, &a)
				what := str(a, "prompt")
				if what == "" {
					what = or(str(a, "text"), str(a, "asset_id"))
				}
				return sp.suiteTool + ": " + clip(what, 80)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				return m.generate(ctx, sp, in)
			},
		})
	}
	out = append(out, module.Tool{
		Name: "media_estimate", Level: module.LevelRead,
		Description: "What a media_* generation call would cost, before making it: the estimate and its basis, today's spend, the limits, and would_ask (the owner's approval card would come first, and why). Free: it calls no paid tool and records nothing. Give the tool name and the same input you would give it.",
		Input:       raw(`{"type":"object","required":["tool"],"properties":{"tool":{"type":"string","description":"A media generation tool, e.g. media_image_generate"},"input":{"type":"object","description":"The input you would give that tool"}}}`),
		Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
			var a struct {
				Tool  string         `json:"tool"`
				Input map[string]any `json:"input"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, errors.New("the input must be {tool, input}")
			}
			for _, sp := range m.specs() {
				if sp.name == a.Tool {
					if a.Input == nil {
						a.Input = map[string]any{}
					}
					return m.quote(ctx, sp, a.Input)
				}
			}
			return nil, fmt.Errorf("%q is not a media generation tool", a.Tool)
		},
	})
	out = append(out, module.Tool{
		Name: "media_spend", Level: module.LevelRead,
		Description: "What paid media generation has cost: today's spend against the per-call and daily limits (the owner's day_timezone), " +
			"and the spend of a period (today unless since says otherwise) by provider, by project and by tag, narrowed to a project or a tag when given, " +
			"with the recent calls (their cost, status, project and tags).",
		Input: raw(`{"type":"object","properties":{"limit":{"type":"integer","description":"Recent calls to list. Default 20, at most 200."},` +
			`"project":{"type":"string","description":"Only this project's calls (its slug), or none for the calls made under no project."},` +
			`"tag":{"type":"string","description":"Only the calls with this tag."},` +
			`"since":{"type":"string","description":"The period: today (default), all, a date (2026-11-30), a time (RFC 3339) or an age (7d is today and the six days before, 12h)."}}}`),
		Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
			var a struct {
				Limit   int    `json:"limit"`
				Project string `json:"project"`
				Tag     string `json:"tag"`
				Since   string `json:"since"`
			}
			_ = json.Unmarshal(in, &a)
			if a.Limit <= 0 {
				a.Limit = 20
			}
			return m.summary(ctx, min(a.Limit, 200), Filter{Project: a.Project, Tag: a.Tag, Since: a.Since})
		},
	})
	return out
}

// Result is what a generation tool returns.
type Result struct {
	Status          string         `json:"status"` // done | running | denied
	CallID          string         `json:"call_id"`
	Approval        string         `json:"approval,omitempty"` // auto | owner
	Message         string         `json:"message,omitempty"`
	JobID           string         `json:"job_id,omitempty"`
	Result          map[string]any `json:"result,omitempty"`
	AssetIDs        []string       `json:"asset_ids,omitempty"`
	CostUSD         float64        `json:"cost_usd"`
	CostIsEstimate  bool           `json:"cost_is_estimate"`
	CostNote        string         `json:"cost_note,omitempty"`
	EstimateUSD     float64        `json:"estimate_usd"`
	EstimateBasis   string         `json:"estimate_basis"`
	SpendTodayUSD   float64        `json:"spend_today_usd"`
	DailyLimitUSD   float64        `json:"daily_limit_usd"`
	PerCallLimitUSD float64        `json:"per_call_limit_usd"`
	// Project is the slug the call was recorded under ("" for none), ProjectName its name, and
	// Tags the tags recorded with it.
	Project     string   `json:"project,omitempty"`
	ProjectName string   `json:"project_name,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Kit is the media Kit the call was pinned to (slug@n), "" for none.
	Kit  string `json:"kit,omitempty"`
	Cost string `json:"cost"`
}

func money(v float64) string {
	if v > 0 && v < 0.01 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// costLine is the one line shown with every result: "Cost $0.04 (today $1.20 of $25.00)", or
// with the project the call was made under, "Cost $0.04 · Glitch (today $1.20 of $25.00)".
// Today and the limit are the whole day's: the limits are not per project.
func costLine(cost float64, estimate bool, today, limit float64, project string) string {
	c := money(cost)
	if estimate && cost > 0 {
		c = "~" + c + " (estimate)"
	}
	if project != "" {
		c += " · " + project
	}
	return fmt.Sprintf("Cost %s (today %s of %s)", c, money(today), money(limit))
}

func (m *mod) finishResult(ctx context.Context, r *Result) {
	_, from, to, _ := m.today()
	spend, _ := m.st.spend(ctx, from, to)
	r.PerCallLimitUSD, r.DailyLimitUSD = m.limits()
	r.SpendTodayUSD = round4(spend)
	r.Cost = costLine(r.CostUSD, r.CostIsEstimate, r.SpendTodayUSD, r.DailyLimitUSD, r.ProjectName)
}

// generate is one paid-generation call, start to end: estimate, check the limits (asking the
// owner over them), call the suite, wait for the job, record the cost.
func (m *mod) generate(ctx context.Context, sp spec, input json.RawMessage) (any, error) {
	var in map[string]any
	if err := json.Unmarshal(input, &in); err != nil || in == nil {
		return nil, errors.New("the input must be a JSON object")
	}
	for _, k := range sp.required {
		if str(in, k) == "" {
			return nil, fmt.Errorf("%s is required", k)
		}
	}
	ownerWait := waitFor(in, "timeout_seconds", defaultOwnerWait, maxOwnerWait)
	jobWait := waitFor(in, "wait_seconds", defaultJobWait, maxJobWait)

	pr, err := m.prepare(ctx, sp, in)
	if err != nil {
		return nil, err
	}
	args, p, proj := pr.args, pr.plan, pr.proj
	proj.kit = pr.kit
	base := Call{Suite: sp.suite, Tool: sp.suiteTool, Provider: p.provider, Model: p.model, Summary: p.summary,
		EstimateUSD: p.est.USD, CostNote: "estimate: " + p.est.Basis, Project: proj.Slug, Tags: proj.Tags, Kit: pr.kit}

	// The gate: the check and the in-flight row it adds are one step.
	m.gate.Lock()
	day, from, to, _ := m.today()
	perCall, daily := m.limits()
	spend, err := m.st.spend(ctx, from, to)
	if err != nil {
		m.gate.Unlock()
		return nil, err
	}
	over := overLimits(p.est.USD, spend, perCall, daily)
	var row Call
	if over == "" {
		base.Day, base.Status = day, StatusAuto
		row, err = m.st.insert(ctx, base, m.now())
		if err == nil {
			m.claim(row.ID)
		}
	}
	m.gate.Unlock()
	if err != nil {
		return nil, err
	}

	approval := "auto"
	if over != "" {
		ok, card, why := m.askOwner(ctx, sp, p, spend, perCall, daily, over, ownerWait)
		base.Day, base.CardID = day, card
		if !ok {
			base.Status, base.Error = StatusDenied, why
			row, err = m.st.insert(context.WithoutCancel(ctx), base, m.now())
			if err != nil {
				return nil, err
			}
			m.changed(row.ID, StatusDenied)
			r := &Result{Status: "denied", CallID: row.ID, EstimateUSD: p.est.USD, EstimateBasis: p.est.Basis, CostIsEstimate: true,
				Message: fmt.Sprintf("Not run: %s. Estimated %s; %s. Nothing was sent to the suite and nothing was spent.", why, money(p.est.USD), over)}
			proj.into(r)
			m.finishResult(ctx, r)
			r.Cost = fmt.Sprintf("Cost $0.00, not run (today %s of %s)", money(r.SpendTodayUSD), money(r.DailyLimitUSD))
			return r, nil
		}
		base.Status = StatusByOwner
		row, err = m.st.insert(context.WithoutCancel(ctx), base, m.now())
		if err != nil {
			return nil, err
		}
		m.claim(row.ID)
		approval = "owner"
	}
	defer m.release(row.ID)
	m.changed(row.ID, row.Status)
	return m.execute(ctx, sp, row, args, p, proj, approval, jobWait)
}

// prepared is a call made ready to estimate and run: the suite's arguments (narrowed to the
// spec's pass list, with the Kit and the defaults it fills), the plan, the project and the Kit
// ref the call is pinned to ("" for none).
type prepared struct {
	args map[string]any
	plan plan
	proj project
	kit  string
}

// prepare is what generate and the estimate share, so the figure shown before a call is the
// figure the gate checks: the project, then its Kit (which may fill the provider, model, size,
// quality or voice the estimate prices), then the plan.
func (m *mod) prepare(ctx context.Context, sp spec, in map[string]any) (prepared, error) {
	args := map[string]any{}
	for _, k := range sp.pass {
		if v, ok := in[k]; ok && v != nil {
			args[k] = v
		}
	}
	proj, err := m.projectOf(ctx, in)
	if err != nil {
		return prepared{}, err
	}
	ref, err := m.applyKit(ctx, sp, in, args, proj)
	if err != nil {
		return prepared{}, err
	}
	p, err := sp.plan(ctx, args)
	if err != nil {
		return prepared{}, err
	}
	if ref != "" {
		p.summary += " · kit " + ref
	}
	return prepared{args: args, plan: p, proj: proj, kit: ref}, nil
}

func waitFor(in map[string]any, k string, d, hi time.Duration) time.Duration {
	s := intOr(in, k, 0)
	if s <= 0 {
		return d
	}
	return min(time.Duration(s)*time.Second, hi)
}

// overLimits says which limit a call would pass, or "" when it is within both. A free call
// is never held.
func overLimits(est, spend, perCall, daily float64) string {
	if est <= 0 {
		return ""
	}
	var why []string
	if est > perCall+1e-9 {
		why = append(why, fmt.Sprintf("the estimate %s is over the per-call limit %s", money(est), money(perCall)))
	}
	if spend+est > daily+1e-9 {
		why = append(why, fmt.Sprintf("today's spend %s plus %s would pass the daily limit %s", money(spend), money(est), money(daily)))
	}
	return strings.Join(why, ", and ")
}

// askOwner shows the blocking approval card and waits for the answer: approved, the card's
// id, and the reason when not.
func (m *mod) askOwner(ctx context.Context, sp spec, p plan, spend, perCall, daily float64, over string, wait time.Duration) (bool, string, string) {
	summary := fmt.Sprintf("%s via %s: %s. Estimated cost %s (%s). Today's spend %s of the %s daily limit; per-call limit %s. Asked because %s.",
		sp.name, sp.suiteTool, p.summary, money(p.est.USD), p.est.Basis, money(spend), money(daily), money(perCall), over)
	payload, _ := json.Marshal(map[string]any{
		"summary": summary, "requested_by": "media",
		"changes": []map[string]string{
			{"label": "Estimated cost", "after": money(p.est.USD)},
			{"label": "Today's spend", "before": money(spend), "after": money(spend + p.est.USD)},
			{"label": "Daily limit", "after": money(daily)},
			{"label": "Per-call limit", "after": money(perCall)},
		},
		"callouts": []map[string]string{{"tone": "warning", "title": "Over the spend limit", "detail": over}},
	})
	risk := "medium"
	if p.est.USD > perCall {
		risk = "high"
	}
	card, err := m.h.Cards().Show(ctx, module.Card{
		Kind: "approval", Title: fmt.Sprintf("Spend ~%s on %s?", money(p.est.USD), sp.name), Source: "media",
		Risk: risk, Blocking: true, Payload: payload, ExpiresAt: m.now().Add(wait).UTC().Format(time.RFC3339),
	})
	if err != nil {
		return false, "", "the approval card could not be shown: " + err.Error()
	}
	done, err := m.await(ctx, card.ID, wait)
	if err != nil || done.Status == "" {
		_, _ = m.h.Cards().End(context.WithoutCancel(ctx), card.ID, "expired")
		return false, card.ID, "the owner did not answer the approval card in time"
	}
	if approved(done) {
		return true, card.ID, ""
	}
	if done.Status == "submitted" {
		return false, card.ID, "the owner denied it"
	}
	return false, card.ID, "the approval card was " + done.Status
}

func approved(c module.Card) bool {
	if c.Status != "submitted" || c.Outcome == nil || len(c.Outcome.Decisions) == 0 {
		return false
	}
	for _, d := range c.Outcome.Decisions {
		if d.Action != "approve" {
			return false
		}
	}
	return true
}

// await waits for the card to close, at most wait. Cards().Await returns when the card closes
// or ctx ends; a card returned still open is read again after a pause, so a host whose Await
// returns early is waited out the same way.
func (m *mod) await(ctx context.Context, id string, wait time.Duration) (module.Card, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		c, err := m.h.Cards().Await(ctx, id)
		if err == nil && c.Status != "" {
			return c, nil
		}
		select {
		case <-ctx.Done():
			return c, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// job is a suite job as *_job_get returns it.
type job struct {
	raw      map[string]any
	JobID    string   `json:"job_id"`
	Status   string   `json:"status"`
	CostUSD  *float64 `json:"cost_usd"`
	AssetIDs []string `json:"asset_ids"`
	Error    string   `json:"error"`
	// A synchronous result (vectorize, a local edit) names one asset.
	AssetID string `json:"asset_id"`
	// A submit answers with the suite's own estimate.
	Estimate *float64 `json:"estimated_cost_usd"`
}

func (j job) finished() bool { return j.Status == "succeeded" || j.Status == "failed" }

func parseJob(b json.RawMessage) (job, error) {
	var j job
	if err := json.Unmarshal(b, &j); err != nil {
		return j, err
	}
	_ = json.Unmarshal(b, &j.raw)
	return j, nil
}

func (m *mod) jobGet(ctx context.Context, suite, id string, wait int) (job, error) {
	b, err := m.suite(suite).call(ctx, suite+"_job_get", map[string]any{"job_id": id, "wait_seconds": wait})
	if err != nil {
		return job{}, err
	}
	return parseJob(b)
}

// execute calls the suite for an approved row and settles the row.
func (m *mod) execute(ctx context.Context, sp spec, row Call, args map[string]any, p plan, proj project, approval string, jobWait time.Duration) (any, error) {
	keep := context.WithoutCancel(ctx)
	b, err := m.suite(sp.suite).call(ctx, sp.suiteTool, args)
	var j job
	if err == nil {
		j, err = parseJob(b)
	}
	if err != nil {
		m.settle(keep, row, nil, err)
		return nil, callError(sp, err)
	}
	if j.JobID == "" || j.finished() || j.Status == "" {
		// A synchronous result: the asset is made and the call is over.
		if j.Status == "" {
			j.Status = "succeeded"
		}
		if j.AssetID != "" && len(j.AssetIDs) == 0 {
			j.AssetIDs = []string{j.AssetID}
		}
		// With no reported cost, settle records the estimate (0 for the local, free tools).
	} else {
		est := 0.0
		if j.Estimate != nil {
			est = *j.Estimate
		}
		if err := m.st.submitted(keep, row.ID, j.JobID, est, m.now()); err != nil {
			m.h.Log().Warn("media: recording the job id failed", "call", row.ID, "err", err)
		}
		row.JobID = j.JobID
		j = m.waitJob(ctx, sp.suite, j, jobWait)
	}
	if !j.finished() {
		r := &Result{Status: "running", CallID: row.ID, Approval: approval, JobID: row.JobID, Result: j.raw,
			CostUSD: max(p.est.USD, ptr(j.Estimate)), CostIsEstimate: true, EstimateUSD: p.est.USD, EstimateBasis: p.est.Basis,
			Message: "The job is still running in the suite. Its cost counts at the estimate until it ends; the ledger records the actual cost then. Check it with " + sp.suite + "_job_get."}
		proj.into(r)
		m.finishResult(keep, r)
		return r, nil
	}
	settled := m.settle(keep, row, &j, nil)
	if j.Status == "failed" {
		return nil, callError(sp, &SuiteError{Tool: sp.suiteTool, Msg: or(clip(j.Error, 300), "the job failed")})
	}
	r := &Result{Status: "done", CallID: row.ID, Approval: approval, JobID: row.JobID, Result: j.raw, AssetIDs: j.AssetIDs,
		CostUSD: ptr(settled.ActualUSD), CostIsEstimate: settled.CostIsEstimate, CostNote: settled.CostNote,
		EstimateUSD: p.est.USD, EstimateBasis: p.est.Basis}
	proj.into(r)
	m.finishResult(keep, r)
	return r, nil
}

func ptr(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

// waitJob polls the job until it ends, wait runs out or ctx ends.
func (m *mod) waitJob(ctx context.Context, suite string, j job, wait time.Duration) job {
	deadline := time.Now().Add(wait)
	for !j.finished() && ctx.Err() == nil {
		left := int(math.Ceil(time.Until(deadline).Seconds()))
		if left <= 0 {
			break
		}
		next, err := m.jobGet(ctx, suite, j.JobID, min(left, jobPollStep))
		if err != nil {
			var se *SuiteError
			if errors.As(err, &se) {
				return job{JobID: j.JobID, Status: "failed", Error: se.Msg}
			}
			select { // the suite is briefly away: try again
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		j = next
	}
	return j
}

// settle records a row's outcome: failed on an error or a failed job, else done with the
// cost the suite reported. It returns the row as recorded.
func (m *mod) settle(ctx context.Context, row Call, j *job, callErr error) Call {
	f := finish{}
	status := StatusDone
	switch {
	case callErr != nil:
		status = StatusFailed
		f.err = callErr.Error()
		if errors.Is(callErr, suiteauth.ErrNoToken) {
			// No Warden token for the suite: the call was never sent.
			f.note = "no Warden token could be minted for the suite, so nothing was sent: nothing was charged"
		} else if errors.Is(callErr, errNotSent) {
			// The session never opened, so the call was never sent: nothing can have been charged.
			f.note = "the suite could not be reached and nothing was sent: nothing was charged"
		} else if errors.Is(callErr, errUnreachable) || errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) {
			// Whether the suite ran it is unknown: count it at the estimate.
			status = StatusUnknown
			f.note = "the request did not complete; whether the suite ran it is unknown, so it counts at the estimate"
		} else {
			f.note = "refused by the suite: nothing was charged"
		}
	case j.Status == "failed":
		status = StatusFailed
		f.err = or(j.Error, "the job failed")
		f.note = "the job failed: the suite logs no charge"
		f.assets = j.AssetIDs
	default:
		f.actual, f.assets = j.CostUSD, j.AssetIDs
		if f.actual == nil {
			v := row.EstimateUSD
			f.actual = &v
			f.note = "estimate: the suite reported no cost"
		} else {
			f.note, f.provider, f.model = m.costNote(ctx, row, j)
		}
		v := round4(*f.actual)
		f.actual = &v
	}
	if err := m.st.finish(ctx, row.ID, status, f, m.now()); err != nil && !errors.Is(err, errSettled) {
		m.h.Log().Warn("media: settling a call failed", "call", row.ID, "err", err)
	}
	m.changed(row.ID, status)
	got, err := m.st.get(ctx, row.ID)
	if err != nil {
		return row
	}
	return got
}

// reported are the providers whose cost the suites take from the provider's own bill (or
// that cost nothing); any other figure is the suite's table estimate.
var reported = map[string]string{
	"openrouter": "OpenRouter usage.cost", "pixellab": "PixelLab reported usage", "retro-diffusion": "Retro Diffusion balance_cost",
	"codex-imagegen": "subscription: no per-call cost", "kokoro": "local: free", "local": "local: free",
}

// costNote reads the first asset's manifest (a free read) for the suite's note on the cost,
// its provider and its model; without it, the note is the module's knowledge of the provider.
func (m *mod) costNote(ctx context.Context, row Call, j *job) (note, provider, model string) {
	if len(j.AssetIDs) > 0 {
		c, cancel := context.WithTimeout(ctx, estimateTimeout)
		defer cancel()
		if b, err := m.suite(row.Suite).call(c, row.Suite+"_assets_get", map[string]any{"asset_id": j.AssetIDs[0]}); err == nil {
			var mf struct {
				CostNote string `json:"cost_note"`
				Provider string `json:"provider"`
				Model    string `json:"model"`
			}
			if json.Unmarshal(b, &mf) == nil {
				provider, model = mf.Provider, mf.Model
				if mf.CostNote != "" {
					return clip(mf.CostNote, 200), provider, model
				}
			}
		}
	}
	if n, ok := reported[row.Provider]; ok {
		return n, provider, model
	}
	return "suite figure; may be a table estimate", provider, model
}

// callError is what the agent is told when the suite refused or failed a call.
func callError(sp spec, err error) error {
	var se *SuiteError
	if errors.As(err, &se) {
		return fmt.Errorf("%s: the %s suite refused or failed the call (%s): %s. Nothing is counted against today's spend", sp.name, sp.suite, sp.suiteTool, se.Msg)
	}
	if errors.Is(err, suiteauth.ErrNoToken) {
		return fmt.Errorf("%s: %w. Nothing is counted against today's spend", sp.name, err)
	}
	if errors.Is(err, errUnreachable) {
		return fmt.Errorf("%s: %v. Check the %s suite endpoint in the Media settings", sp.name, err, sp.suite)
	}
	return fmt.Errorf("%s: %w", sp.name, err)
}
