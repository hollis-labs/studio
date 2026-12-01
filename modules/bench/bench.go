// Package bench is Studio's Component Workbench: one of Surface's gallery specimens framed live
// in the real theme, in the palette, mode, type style and viewport the designer picks (or two
// side by side), with marks pinned to regions of the frame, a design reviewer profile for the
// agent, and the feedback exported as a note. See README.md.
//
// The frames are the app's own specimen page (web/specimen.html, mountSpecimen from
// @hollis-labs/surface-page/gallery). The catalogue is catalogue.json, generated from the same
// package. Marks are the core's (ref bench:<specimen id>). The module keeps no store; it reads
// one public URL shape (the registry item's file at Studio's pinned Surface ref) for bench_source.
package bench

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/surface/module"
)

//go:embed all:profile
var profileFiles embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module {
	cat, err := loadCatalogue(catalogueJSON)
	if err != nil {
		panic(err) // catalogue.json is generated and embedded; a broken one is a build error
	}
	return &mod{
		cat:        cat,
		now:        time.Now,
		httpClient: &http.Client{Timeout: 15 * time.Second, CheckRedirect: noRedirects},
		sources:    map[string]Source{},
	}
}

type mod struct {
	module.Base
	h          module.Host
	cat        *Catalogue
	now        func() time.Time
	httpClient *http.Client

	mu      sync.Mutex
	sources map[string]Source
}

const view = "bench"

var tools = []string{"bench_open", "bench_specimens", "bench_marks", "bench_mark", "bench_export", "bench_source"}

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "bench", Title: "Component Workbench", Version: "0.1.0",
		About: "Preview any of Surface's gallery specimens live in the real theme, in any palette, mode, type style and viewport, mark what you see, and export the feedback as a note.",
		Views: []module.View{{
			ID: view, Title: "Component Workbench", Icon: "swatch-book", Width: 1280, Height: 820, Menu: true, Bare: true,
			Render:   module.Component("bench/main"),
			Describe: m.describe,
		}},
		Tools: m.tools(),
		Slots: []module.Slot{{
			Name: "bench", About: "reviewing Surface components in the Component Workbench: a gallery specimen framed live in a palette, mode, type style and viewport",
			Views: []string{view},
			Tools: tools,
			Where: "the specimen catalogue (bench_specimens), the marks on a specimen (bench_marks) and its registry source (bench_source)",
			Instructions: "The context block says which specimen is in front and in which look (palette, mode, type, viewport; frame B when comparing). " +
				"Read the component's source with bench_source before judging it. Point at what you mean with bench_mark, a box in fractions of the frame. " +
				"Propose changes in prose and code snippets; never edit Surface or Studio files. Export with bench_export when asked.",
		}},
		Profile: module.ProfileFS(profileFiles, "profile"),
	}
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h = h
	h.Handle("GET /catalogue", http.HandlerFunc(m.catalogueRoute))
	h.Handle("POST /markdown", http.HandlerFunc(m.markdownRoute))
	h.Handle("POST /export", http.HandlerFunc(m.exportRoute))
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// catalogueRoute is GET /catalogue: catalogue.json as embedded, for the view.
func (m *mod) catalogueRoute(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(catalogueJSON)
}

func readExport(w http.ResponseWriter, r *http.Request) (ExportRequest, error) {
	var req ExportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		return req, errors.New("the body must be {specimen, a: {palette, theme, type, viewport}, b?}")
	}
	return req, nil
}

// markdownRoute is POST /markdown: the feedback's Markdown, for "Copy as markdown".
func (m *mod) markdownRoute(w http.ResponseWriter, r *http.Request) {
	req, err := readExport(w, r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	f, err := m.feedbackFor(r.Context(), req)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// exportRoute is POST /export: the feedback made a note (notes.new), which opens it.
func (m *mod) exportRoute(w http.ResponseWriter, r *http.Request) {
	req, err := readExport(w, r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	out, err := m.export(r.Context(), req)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Args are what a bench window keeps in its args: the specimen, frame A's look, and frame B's
// with whether it is shown.
type Args struct {
	Specimen string `json:"specimen"`
	A        Look   `json:"a"`
	Compare  bool   `json:"compare,omitempty"`
	B        *Look  `json:"b,omitempty"`
}

func argsOf(raw map[string]any) Args {
	var a Args
	if b, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return a
}

func (a Args) toMap() map[string]any {
	out := map[string]any{}
	if b, err := json.Marshal(a); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// benchWindow is the bench window on the desk, if one is open.
func (m *mod) benchWindow(ctx context.Context) (module.Window, bool) {
	for _, w := range m.h.Desk().Windows(ctx) {
		if w.View == view {
			return w, true
		}
	}
	return module.Window{}, false
}

// describe is what the agent is told about a bench window: the specimen and the looks in front.
func (m *mod) describe(ctx context.Context, h module.Host, w module.Window) (module.WindowContext, error) {
	a := argsOf(w.Args)
	s, ok := m.cat.Specimen(a.Specimen)
	if !ok {
		return module.WindowContext{Kind: "data", Ref: "bench:", Extra: map[string]any{"showing": "no specimen chosen yet"}}, nil
	}
	extra := map[string]any{"specimen": s.ID, "title": s.Title, "section": s.Section}
	if s.Item != "" {
		extra["item"] = s.Item
	}
	if s.Variant != "" {
		extra["variant"] = s.Variant
	}
	if s.State != "" {
		extra["state"] = s.State
	}
	la, _ := m.cat.normal(a.A)
	if a.Compare && a.B != nil {
		lb, _ := m.cat.normal(*a.B)
		extra["frame_a"] = m.cat.Describe(la)
		extra["frame_b"] = m.cat.Describe(lb)
	} else {
		extra["look"] = m.cat.Describe(la)
	}
	if marks, err := h.Marks().List(ctx, ref(s.ID)); err == nil {
		n := 0
		for _, mk := range marks {
			if mk.Status != "resolved" {
				n++
			}
		}
		extra["open_marks"] = n
	}
	sel, _ := w.State["selection"].(string)
	return module.WindowContext{Kind: "data", Ref: ref(s.ID), Selection: strings.TrimSpace(sel), Extra: extra}, nil
}
