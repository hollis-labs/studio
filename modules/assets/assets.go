// Package assets is Studio's Assets module: one library of everything the design and audio
// suites have made. It keeps an index of the suites' assets (their listings and full
// provenance manifests, synced in the background), serves their files to the page from
// inside each suite's home only, and gives the agent search, the full record with lineage,
// and a way to open an asset in the Viewer.
//
// It reads the suites and nothing more: the only suite tools it calls are
// <suite>_assets_list and <suite>_assets_get (free reads). Making something new, variations
// included, goes through the media module and its spend limits. See README.md.
package assets

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

//go:embed migrations/*.sql
var migrations embed.FS

// profileFiles is the module's agent profile (profile/): the curator, who the app's agent is
// while the Assets window is in front.
//
//go:embed all:profile
var profileFiles embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module {
	return &mod{now: time.Now, minute: time.Minute, httpClient: &http.Client{}, background: true}
}

type mod struct {
	module.Base
	h          module.Host
	st         *store
	now        func() time.Time
	minute     time.Duration // the unit of sync_minutes (shorter in tests)
	httpClient *http.Client
	// auth is the suites' Warden token provider: the process-wide suiteauth.Default() unless a
	// test set one before Start.
	auth *suiteauth.Provider
	// background runs the sync loop (at start and every sync_minutes). Tests turn it off and
	// sync themselves.
	background bool

	syncMu sync.Mutex // one sync at a time

	mu     sync.Mutex
	status map[string]SuiteStatus

	poke  chan struct{} // sync_minutes changed
	ctx   context.Context
	stop  context.CancelFunc
	done  sync.WaitGroup
	watch func()
}

const (
	defaultDesignURL = "http://127.0.0.1:8110/design-suite"
	defaultAudioURL  = "http://127.0.0.1:8112/audio-suite"
)

var settings = []module.Setting{
	{Key: "design_url", Title: "Design suite endpoint", About: "The design suite's MCP endpoint (streamable HTTP). Only its free reads are called.", Type: module.SettingString, Default: defaultDesignURL, Owner: true, Validate: validURL},
	{Key: "audio_url", Title: "Audio suite endpoint", About: "The audio suite's MCP endpoint (streamable HTTP). Only its free reads are called.", Type: module.SettingString, Default: defaultAudioURL, Owner: true, Validate: validURL},
	{Key: "design_home", Title: "Design suite home", About: "The design suite's home directory on this host (its DESIGN_SUITE_HOME). Asset files are served only from inside it. \"~\" is your home.", Type: module.SettingString, Default: "~/design-suite", Owner: true, Validate: validHome},
	{Key: "audio_home", Title: "Audio suite home", About: "The audio suite's home directory on this host. Asset files are served only from inside it. \"~\" is your home.", Type: module.SettingString, Default: "~/audio-suite", Owner: true, Validate: validHome},
	{Key: "sync_minutes", Title: "Sync every (minutes)", About: "How often the index is brought up to date with the suites. 0: only at start and when asked.", Type: module.SettingInt, Default: 10, Owner: true, Validate: validMinutes},
}

func validURL(v any) error {
	s, _ := v.(string)
	return validEndpoint(s)
}

func validHome(v any) error {
	s, _ := v.(string)
	_, err := expandHome(s)
	return err
}

