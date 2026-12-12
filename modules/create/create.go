// Package create is Studio's Create module: an opinionated way to make an image, a sound
// effect, a voice line or a piece of music, without the agent. The page reads what the suites
// offer (providers with their cost models, OpenRouter's image models, the voices) through this
// module's free reads, shows the media module's estimate as the inputs change
// (POST /api/m/media/estimate), and generates through POST /api/m/media/run, so the estimate,
// the spend limits, the approval card and the ledger are the media module's own. The results
// are shown through the assets module's file route. See README.md.
//
// The module calls only the suites' free reads (design_providers, design_models,
// audio_providers, audio_voices); its client refuses any other tool. It keeps no store.
package create

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

//go:embed all:profile
var profileFiles embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module {
	return &mod{now: time.Now, httpClient: &http.Client{}, ttl: cacheTTL, cache: map[string]cached{}}
}

// cacheTTL is how long a read of the suites is kept: what they offer changes rarely.
const cacheTTL = 5 * time.Minute

type mod struct {
	module.Base
	h          module.Host
	now        func() time.Time
	httpClient *http.Client
	// auth is the suites' Warden token provider: the process-wide suiteauth.Default() unless a
	// test set one before Start.
	auth *suiteauth.Provider
	ttl  time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at  time.Time
	raw json.RawMessage
}

const (
	defaultDesignURL = "http://127.0.0.1:8110/design-suite"
	defaultAudioURL  = "http://127.0.0.1:8112/audio-suite"
)

var settings = []module.Setting{
	{Key: "design_url", Title: "Design suite endpoint", About: "The design suite's MCP endpoint (streamable HTTP), for its free reads: providers and models. Generation goes through the Media module's own endpoint.", Type: module.SettingString, Default: defaultDesignURL, Owner: true, Validate: validURL},
	{Key: "audio_url", Title: "Audio suite endpoint", About: "The audio suite's MCP endpoint (streamable HTTP), for its free reads: providers and voices. Generation goes through the Media module's own endpoint.", Type: module.SettingString, Default: defaultAudioURL, Owner: true, Validate: validURL},
}

func validURL(v any) error {
	s, _ := v.(string)
	return validEndpoint(s)
}

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "create", Title: "Create", Version: "0.1.0",
		About: "Make an image, a sound effect, a voice line or music: the estimate as you go, generation through the Media module's spend limits, the result in place.",
		Views: []module.View{{
			ID: "create", Title: "Create", Icon: "sparkles", Width: 1120, Height: 760, Menu: true, Bare: true,
			Render: module.Component("create/studio"),
			Describe: func(_ context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
				ref := "create:image" // the page reports create:<mode>, and the asset in front
				if r, _ := w.State["ref"].(string); strings.HasPrefix(r, "create:") {
					ref = r
				}
				extra := map[string]any{}
				if s, ok := w.State["selection"]; ok {
					extra["showing"] = s
				}
				return module.WindowContext{Kind: "data", Ref: ref, Extra: extra}, nil
			},
		}},
		Settings: settings,
		Slots: []module.Slot{{
			Name: "create", About: "making images, sound effects, voice and music in the Create window, within the owner's spend limits",
			Views: []string{"create"},
			Tools: []string{"media_image_generate", "media_sfx", "media_voice", "media_music", "media_spend", "assets_search", "assets_get", "assets_open", "projects_list"},
			Where: "the media ledger (media_spend) and the asset library (assets_search)",
			Instructions: "The Create window works without you: help with prompts, providers and choices. " +
				"Anything you make goes through the media_* tools; say the cost line from the result. " +
				"Over a limit the owner is asked on a card; explain, and do not try again unasked.",
		}},
		Profile: module.ProfileFS(profileFiles, "profile"),
	}
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h = h
	if m.auth == nil {
		m.auth = suiteauth.Default() // read from the environment once, shared by every suite module
	}
	h.Handle("GET /options", http.HandlerFunc(m.optionsRoute))
	h.Handle("GET /models", http.HandlerFunc(m.modelsRoute))
	h.Handle("GET /voices", http.HandlerFunc(m.voicesRoute))
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// read is a suite read through the cache: kept for ttl per endpoint, tool and arguments.
// Failures are not kept, so a suite that comes back is read at once.
func (m *mod) read(ctx context.Context, suite, tool string, args map[string]any) (json.RawMessage, error) {
	c := m.suite(suite)
	a, _ := json.Marshal(args)
	key := c.endpoint + "\x00" + tool + "\x00" + string(a)
	m.mu.Lock()
	if e, ok := m.cache[key]; ok && m.now().Sub(e.at) < m.ttl {
		m.mu.Unlock()
		return e.raw, nil
	}
	m.mu.Unlock()
	raw, err := c.call(ctx, tool, args)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.cache[key] = cached{at: m.now(), raw: raw}
	m.mu.Unlock()
	return raw, nil
}

