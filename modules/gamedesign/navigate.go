package gamedesign

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
)

func designScreen(w module.Window) string {
	e, _ := w.State["extra"].(map[string]any)
	ref, _ := w.State["ref"].(string)
	generation, _ := e["generation"].(string)
	if w.State["kind"] != "data" || !selectionGeneration.MatchString(generation) {
		return "unavailable"
	}
	switch e["phase"] {
	case "district":
		if strings.HasPrefix(ref, "gamedesign:district:") {
			return "district"
		}
	case "new":
		if ref == "gamedesign:new" {
			return "new"
		}
	case "explore", "refine":
		if roomRef.MatchString(ref) {
			return e["phase"].(string)
		}
	}
	return "unavailable"
}
func guidance(w module.Window) string {
	switch designScreen(w) {
	case "district":
		return "District plan. No direct district edits. To work on the current room, use game_design_navigate with target room."
	case "new":
		return "New. Read game_design_canvas. Use game_design_explore edit to build on an empty floor, or generate for alternatives."
	case "explore":
		return "Explore. Read game_design_canvas and use existing IDs to edit the room in one undoable batch. Preserve unrelated work."
	case "refine":
		return "Refine. Read game_design_canvas. Use game_design_navigate with target room and an existing id to select a furnishing. Re-read game_design_selection before game_design_suggest. Only the author applies."
	default:
		return "Waiting for an active canvas. Do not close a dialog, comparison or review on the author's behalf."
	}
}
func describeWindow(_ context.Context, _ module.Host, w module.Window) (module.WindowContext, error) {
	return module.WindowContext{Extra: map[string]any{"screen": designScreen(w), "guidance": guidance(w)}}, nil
}
func knowledge(_ context.Context, _ module.Host, s module.Situation) (string, error) {
	for _, w := range s.Windows {
		if w.Focused && w.Module == "gamedesign" && w.View == "gamedesign" {
			return guidance(w), nil
		}
	}
	return "", nil
}
func navigateTool() module.Tool {
	return module.Tool{Name: "game_design_navigate", Level: module.LevelAct,
		Description: "Open or focus Game Design. Show district or return to the working room. New is ready for a room brief. To select a furnishing in a visible room, supply its exact canvas id. Returns fresh canvas. Does not start over, edit, switch phase, open a linked copy, or apply changes.",
		Input:       json.RawMessage(`{"type":"object","additionalProperties":false,"required":["target"],"properties":{"target":{"type":"string","enum":["room","district"]},"id":{"type":"string","minLength":1,"maxLength":32}}}`), Run: navigate}
}
func navigate(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
	if module.ActorOf(ctx) != module.ActorAgent || module.AgentOf(ctx) != (module.AgentRef{}) {
		return nil, errors.New("only the embedded designer may navigate")
	}
	var req struct {
		Target string `json:"target"`
		ID     string `json:"id"`
	}
	if engine.Read(bytes.NewReader(in), &req) != nil || (req.Target != "room" && req.Target != "district") || (req.ID != "" && (req.Target != "room" || !engine.IsFurnishingID(req.ID))) {
		return nil, errors.New("choose room or district. Only a room accepts a furnishing id")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, ok := h.Desk().Focused(ctx)
	if !ok || !w.Focused || w.Module != "gamedesign" || w.View != "gamedesign" {
		extra, _ := w.State["extra"].(map[string]any)
		if ok && (w.Held || w.Composing || w.Dirty || extra["busy"] != nil) {
			return nil, errors.New("leave the author's active work in place")
		}
		var err error
		w, err = h.Desk().Open(ctx, "gamedesign", module.OpenOptions{Reason: "Show the requested Game Design canvas"})
		if err != nil {
			return nil, err
		}
	}
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tick := time.NewTicker(35 * time.Millisecond)
	defer tick.Stop()
	sent := ""
	for {
		live, ok := h.Desk().Focused(ctx)
		if ok && live.ID == w.ID && windowID.MatchString(w.ID) && live.Focused && live.Module == "gamedesign" && live.View == "gamedesign" {
			// Surface counts prefilled draft fields as composing. Stay in this
			// focused window and let the view check actual input focus.
			if live.Held {
				return nil, inactive
			}
			phase := designScreen(live)
			fields, _ := live.State["extra"].(map[string]any)
			g, _ := fields["generation"].(string)
			if phase != "unavailable" && g != sent {
				if phase == "district" {
					if req.Target == "district" {
						return map[string]string{"phase": "district", "guidance": guidance(live)}, nil
					}
					if req.ID != "" {
						return nil, errors.New("navigate to the room first, then select a furnishing from its canvas")
					}
				} else {
					c, err := readCanvas(ctx, h)
					if err != nil || c.Window != w.ID || c.Generation != g {
						return nil, inactive
					}
					if req.Target == "room" {
						if req.ID == "" || c.Selected == req.ID {
							return c, nil
						}
						found := false
						for _, item := range c.Items {
							if item.ID == req.ID {
								found = true
								break
							}
						}
						if !found {
							return nil, errors.New("furnishing absent. Read the current room before selecting")
						}
					}
				}
				if sent != "" {
					return nil, errors.New("the screen changed. Inspect the canvas again")
				}
				sent = g
				h.Events().Publish("gamedesign.navigate", map[string]string{"window": w.ID, "generation": g, "target": req.Target, "id": req.ID})
			}
		}
		select {
		case <-tick.C:
		case <-wait.Done():
			return nil, errors.New("no active destination confirmed. Check the current view or pending review before continuing")
		}
	}
}