func validMinutes(v any) error {
	var n float64
	switch x := v.(type) {
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	case float64:
		n = x
	default:
		return fmt.Errorf("a whole number of minutes, got %v", v)
	}
	if n < 0 || n > 1440 {
		return errors.New("between 0 and 1440 minutes")
	}
	return nil
}

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "assets", Title: "Assets", Version: "0.1.0",
		About: "The library of everything the design and audio suites have made: search it, look at an asset with its provenance and lineage, open it in the Viewer.",
		Views: []module.View{{
			ID: "assets", Title: "Assets", Icon: "images", Width: 1180, Height: 760, Menu: true, Bare: true,
			Render: module.Component("assets/library"),
			Describe: func(ctx context.Context, h module.Host, w module.Window) (module.WindowContext, error) {
				ref := "assets:library" // the page reports assets:<suite>/<id> while one is open
				if r, _ := w.State["ref"].(string); strings.HasPrefix(r, "assets:") {
					ref = r
				}
				extra := map[string]any{}
				for _, s := range m.statuses() {
					extra[s.Suite] = map[string]any{"state": s.State, "assets": s.Present}
				}
				return module.WindowContext{Kind: "data", Ref: ref, Extra: extra}, nil
			},
		}},
		Tools:    m.tools(),
		Store:    &module.Store{Migrations: migrations, Dir: "migrations"},
		Settings: settings,
		Slots: []module.Slot{{
			Name: "assets", About: "the library of generated images, vectors, 3D models and audio the design and audio suites have made",
			Views: []string{"assets"},
			Tools: []string{"assets_search", "assets_get", "assets_open"},
			Where: "the asset index (assets_search, assets_get)",
			Instructions: "Look for an existing asset with assets_search before making a new one. Name assets by id. " +
				"Anything new (variations included) is made with the media_* tools, which carry the spend limits.",
		}},
		Profile: module.ProfileFS(profileFiles, "profile"),
	}
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h, m.st, m.status = h, &store{db: h.Store()}, map[string]SuiteStatus{}
	if m.auth == nil {
		m.auth = suiteauth.Default() // read from the environment once, shared by every suite module
	}
	m.poke = make(chan struct{}, 1)
	m.ctx, m.stop = context.WithCancel(context.Background()) //nolint:gosec // kept in m.stop, called by Stop
	m.routes(h)
	m.watch = h.Config().Watch("sync_minutes", func(any) {
		select {
		case m.poke <- struct{}{}:
		default:
		}
	})
	if m.background {
		m.done.Add(1)
		go func() { defer m.done.Done(); m.loop(m.ctx) }()
	}
	return nil
}

func (m *mod) Stop(context.Context) error {
	if m.watch != nil {
		m.watch()
	}
	if m.stop != nil {
		m.stop()
	}
	m.done.Wait()
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (m *mod) routes(h module.Host) {
	h.Handle("GET /search", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f, err := filterOf(q.Get("q"), q.Get("suite"), q.Get("kind"), q.Get("provider"), q.Get("since"), q.Get("sort"),
			atoi(q.Get("limit"), 60), atoi(q.Get("offset"), 0), m.now())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		f.Limit = min(f.Limit, 500)
		if q.Has("ids") {
			f.HasIDs = true
			for _, id := range strings.Split(q.Get("ids"), ",") {
				if id = strings.TrimSpace(id); id != "" && len(f.IDs) < 2000 {
					f.IDs = append(f.IDs, id)
				}
			}
		}
		rows, total, err := m.st.search(r.Context(), f)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		providers, kinds, err := m.st.facets(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"total": total, "assets": rows, "providers": providers, "kinds": kinds, "suites": m.statuses()})
	}))
	h.Handle("GET /status", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"suites": m.statuses()})
	}))
	h.Handle("POST /sync", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// The module's own context: a sync the page asked for finishes even if the page goes.
		writeJSON(w, http.StatusOK, map[string]any{"suites": m.syncAll(m.ctx)})
	}))
	h.Handle("GET /asset/{suite}/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		suite, id := r.PathValue("suite"), r.PathValue("id")
		d, err := m.detail(r.Context(), suite, id)
		if errors.Is(err, errNotFound) && r.URL.Query().Get("fetch") == "1" {
			// Not indexed yet (just made): read its manifest from the suite now.
			if ierr := m.indexOne(r.Context(), suite, id); ierr == nil {
				d, err = m.detail(r.Context(), suite, id)
			}
		}
		if errors.Is(err, errNotFound) {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}))
	h.Handle("GET /file/{suite}/{id}", http.HandlerFunc(m.serveFile))
	h.Handle("POST /open/{suite}/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, err := m.st.get(r.Context(), r.PathValue("suite"), r.PathValue("id"))
		if err != nil || !knownSuite(a.Suite) {
			writeErr(w, http.StatusNotFound, errNotFound)
			return
		}
		out, err := m.openInViewer(r.Context(), a)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}))
}

