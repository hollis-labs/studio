// Package stage is Studio's Stage module: scripted demos of Studio itself. A scenario is a
// short list of steps (open a view, click, type, caption, point, …). Running one starts a
// disposable, isolated Studio (this binary, with a throwaway HOME and data dir, on its own port,
// its media endpoints dead), plays the steps in headless Chrome at 1280×800 or 390×844, and
// records an MP4 and steps.json with the time of each step. Recordings are kept in the data dir
// and open in the Viewer for timed marks. The director profile writes and runs scenarios. See
// README.md.
package stage

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"
)

//go:embed migrations/*.sql
var migrations embed.FS

// profileFiles is the director profile (profile/): who the app's agent is while Stage is in front.
//
//go:embed all:profile
var profileFiles embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module {
	m := &mod{now: time.Now, disposable: os.Getenv(disposableEnv) == "1"}
	m.startInstance = m.realInstance
	m.startBrowser = m.realBrowser
	return m
}

type mod struct {
	module.Base
	h   module.Host
	st  *store
	now func() time.Time
	r   *runner

	// disposable: this is an instance Stage started; it does not record.
	disposable bool
	// The disposable instance and the browser (fakes in tests).
	startInstance func(ctx context.Context, root string) (instanceHandle, error)
	startBrowser  func(ctx context.Context, root string, width, height int) (browserHandle, error)
	tmpRoot       string // "" is os.TempDir()
	noRealHome    bool   // tests: do not point the instance's assets at the real suites' homes
}

const (
	viewID          = "stage"
	defaultKeepRuns = 50
)

var toolNames = []string{"stage_scenarios", "stage_runs", "stage_save", "stage_run", "stage_open"}

var settings = []module.Setting{
	{Key: "chrome_path", Title: "Chrome", About: "The Chrome or Chromium binary that records. Empty: the first of /usr/bin/google-chrome and /usr/bin/chromium.", Type: module.SettingString, Default: "", Owner: true},
	{Key: "ffmpeg_path", Title: "ffmpeg", About: "The ffmpeg binary that encodes the recordings (H.264). \"ffmpeg\" is the one on PATH.", Type: module.SettingString, Default: "ffmpeg", Owner: true},
	{Key: "keep_runs", Title: "Recordings to keep", About: "How many finished runs (their videos, steps and posters, in Studio's data directory) are kept; the oldest beyond are deleted.", Type: module.SettingInt, Default: defaultKeepRuns, Owner: true, Validate: validKeep},
}

func validKeep(v any) error {
	var n float64
	switch x := v.(type) {
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	case float64:
		n = x
	default:
		return fmt.Errorf("a whole number, got %v", v)
	}
	if n < 1 || n > 1000 {
		return errors.New("between 1 and 1000")
	}
	return nil
}

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "stage", Title: "Stage", Version: "0.1.0",
		About: "Scripted demos of Studio: a scenario of steps played in a disposable Studio in headless Chrome and recorded as an MP4, with the time of each step.",
		Views: []module.View{{
			ID: viewID, Title: "Stage", Icon: "clapperboard", Width: 1240, Height: 800, Menu: true, Bare: true,
			Render: module.Component("stage/main"),
			Describe: func(ctx context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
				ref := "stage:scenarios"
				if r, _ := w.State["ref"].(string); strings.HasPrefix(r, "stage:") {
					ref = r
				}
				extra := map[string]any{}
				if q, err := m.st.withStatus(ctx, statusQueued); err == nil {
					extra["queued"] = len(q)
				}
				if r, err := m.st.withStatus(ctx, statusRunning); err == nil && len(r) > 0 {
					extra["running"] = r[0].ID
				}
				return module.WindowContext{Kind: "data", Ref: ref, Extra: extra}, nil
			},
		}},
		Commands: []module.Command{{
			ID: "stage.open", Title: "Stage: open", Section: "Stage", Keywords: "demo record video scenario screencast director",
			Run: func(ctx context.Context, h module.Host, args map[string]any) (any, error) {
				return h.Desk().Open(ctx, viewID, module.OpenOptions{Args: args})
			},
		}},
		Tools:    m.tools(),
		Store:    &module.Store{Migrations: migrations, Dir: "migrations"},
		Settings: settings,
		Slots: []module.Slot{{
			Name: "stage", About: "scripted demos of Studio: scenarios of steps recorded in a disposable Studio as MP4s",
			Views: []string{viewID},
			Tools: toolNames,
			Where: "the scenarios (stage_scenarios) and the runs with their step reports (stage_runs)",
			Instructions: "Write short scenarios (20 to 60 seconds): open a view, a few captions, point at what matters, click through. " +
				"Save with stage_save, run with stage_run, read the steps report, fix the failing step and run again. " +
				"api steps only seed data in the disposable instance. Never record anything outside it.",
		}},
		Profile: module.ProfileFS(profileFiles, "profile"),
	}
}

