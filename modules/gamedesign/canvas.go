package gamedesign

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
)

// Only the public geometry of the active room crosses into a model turn.
// A window report provides context, never a replacement pack or private notes.
type floorItem struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Locked bool    `json:"locked"`
}
type canvasState struct {
	Window     string           `json:"window"`
	Generation string           `json:"generation"`
	Phase      string           `json:"phase"`
	Seed       uint32           `json:"seed"`
	Selected   string           `json:"selected,omitempty"`
	Items      []floorItem      `json:"items"`
	Catalog    []engine.Fixture `json:"catalog"`
	Bounds     string           `json:"bounds"`
}

var inactive = errors.New("use game_design_navigate with target room if needed. Leave active dialogs and pending reviews with the author")

func readCanvas(ctx context.Context, h module.Host) (canvasState, error) {
	var c canvasState
	if err := ctx.Err(); err != nil {
		return c, err
	}
	w, ok := h.Desk().Focused(ctx)
	if !ok || !w.Focused || w.Module != "gamedesign" || w.View != "gamedesign" || !windowID.MatchString(w.ID) || w.State["kind"] != "data" {
		return c, inactive
	}
	extra, _ := w.State["extra"].(map[string]any)
	c.Window = w.ID
	c.Generation, _ = extra["generation"].(string)
	c.Phase, _ = extra["phase"].(string)
	ref, _ := w.State["ref"].(string)
	if !selectionGeneration.MatchString(c.Generation) {
		return c, inactive
	}
	c.Items = []floorItem{}
	c.Catalog = engine.Catalog()
	c.Bounds = "12 × 8 m. Top-left coordinates, x right and y down. Keep x=5.25..6.75 clear below y=3 and x=5..7 below y=7. No overlaps."
	if c.Phase == "new" && ref == "gamedesign:new" {
		return c, nil
	}
	if (c.Phase != "explore" && c.Phase != "refine") || !roomRef.MatchString(ref) {
		return c, inactive
	}
	seed, ok := extra["seed"].(float64)
	if !ok || seed != float64(uint32(seed)) {
		return c, inactive
	}
	c.Seed = uint32(seed)
	a, ok := extra["items"].([]any)
	if !ok || len(a) > 64 {
		return c, inactive
	}
	selected, _ := w.State["selection"].(string)
	seen := map[string]bool{}
	for _, v := range a {
		o, _ := v.(map[string]any)
		id, _ := o["id"].(string)
		kind, _ := o["type"].(string)
		x, xOK := o["x"].(float64)
		y, yOK := o["y"].(float64)
		locked, lockOK := o["locked"].(bool)
		f, known := findFixture(c.Catalog, kind)
		if !known || !engine.IsFurnishingID(id) || seen[id] || !xOK || !yOK || !lockOK || !validPosition(x, y, f) {
			return c, inactive
		}
		if id == selected {
			c.Selected = id
		}
		c.Items = append(c.Items, floorItem{id, kind, x, y, locked})
		seen[id] = true
	}
	return c, nil
}

type canvasEdit struct {
	Window     string           `json:"window"`
	Generation string           `json:"generation"`
	Action     string           `json:"action"`
	Seed       *uint32          `json:"seed,omitempty"`
	Variant    *int             `json:"variant,omitempty"`
	Edits      []engine.Command `json:"edits,omitempty"`
}