func atoi(s string, d int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return d
}

// filterOf builds a Filter from its parts as a person or the agent writes them. since is a
// date (2026-11-30), a time (RFC 3339) or an age (7d, 12h).
func filterOf(query, suite, kind, provider, since, sort string, limit, offset int, now time.Time) (Filter, error) {
	f := Filter{Query: strings.TrimSpace(query), Suite: strings.TrimSpace(suite), Kind: strings.TrimSpace(kind),
		Provider: strings.TrimSpace(provider), Sort: strings.TrimSpace(sort), Limit: limit, Offset: offset}
	if f.Suite != "" && !knownSuite(f.Suite) {
		return f, fmt.Errorf("suite is design or audio, not %q", f.Suite)
	}
	switch f.Sort {
	case "", "newest", "oldest", "cost":
	default:
		return f, fmt.Errorf("sort is newest, oldest or cost, not %q", f.Sort)
	}
	s, err := sinceOf(strings.TrimSpace(since), now)
	if err != nil {
		return f, err
	}
	f.Since = s
	return f, nil
}

func sinceOf(s string, now time.Time) (string, error) {
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return ts(t), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return ts(t), nil
	}
	if n, err := strconv.Atoi(strings.TrimRight(s, "dh")); err == nil && n >= 0 && len(s) > 1 {
		switch s[len(s)-1] {
		case 'd':
			return ts(now.Add(-time.Duration(n) * 24 * time.Hour)), nil
		case 'h':
			return ts(now.Add(-time.Duration(n) * time.Hour)), nil
		}
	}
	return "", fmt.Errorf("since is a date (2026-11-30), a time (RFC 3339) or an age (7d, 12h), not %q", s)
}

// Link is an asset named in another's lineage.
type Link struct {
	Suite     string `json:"suite"`
	ID        string `json:"id"`
	Kind      string `json:"kind,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Tool      string `json:"tool,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	// Indexed: the index has it (a parent may be in another suite, the video suite say).
	Indexed bool `json:"indexed"`
	Missing bool `json:"missing,omitempty"`
}

func linkOf(a Asset) Link {
	return Link{Suite: a.Suite, ID: a.ID, Kind: a.Kind, Prompt: clip(a.Prompt, 120), Tool: a.Tool, CreatedAt: a.CreatedAt, Indexed: true, Missing: a.Missing}
}

// Variation is the media call that makes a variation of an asset: the tool and its input,
// for POST /api/m/media/run, so it goes through the media module's spend gate.
type Variation struct {
	Tool    string         `json:"tool"`
	Input   map[string]any `json:"input"`
	Summary string         `json:"summary"`
}

// Detail is one asset with its lineage and what can be done with it.
type Detail struct {
	Asset
	Lineage struct {
		Parents  []Link `json:"parents"`
		Children []Link `json:"children"`
	} `json:"lineage"`
	// FileURL serves the file (when FileAvailable: it is on this host, inside its suite's home).
	FileURL       string     `json:"file_url"`
	FileAvailable bool       `json:"file_available"`
	Variation     *Variation `json:"variation,omitempty"`
	VariationNote string     `json:"variation_note,omitempty"`
}

func fileURL(a Asset) string {
	return "/api/m/assets/file/" + url.PathEscape(a.Suite) + "/" + url.PathEscape(a.ID)
}