// ImageProvider is one of the design suite's providers, as design_providers describes it.
type ImageProvider struct {
	ID           string   `json:"id"`
	Available    bool     `json:"available"`
	Reason       string   `json:"reason,omitempty"`
	Outputs      []string `json:"outputs"`
	Transparency bool     `json:"transparency"`
	Latency      string   `json:"latency,omitempty"`
	CostModel    string   `json:"cost_model"`
	Status       string   `json:"status,omitempty"`
}

// AudioProvider is one of the audio suite's providers for one kind of work.
type AudioProvider struct {
	ID        string             `json:"id"`
	Available bool               `json:"available"`
	Reason    string             `json:"reason,omitempty"`
	Cost      string             `json:"cost,omitempty"`
	Note      string             `json:"note,omitempty"`
	Models    map[string]float64 `json:"models,omitempty"`
}

// Options is what GET /options returns: the providers the page may offer, with why any are
// left out, and each suite's error when it could not be read.
type Options struct {
	Image       []ImageProvider `json:"image"`
	ImageOut    []ImageProvider `json:"image_left_out"`
	ImageError  string          `json:"image_error,omitempty"`
	Voice       []AudioProvider `json:"voice"`
	Music       []AudioProvider `json:"music"`
	SFX         []AudioProvider `json:"sfx"`
	AudioOut    []AudioProvider `json:"audio_left_out"`
	AudioError  string          `json:"audio_error,omitempty"`
	CachedForS  int             `json:"cached_for_s"`
	Description string          `json:"description"`
}

// imageOrder is the order the page offers image providers in: the cheap pixel-art ones and
// the subscription first, then the per-image ones. Any provider not named here follows.
var imageOrder = []string{"retro-diffusion", "codex-imagegen", "openai-api", "openrouter", "google-api", "pixellab", "recraft"}

func rank(order []string, id string) int {
	for i, o := range order {
		if o == id {
			return i
		}
	}
	return len(order)
}

func (m *mod) options(ctx context.Context) Options {
	o := Options{Image: []ImageProvider{}, ImageOut: []ImageProvider{}, Voice: []AudioProvider{}, Music: []AudioProvider{},
		SFX: []AudioProvider{}, AudioOut: []AudioProvider{}, CachedForS: int(m.ttl.Seconds()),
		Description: "Providers the design and audio suites report as available, read through their free reads."}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		raw, err := m.read(ctx, suiteDesign, "design_providers", map[string]any{})
		if err != nil {
			o.ImageError = err.Error()
			return
		}
		var d struct {
			Providers map[string]ImageProvider `json:"providers"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			o.ImageError = "design_providers: " + err.Error()
			return
		}
		for id, p := range d.Providers {
			p.ID = id
			if p.Outputs == nil {
				p.Outputs = []string{}
			}
			if p.Available {
				o.Image = append(o.Image, p)
			} else {
				o.ImageOut = append(o.ImageOut, p)
			}
		}
		byRank := func(ps []ImageProvider) {
			sort.Slice(ps, func(i, j int) bool {
				ri, rj := rank(imageOrder, ps[i].ID), rank(imageOrder, ps[j].ID)
				if ri != rj {
					return ri < rj
				}
				return ps[i].ID < ps[j].ID
			})
		}
		byRank(o.Image)
		byRank(o.ImageOut)
	}()
	go func() {
		defer wg.Done()
		raw, err := m.read(ctx, suiteAudio, "audio_providers", map[string]any{})
		if err != nil {
			o.AudioError = err.Error()
			return
		}
		var a map[string]json.RawMessage
		if err := json.Unmarshal(raw, &a); err != nil {
			o.AudioError = "audio_providers: " + err.Error()
			return
		}
		pick := func(kind string, order []string) []AudioProvider {
			out := []AudioProvider{}
			var ps map[string]AudioProvider
			if json.Unmarshal(a[kind], &ps) != nil {
				return out
			}
			for id, p := range ps {
				p.ID = id
				if p.Available {
					out = append(out, p)
				} else {
					o.AudioOut = append(o.AudioOut, p)
				}
			}
			sort.Slice(out, func(i, j int) bool {
				ri, rj := rank(order, out[i].ID), rank(order, out[j].ID)
				if ri != rj {
					return ri < rj
				}
				return out[i].ID < out[j].ID
			})
			return out
		}
		o.Voice = pick("voice", []string{"kokoro", "elevenlabs", "gemini", "openai"})
		o.Music = pick("music", []string{"lyria", "elevenlabs"})
		o.SFX = pick("sfx", []string{"elevenlabs"})
	}()
	wg.Wait()
	return o
}

func (m *mod) optionsRoute(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, m.options(r.Context()))
}

// Model is one of a provider's image models (design_models).
type Model struct {
	ID          string   `json:"id"`
	EstimateUSD *float64 `json:"estimate_usd"`
	ObservedUSD *float64 `json:"observed_cost_usd"`
	Outputs     []string `json:"outputs,omitempty"`
}

// modelsRoute is GET /models?provider=openrouter: the provider's image models with the suite's
// pre-submit estimate for each. design_models covers openrouter only.
func (m *mod) modelsRoute(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))
	if provider == "" {
		provider = "openrouter"
	}
	if provider != "openrouter" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "design_models lists openrouter's models only"})
		return
	}
	raw, err := m.read(r.Context(), suiteDesign, "design_models", map[string]any{"provider": provider, "limit": 200})
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": err.Error()})
		return
	}
	var d struct {
		Models []Model `json:"models"`
		Note   string  `json:"note"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "design_models: " + err.Error()})
		return
	}
	if d.Models == nil {
		d.Models = []Model{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "models": d.Models, "note": d.Note})
}