func (m *mod) Start(ctx context.Context, h module.Host) error {
	m.h, m.st = h, &store{db: h.Store()}
	m.r = newRunner(m)
	m.routes(h)
	if !m.disposable {
		m.recoverRuns(ctx)
		m.r.start()
		m.r.poke()
	}
	return nil
}

func (m *mod) Stop(context.Context) error {
	if m.r != nil {
		m.r.shutdown()
	}
	return nil
}

func (m *mod) changed(run, status string) {
	m.h.Events().Publish("stage.changed", map[string]any{"run": run, "status": status})
}

// realInstance starts this binary as the disposable instance.
func (m *mod) realInstance(ctx context.Context, root string) (instanceHandle, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find this Studio's binary: %w", err)
	}
	return startInstance(ctx, exe, root, 60*time.Second)
}

func (m *mod) realBrowser(ctx context.Context, root string, width, height int) (browserHandle, error) {
	path, err := findChrome(m.h.Config().String("chrome_path"))
	if err != nil {
		return nil, err
	}
	return startChrome(ctx, path, root, width, height, 30*time.Second)
}

func (m *mod) ffmpegPath() string {
	if s := strings.TrimSpace(m.h.Config().String("ffmpeg_path")); s != "" {
		return s
	}
	return "ffmpeg"
}

// enqueue asks for a run of a scenario (saved, by id) or of a snapshot (inline steps).
func (m *mod) enqueue(ctx context.Context, scenarioID string, snap *Snapshot, by string) (Run, error) {
	if m.disposable {
		return Run{}, errors.New("this is a disposable instance Stage started: it does not record")
	}
	if scenarioID != "" {
		sc, err := m.st.scenario(ctx, scenarioID)
		if err != nil {
			return Run{}, err
		}
		snap = &Snapshot{Title: sc.Title, Description: sc.Description, Width: sc.Width, Steps: sc.Steps}
	}
	if snap == nil {
		return Run{}, errors.New("give a scenario id or the steps")
	}
	run, err := m.st.createRun(ctx, scenarioID, *snap, by, m.now())
	if err != nil {
		return Run{}, err
	}
	m.changed(run.ID, run.Status)
	m.r.poke()
	return run, nil
}

// RunView is a run as the routes and tools return it: the row, its files' URLs, and the steps
// report when asked for.
type RunView struct {
	Run
	VideoURL  string  `json:"video_url,omitempty"`
	StepsURL  string  `json:"steps_url,omitempty"`
	PosterURL string  `json:"poster_url,omitempty"`
	ElapsedMS int64   `json:"elapsed_ms,omitempty"`
	Report    *Report `json:"report,omitempty"`
}