func (m *mod) detail(ctx context.Context, suite, id string) (Detail, error) {
	var d Detail
	a, err := m.st.get(ctx, suite, id)
	if err != nil {
		return d, err
	}
	d.Asset = a
	d.Lineage.Parents, d.Lineage.Children = []Link{}, []Link{}
	for _, p := range a.Parents {
		if pa, err := m.st.get(ctx, "", p); err == nil {
			d.Lineage.Parents = append(d.Lineage.Parents, linkOf(pa))
		} else {
			d.Lineage.Parents = append(d.Lineage.Parents, Link{ID: p, Suite: suiteOfID(p)})
		}
	}
	kids, err := m.st.children(ctx, a.ID)
	if err != nil {
		return d, err
	}
	for _, k := range kids {
		d.Lineage.Children = append(d.Lineage.Children, linkOf(k))
	}
	d.FileURL = fileURL(a)
	_, ferr := m.resolveFile(a)
	d.FileAvailable = ferr == nil && !a.Missing
	d.Variation, d.VariationNote = variationOf(a)
	return d, nil
}

// suiteOfID guesses the suite from an id's prefix (ast_ design, aas_ audio, vas_ video).
func suiteOfID(id string) string {
	switch {
	case strings.HasPrefix(id, "ast_"):
		return suiteDesign
	case strings.HasPrefix(id, "aas_"):
		return suiteAudio
	case strings.HasPrefix(id, "vas_"):
		return "video"
	}
	return ""
}

// variationOf is the media call for a variation of a, or why there is none.
//
// The design suite has no variations op: design_edit's ops are edit (a model edit with a
// prompt), remove_bg and upscale, and design_generate takes no parent. So a variation runs
// the source's own request again through media_image_generate: the manifest's params (the
// request as the suite received it: provider, model, size, transparent, style, quality,
// output) and its prompt, one image, no seed. params.model is used over the manifest's
// model, which is the provider's answer (retro-diffusion: "rd_fast" for the request's
// "rd_fast__default"). The suite records no parent for it.
func variationOf(a Asset) (*Variation, string) {
	if a.Suite != suiteDesign || a.Kind != "raster" {
		return nil, "Variations are for design-suite raster images."
	}
	if a.Missing {
		return nil, "The design suite no longer lists this asset."
	}
	if !a.ManifestRead {
		return nil, "Its manifest has not been read yet; sync first."
	}
	if a.Tool != "design_generate" {
		tool := a.Tool
		if tool == "" {
			tool = "an unrecorded tool"
		}
		return nil, "Variations re-run the design_generate request that made an image; this one was made by " + tool + "."
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return nil, "It has no prompt to run again."
	}
	var p map[string]any
	_ = json.Unmarshal(a.Params, &p)
	str := func(k string) string { s, _ := p[k].(string); return strings.TrimSpace(s) }
	in := map[string]any{"prompt": a.Prompt, "n": 1}
	provider := str("provider")
	if provider == "" {
		provider = a.Provider
	}
	if provider == "" || provider == "local" {
		return nil, "It records no generation provider to run again."
	}
	in["provider"] = provider
	model := str("model")
	if model == "" && provider == "openrouter" {
		model = a.Model // openrouter needs one; its manifest model is the request's
	}
	if model != "" {
		in["model"] = model
	}
	size := str("size")
	if size == "" && a.Width != nil && a.Height != nil {
		size = fmt.Sprintf("%dx%d", *a.Width, *a.Height)
	}
	if size != "" {
		in["size"] = size
	}
	if t, ok := p["transparent"].(bool); ok {
		in["transparent"] = t
	}
	for _, k := range []string{"style", "quality", "output"} {
		if v := str(k); v != "" {
			in[k] = v
		}
	}
	parts := []string{provider}
	if model != "" {
		parts = append(parts, model)
	}
	if size != "" {
		parts = append(parts, size)
	}
	return &Variation{Tool: "media_image_generate", Input: in,
		Summary: "One new image from the same request (" + strings.Join(parts, ", ") + ") through media_image_generate, within the Media spend limits."}, ""
}