// Voice is one voice a TTS provider offers.
type Voice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Detail     string `json:"detail,omitempty"`
	PreviewURL string `json:"preview_url,omitempty"`
}

var voiceProviders = map[string]bool{"kokoro": true, "elevenlabs": true, "gemini": true, "openai": true}

// voicesRoute is GET /voices?provider=: the provider's voices as a list. audio_voices answers
// in three shapes: ElevenLabs a list of the account's voices, Kokoro a list of names, and
// Gemini and OpenAI a line of prose naming their fixed voices (the names are read from it).
func (m *mod) voicesRoute(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))
	if !voiceProviders[provider] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provider is kokoro, elevenlabs, gemini or openai"})
		return
	}
	args := map[string]any{"provider": provider}
	if provider == "elevenlabs" {
		args["limit"] = 100
	}
	raw, err := m.read(r.Context(), suiteAudio, "audio_voices", args)
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": err.Error()})
		return
	}
	voices, note := parseVoices(raw)
	writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "voices": voices, "note": note})
}

func parseVoices(raw json.RawMessage) ([]Voice, string) {
	var d struct {
		Voices json.RawMessage `json:"voices"`
		Note   string          `json:"note"`
	}
	out := []Voice{}
	if json.Unmarshal(raw, &d) != nil {
		return out, ""
	}
	var rich []struct {
		VoiceID    string            `json:"voice_id"`
		Name       string            `json:"name"`
		Category   string            `json:"category"`
		Labels     map[string]string `json:"labels"`
		PreviewURL string            `json:"preview_url"`
	}
	if json.Unmarshal(d.Voices, &rich) == nil && len(rich) > 0 && rich[0].VoiceID != "" {
		for _, v := range rich {
			var parts []string
			for _, k := range []string{"gender", "age", "accent", "use_case"} {
				if s := v.Labels[k]; s != "" {
					parts = append(parts, strings.ReplaceAll(s, "_", " "))
				}
			}
			out = append(out, Voice{ID: v.VoiceID, Name: v.Name, Detail: strings.Join(parts, " · "), PreviewURL: v.PreviewURL})
		}
		return out, d.Note
	}
	var names []string
	if json.Unmarshal(d.Voices, &names) == nil {
		for _, n := range names {
			out = append(out, Voice{ID: n, Name: n})
		}
		return out, d.Note
	}
	var prose string
	if json.Unmarshal(d.Voices, &prose) == nil {
		return namesIn(prose), strings.TrimSpace(prose)
	}
	return out, d.Note
}

// namesIn reads the voice names from a line such as "Kore Puck Charon ... (30 prebuilt); style
// via the text" or "alloy ash ballad; `instructions` sets delivery": the words before the first
// ";" or "(" that are plain names.
func namesIn(s string) []Voice {
	if i := strings.IndexAny(s, ";("); i >= 0 {
		s = s[:i]
	}
	out := []Voice{}
	for _, f := range strings.Fields(s) {
		if f == "" || strings.Trim(f, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_-") != "" {
			continue
		}
		out = append(out, Voice{ID: f, Name: f})
	}
	return out
}

func statusOf(err error) int {
	var se *SuiteError
	if errors.As(err, &se) {
		return http.StatusBadGateway
	}
	if errors.Is(err, errUnreachable) || errors.Is(err, suiteauth.ErrNoToken) {
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}