func (m *mod) view(r Run, withReport bool) RunView {
	v := RunView{Run: r}
	base := "/api/m/stage/run/" + r.ID + "/"
	if r.VideoRel != "" {
		v.VideoURL = base + "video"
	}
	if r.StepsRel != "" {
		v.StepsURL = base + "steps"
	}
	if r.PosterRel != "" {
		v.PosterURL = base + "poster"
	}
	if r.Status == statusRunning {
		if t, err := time.Parse(tsLayout, r.StartedAt); err == nil {
			v.ElapsedMS = m.now().Sub(t).Milliseconds()
		}
	}
	if withReport && r.StepsRel != "" {
		if p, _, err := m.runFile(context.Background(), r.ID, "steps"); err == nil {
			if b, err := os.ReadFile(p); err == nil { //nolint:gosec // resolved inside the run's directory
				var rep Report
				if json.Unmarshal(b, &rep) == nil {
					v.Report = &rep
				}
			}
		}
	}
	return v
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var se stepsError
	switch {
	case errors.As(err, &se):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "errors": []StepError(se)})
		return
	case errors.Is(err, errNotFound):
		code = http.StatusNotFound
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func readBody(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStepsJSON+(64<<10))).Decode(v); err != nil {
		return fmt.Errorf("the body must be a JSON object: %w", err)
	}
	return nil
}

// Validation is what the validate route answers.
type Validation struct {
	OK         bool        `json:"ok"`
	Errors     []StepError `json:"errors"`
	Count      int         `json:"count"`
	EstimateMS int         `json:"estimate_ms"`
}

func validate(in ScenarioInput) Validation {
	if in.Title == "" {
		in.Title = "untitled"
	}
	snap, errs := checkScenario(in)
	v := Validation{OK: len(errs) == 0, Errors: errs, Count: len(snap.Steps)}
	if v.Errors == nil {
		v.Errors = []StepError{}
	}
	if v.OK {
		v.EstimateMS = estimateMS(snap.Steps)
	}
	return v
}

func (m *mod) routes(h module.Host) {
	h.Handle("GET /scenarios", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := m.st.scenarios(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"scenarios": list, "examples": Examples(), "disposable": m.disposable})
	}))
	h.Handle("GET /scenario/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, err := m.st.scenario(r.Context(), r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sc)
	}))
	h.Handle("POST /scenarios", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in ScenarioInput
		if err := readBody(w, r, &in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sc, err := m.st.saveScenario(r.Context(), in, "owner", m.now())
		if err != nil {
			writeErr(w, err)
			return
		}
		m.changed("", "scenario")
		writeJSON(w, http.StatusOK, sc)
	}))
	h.Handle("DELETE /scenario/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := m.st.deleteScenario(r.Context(), r.PathValue("id")); err != nil {
			writeErr(w, err)
			return
		}
		m.changed("", "scenario")
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	}))
	h.Handle("POST /validate", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in ScenarioInput
		if err := readBody(w, r, &in); err != nil {
			writeJSON(w, http.StatusOK, Validation{Errors: []StepError{{Message: err.Error()}}})
			return
		}
		writeJSON(w, http.StatusOK, validate(in))
	}))
	h.Handle("POST /run", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ScenarioID string `json:"scenario_id"`
			ScenarioInput
		}
		if err := readBody(w, r, &in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		var snap *Snapshot
		if in.ScenarioID == "" {
			s, errs := checkScenario(in.ScenarioInput)
			if len(errs) > 0 {
				writeErr(w, stepsError(errs))
				return
			}
			snap = &s
		}
		run, err := m.enqueue(r.Context(), in.ScenarioID, snap, "owner")
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m.view(run, false))
	}))
	h.Handle("POST /run/{id}/cancel", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, err := m.r.cancelRun(r.Context(), r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m.view(run, false))
	}))
	h.Handle("POST /run/{id}/open", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := m.openInViewer(r.Context(), r.PathValue("id"))
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	}))
	h.Handle("GET /runs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		runs, err := m.st.runs(r.Context(), r.URL.Query().Get("scenario"), limit)
		if err != nil {
			writeErr(w, err)
			return
		}
		out := make([]RunView, 0, len(runs))
		for _, x := range runs {
			out = append(out, m.view(x, false))
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": out})
	}))
	h.Handle("GET /run/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run, err := m.st.run(r.Context(), r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m.view(run, true))
	}))
	h.Handle("GET /run/{id}/{name}", http.HandlerFunc(m.serveFile))
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
