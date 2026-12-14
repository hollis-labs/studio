// Package gamedesign exposes detached, deterministic drafts. It has no store,
// media credentials or ability to change the owner's project.
package gamedesign

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
)

//go:embed all:profile
var profileFiles embed.FS

func init() { module.Register(New()) }

type mod struct {
	module.Base
	canvasPending
	target *designTarget
}

func New() module.Module { return &mod{target: configuredTarget()} }

func (m *mod) Manifest() module.Manifest {
	manifest := module.Manifest{
		ID: "gamedesign", Title: "Game Design", Version: "0.1.0",
		About: "Create, explore and refine rooms and districts before exporting a working copy.",
		Views: []module.View{{ID: "gamedesign", Title: "Game Design", Icon: "layout-grid", Width: 1320, Height: 840, Menu: true, Bare: true, Describe: describeWindow, Render: module.Component("gamedesign/main")}},
		Tools: []module.Tool{
			{Name: "game_design_propose", Level: module.LevelRead,
				Description: "Generate three detached diner layouts from a 32-bit seed. No data is fetched, saved or sent.",
				Input:       json.RawMessage(`{"type":"object","additionalProperties":false,"required":["seed"],"properties":{"seed":{"type":"integer","minimum":0,"maximum":4294967295}}}`),
				Run:         propose},
			{Name: "game_design_validate", Level: module.LevelRead,
				Description: "Verify a complete diner pack by replaying its edits and checking geometry, locked items, dependencies and player-safe fields. Returns the verified draft only.",
				Input:       json.RawMessage(`{"type":"object","additionalProperties":false,"required":["pack"],"properties":{"pack":{"type":"object"}}}`),
				Run:         validate},
			navigateTool(), canvasTool(), m.exploreTool(), selectionTool(), suggestionTool(),
		},
		Slots: []module.Slot{{Name: "gamedesign", About: "creating rooms, exploring layouts and refining a design",
			Views: []string{"gamedesign"}, Knowledge: knowledge, Tools: []string{"game_design_navigate", "game_design_canvas", "game_design_explore", "game_design_propose", "game_design_validate", "game_design_selection", "game_design_suggest"},
			Where:        "the focused Game Design furnishing, or an explicit seed or pack from the author",
			Instructions: "Use game_design_navigate for room, district or furnishing selection. Read game_design_canvas. In New or Explore use game_design_explore for visible layouts and multi-item changes. In Refine use selection and suggest. Respect locks and keep export with the author."}},
		Profile: module.ProfileFS(profileFiles, "profile"),
	}
	if m.target != nil {
		tool, result := m.target.tool(), m.target.resultTool()
		manifest.Tools = append(manifest.Tools, tool, result)
		manifest.Slots[0].Tools = append(manifest.Slots[0].Tools, tool.Name, result.Name)
	}
	return manifest
}

func propose(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var req struct {
		Seed *uint32 `json:"seed"`
	}
	if err := engine.Read(bytes.NewReader(in), &req); err != nil || req.Seed == nil {
		return nil, errors.New("supply just an integer seed between 0 and 4294967295")
	}
	return engine.Generate(*req.Seed)
}

func validate(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var req struct {
		Pack json.RawMessage `json:"pack"`
	}
	if err := engine.Read(bytes.NewReader(in), &req); err != nil || len(req.Pack) == 0 {
		return nil, errors.New("supply only the complete pack")
	}
	return engine.Validate(bytes.NewReader(req.Pack))
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	registerExplore(h)
	h.Handle("POST /outcome", route(m.receive))
	h.Handle("GET /proposals", route(func(r *http.Request) (any, error) {
		n, err := strconv.ParseUint(r.URL.Query().Get("seed"), 10, 32)
		if err != nil {
			return nil, errors.New("choose an integer seed between 0 and 4294967295")
		}
		return engine.Generate(uint32(n))
	}))
	h.Handle("POST /validate", route(func(r *http.Request) (any, error) { return engine.Validate(r.Body) }))
	h.Handle("POST /revise", route(func(r *http.Request) (any, error) {
		var req engine.Revision
		if err := engine.Read(r.Body, &req); err != nil {
			return nil, errors.New("provide one pack, a furnishing id and supported edit fields")
		}
		return engine.Revise(req)
	}))
	return nil
}

func route(fn func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := fn(r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			out = map[string]string{"error": err.Error()}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
}