func canvasTool() module.Tool {
	return module.Tool{Name: "game_design_canvas", Level: module.LevelRead, Description: "Read the current Game Design phase, entire visible room, selection, dimensions, locks and supported fixtures. Use before creating or changing a layout.", Input: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`), Run: func(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
		if engine.Read(bytes.NewReader(in), &struct{}{}) != nil {
			return nil, inactive
		}
		return readCanvas(ctx, h)
	}}
}
func (m *mod) exploreTool() module.Tool {
	return module.Tool{Name: "game_design_explore", Level: module.LevelAct, Description: "Change a working room directly in New or Explore. Generate three visible choices from a seed, start blank, or edit multiple fixtures as one undoable step. From New, edit starts on an empty floor. Never saves or exports. Re-read canvas after each result.", Input: json.RawMessage(`{
 "type":"object","additionalProperties":false,"required":["window","generation","action"],
 "properties":{
  "window":{"type":"string"},"generation":{"type":"string"},
  "action":{"type":"string","enum":["generate","blank","edit"]},
  "seed":{"type":"integer","minimum":0,"maximum":4294967295,"description":"For generate or blank. Omit for a fresh random seed."},
  "variant":{"type":"integer","minimum":0,"maximum":2,"description":"Initially selected generated layout, zero based."},
  "edits":{"type":"array","minItems":1,"maxItems":32,"description":"Only for edit. Add uses a catalog type and optional top-left x,y. Move uses id,x,y. Replace uses id,type and optional x,y. Remove uses id.","items":{"type":"object","additionalProperties":false,"required":["op"],"properties":{"op":{"type":"string","enum":["add","move","remove","replace"]},"id":{"type":"string"},"type":{"type":"string"},"x":{"type":"number"},"y":{"type":"number"}}}}
 }}`), Run: m.explore}
}

// Leave no persistent queue. A dropped event or a closed view must not be
// replayed when another project takes focus.
type canvasPending struct{ requests sync.Map }
type outcome struct {
	Undoable bool   `json:"undoable"`
	Request  string `json:"request"`
	Status   string `json:"status"`
	Ref      string `json:"ref,omitempty"`
}

func (m *mod) receive(r *http.Request) (any, error) {
	var result outcome
	if engine.Read(r.Body, &result) != nil {
		return nil, inactive
	}
	ch, ok := m.requests.LoadAndDelete(result.Request)
	if !ok {
		return nil, inactive
	}
	ch.(chan outcome) <- result
	return true, nil
}
func (m *mod) explore(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
	if module.ActorOf(ctx) != module.ActorAgent || module.AgentOf(ctx) != (module.AgentRef{}) {
		return nil, errors.New("only the embedded design agent can update the working canvas")
	}
	var e canvasEdit
	if engine.Read(bytes.NewReader(in), &e) != nil {
		return nil, errors.New("invalid canvas request")
	}
	c, err := readCanvas(ctx, h)
	if err != nil {
		return nil, err
	}
	if c.Generation != e.Generation || c.Window != e.Window {
		return nil, staleSelection
	}
	if c.Phase == "refine" {
		return nil, errors.New("in Refine, suggest a preview for the selected furnishing or ask the author to switch to Explore")
	}
	switch e.Action {
	case "generate", "blank":
		if e.Edits != nil || e.Variant != nil && (e.Action != "generate" || *e.Variant < 0 || *e.Variant > 2) {
			return nil, errors.New("generate or blank requires a seed only, with optional variant for generate")
		}
	case "edit":
		if e.Seed != nil || e.Variant != nil || len(e.Edits) == 0 || len(e.Edits) > 32 {
			return nil, errors.New("supply only the current window, generation, action and edits")
		}
		if err := engine.CheckCommands(e.Edits); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("choose generate, blank or edit")
	}
	id := hex.EncodeToString(randBytes())
	reply := make(chan outcome, 1)
	m.requests.Store(id, reply)
	defer m.requests.Delete(id)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h.Events().Publish("gamedesign.explore", map[string]any{"change": e, "request": id})
	select {
	case receipt := <-reply:
		if receipt.Status != "updated" || !roomRef.MatchString(receipt.Ref) {
			return nil, errors.New("no change made: the room changed or rejected this arrangement. Recheck the canvas, locks and clearances")
		}
		// Surface reports committed page state asynchronously. A fast next tool
		// call must never see the snapshot from before the edit.
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		limit := time.NewTimer(2 * time.Second)
		defer limit.Stop()
		for {
			w, ok := h.Desk().Focused(ctx)
			extra, _ := w.State["extra"].(map[string]any)
			current, _ := extra["generation"].(string)
			if ok && w.ID == c.Window && w.Focused && w.State["ref"] == receipt.Ref &&
				current != c.Generation && selectionGeneration.MatchString(current) && extra["phase"] == "explore" {
				return map[string]any{"status": "updated", "undoable": receipt.Undoable, "saved": false}, nil
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-limit.C:
				return nil, errors.New("canvas accepted the edit but its current state is unknown. Recheck before editing. Do not retry")
			case <-tick.C:
			}
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(7 * time.Second):
		return nil, errors.New("canvas outcome unknown. Inspect the canvas before considering another change")
	}
}
func randBytes() []byte { b := make([]byte, 16); rand.Read(b); return b }
