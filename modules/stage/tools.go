package stage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func decode(in json.RawMessage, v any) error {
	if len(in) == 0 {
		return nil
	}
	if err := json.Unmarshal(in, v); err != nil {
		return errors.New("the input must be a JSON object of the tool's fields")
	}
	return nil
}

// stepsSchema describes the steps for a model: the full vocabulary is in the director's context.
const stepsSchema = `"steps":{"type":"array","maxItems":60,"description":"The steps, each an object with an op: ` +
	`open {view, args?}; click {text | label | selector}; type {label | selector, text}; key {key}; wait {ms ≤ 10000}; ` +
	`wait_text {text, timeout_ms? ≤ 15000}; caption {text, ms 500..10000; shows while the next steps play}; point {text | label; rings it 1.2 s}; ` +
	`scroll {to: top|bottom} or {text}; api {method GET|POST|PUT, path /api/..., body?; seeding only}. At most 60.","items":{"type":"object","required":["op"],"properties":{"op":{"type":"string","enum":["open","click","type","key","wait","wait_text","caption","point","scroll","api"]}}}}`

// Summary is a run in a list: enough to choose, with the failing step when there is one.
type Summary struct {
	ID         string `json:"id"`
	ScenarioID string `json:"scenario_id,omitempty"`
	Title      string `json:"title"`
	Width      int    `json:"width"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Error      string `json:"error,omitempty"`
	Video      bool   `json:"video"`
}

func summaryOf(r Run) Summary {
	return Summary{ID: r.ID, ScenarioID: r.ScenarioID, Title: r.Scenario.Title, Width: r.Width, Status: r.Status,
		CreatedAt: r.CreatedAt, DurationMS: r.DurationMS, Error: r.Error, Video: r.VideoRel != ""}
}

// waitRun polls a run until it has finished or wait is over.
func (m *mod) waitRun(ctx context.Context, id string, wait time.Duration) (Run, error) {
	end := time.Now().Add(wait)
	for {
		run, err := m.st.run(ctx, id)
		if err != nil || finished(run.Status) || time.Now().After(end) {
			return run, err
		}
		select {
		case <-ctx.Done():
			return run, nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (m *mod) tools() []module.Tool {
	return []module.Tool{
		{
			Name: "stage_scenarios", Level: module.LevelRead,
			Description: "The saved Stage scenarios (id, title, description, width, step count, who made it) and the built-in examples. " +
				"Give id for one scenario in full with its steps (an example's id, such as example:tour-of-create, works too).",
			Input: raw(`{"type":"object","properties":{"id":{"type":"string","description":"A scenario id (sc_...) or an example id (example:...)."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ ID string }
				_ = json.Unmarshal(in, &a)
				if a.ID != "" {
					return "Read the Stage scenario " + a.ID
				}
				return "List the Stage scenarios"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					ID string `json:"id"`
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				if id := strings.TrimSpace(a.ID); id != "" {
					if strings.HasPrefix(id, "example:") {
						for _, e := range Examples() {
							if e.ID == id {
								return e, nil
							}
						}
						return nil, errors.New("no example " + id)
					}
					return m.st.scenario(ctx, id)
				}
				list, err := m.st.scenarios(ctx)
				if err != nil {
					return nil, err
				}
				type row struct {
					ID          string `json:"id"`
					Title       string `json:"title"`
					Description string `json:"description,omitempty"`
					Width       int    `json:"width"`
					Steps       int    `json:"steps"`
					CreatedBy   string `json:"created_by"`
					UpdatedAt   string `json:"updated_at"`
				}
				rows := []row{}
				for _, s := range list {
					rows = append(rows, row{s.ID, s.Title, clip(s.Description, 160), s.Width, len(s.Steps), s.CreatedBy, s.UpdatedAt})
				}
				examples := []row{}
				for _, e := range Examples() {
					examples = append(examples, row{e.ID, e.Title, e.Description, e.Width, len(e.Steps), "built-in", ""})
				}
				return map[string]any{"scenarios": rows, "examples": examples}, nil
			},
		},
		{
			Name: "stage_runs", Level: module.LevelRead,
			Description: "Stage runs, newest first, with their status (queued, running, done, failed, cancelled) and error. " +
				"Give id for one run in full: its steps report (each step played, when from the video's start in t_ms, ok or its error) and its files. " +
				"Read the report after a run to find and fix the failing step.",
			Input: raw(`{"type":"object","properties":{"id":{"type":"string","description":"A run id (run_...), for its steps report."},` +
				`"scenario_id":{"type":"string","description":"Only this scenario's runs."},"limit":{"type":"integer","description":"Default 10, at most 50."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ ID string }
				_ = json.Unmarshal(in, &a)
				if a.ID != "" {
					return "Read the Stage run " + a.ID
				}
				return "List the Stage runs"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					ID         string `json:"id"`
					ScenarioID string `json:"scenario_id"`
					Limit      int    `json:"limit"`
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				if a.ID != "" {
					run, err := m.st.run(ctx, strings.TrimSpace(a.ID))
					if err != nil {
						return nil, err
					}
					return m.view(run, true), nil
				}
				if a.Limit <= 0 {
					a.Limit = 10
				}
				runs, err := m.st.runs(ctx, strings.TrimSpace(a.ScenarioID), min(a.Limit, 50))
				if err != nil {
					return nil, err
				}
				out := make([]Summary, 0, len(runs))
				for _, r := range runs {
					out = append(out, summaryOf(r))
				}
				return map[string]any{"runs": out}, nil
			},
		},
		{
			Name: "stage_save", Level: module.LevelWrite,
			Description: "Save a Stage scenario: create one (no id) or replace a saved one's title, description, width and steps (with its id). " +
				"The steps are checked strictly; an error names each bad step and field. Width is 1280 (desktop, 1280×800) or 390 (phone, 390×844).",
			Input: raw(`{"type":"object","required":["title","steps"],"properties":{"id":{"type":"string","description":"The scenario to replace (sc_...); absent makes a new one."},` +
				`"title":{"type":"string"},"description":{"type":"string","description":"What the demo shows, for people."},"width":{"type":"integer","enum":[1280,390]},` + stepsSchema + `}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ ID, Title string }
				_ = json.Unmarshal(in, &a)
				if a.ID != "" {
					return "Update the Stage scenario " + clip(a.Title, 60)
				}
				return "Save a Stage scenario: " + clip(a.Title, 60)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a ScenarioInput
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				sc, err := m.st.saveScenario(ctx, a, "agent", m.now())
				if err != nil {
					return nil, err
				}
				m.changed("", "scenario")
				return map[string]any{"scenario": sc, "estimate_ms": estimateMS(sc.Steps)}, nil
			},
		},
		{
			Name: "stage_run", Level: module.LevelAct,
			Description: "Record a Stage scenario: a saved one (scenario_id) or inline steps (title, width, steps). It plays in a disposable Studio " +
				"(throwaway data, nothing generated or spent) in headless Chrome and records an MP4 and a steps report. One run plays at a time; " +
				"others queue. Waits up to wait_seconds (default 120) and returns the run with its report; if it is still going, returns its id " +
				"(read it later with stage_runs). A failed step fails the run but keeps the recording so far.",
			Input: raw(`{"type":"object","properties":{"scenario_id":{"type":"string"},"title":{"type":"string","description":"For inline steps."},` +
				`"width":{"type":"integer","enum":[1280,390]},` + stepsSchema + `,"wait_seconds":{"type":"integer","minimum":0,"maximum":290,"description":"Default 120."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ ScenarioID, Title string }
				_ = json.Unmarshal(in, &a)
				return "Record the Stage scenario " + clip(a.ScenarioID+a.Title, 60)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					ScenarioID  string `json:"scenario_id"`
					WaitSeconds *int   `json:"wait_seconds"`
					ScenarioInput
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				var snap *Snapshot
				if a.ScenarioID == "" {
					if a.Title == "" {
						a.Title = "Inline scenario"
					}
					s, errs := checkScenario(a.ScenarioInput)
					if len(errs) > 0 {
						return nil, stepsError(errs)
					}
					snap = &s
				}
				run, err := m.enqueue(ctx, strings.TrimSpace(a.ScenarioID), snap, "agent")
				if err != nil {
					return nil, err
				}
				wait := 120
				if a.WaitSeconds != nil {
					wait = min(max(*a.WaitSeconds, 0), 290)
				}
				run, err = m.waitRun(ctx, run.ID, time.Duration(wait)*time.Second)
				if err != nil {
					return nil, err
				}
				if !finished(run.Status) {
					return map[string]any{"id": run.ID, "status": run.Status, "note": "Still " + run.Status + ": read it with stage_runs {id} later."}, nil
				}
				return m.view(run, true), nil
			},
		},
		{
			Name: "stage_open", Level: module.LevelAct,
			Description: "Open a Stage run's video in the Viewer, where the owner can play it and leave marks at moments of it.",
			Input:       raw(`{"type":"object","required":["run_id"],"properties":{"run_id":{"type":"string"}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct {
					RunID string `json:"run_id"`
				}
				_ = json.Unmarshal(in, &a)
				return "Open the Stage run " + clip(a.RunID, 40) + " in the Viewer"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					RunID string `json:"run_id"`
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				if strings.TrimSpace(a.RunID) == "" {
					return nil, errors.New("run_id is required")
				}
				return m.openInViewer(ctx, strings.TrimSpace(a.RunID))
			},
		},
	}
}
