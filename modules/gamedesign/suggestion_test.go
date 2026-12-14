package gamedesign

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

// Surface's in-memory test desk does not accept page reports. Supply a focused
// snapshot while keeping the rest of the real module host and event bus.
type testDesk struct {
	module.Desk
	win module.Window
}

func (d *testDesk) Focused(context.Context) (module.Window, bool) { return d.win, d.win.ID != "" }

type testHost struct {
	*moduletest.Host
	desk *testDesk
}

func (h *testHost) Desk() module.Desk { return h.desk }

const generation = "0f5e9f06-6ec4-44da-8dd6-11ff22dd33aa"

func roomHost(t *testing.T) *testHost {
	h := moduletest.Start(t, New())
	return &testHost{Host: h, desk: &testDesk{Desk: h.Desk(), win: module.Window{
		ID: "gamedesign-1", Module: "gamedesign", View: "gamedesign", Focused: true, Title: "private-title",
		State: map[string]any{
			"kind": "data", "ref": "gamedesign:diner-" + strings.Repeat("a", 64), "selection": "lamp-west",
			"extra": map[string]any{"type": "prop.lamp", "x": 0.35, "y": 0.35, "locked": false, "generation": generation, "private": "do-not-echo"},
		},
	}}}
}

func (h *testHost) read(t *testing.T) selectedItem {
	t.Helper()
	value, err := selection(t.Context(), h, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	return value.(selectedItem)
}
func marshalTool(t *testing.T, value any) json.RawMessage {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestPreviewEventIsScopedAndNeverApplies(t *testing.T) {
	h := roomHost(t)
	item := h.read(t)
	body := string(marshalTool(t, item))
	if strings.Contains(body, "private-title") || strings.Contains(body, "do-not-echo") || !strings.Contains(body, "prop.lamp.lantern") || !strings.Contains(body, generation) {
		t.Fatal("only the scoped furnishing and catalog may be shown")
	}
	x, y, kind := 0.85, 0.35, "prop.lamp.lantern"
	request := suggestion{selectionKey: item.selectionKey, Type: &kind, X: &x, Y: &y, Reason: "  Make the entrance easier to spot.  "}
	var preview map[string]any
	stop := h.Events().Subscribe("gamedesign.suggestion", func(ev module.Event) {
		if ev.Topic != "gamedesign.suggestion" {
			t.Error("unexpected scope")
		}
		if err := json.Unmarshal(ev.Data, &preview); err != nil {
			t.Error(err)
		}
	})
	defer stop()
	out, err := suggest(module.WithActor(t.Context(), module.ActorAgent), h, marshalTool(t, request))
	if err != nil {
		t.Fatal(err)
	}
	if preview["window"] != "gamedesign-1" || preview["id"] != "lamp-west" || preview["generation"] != generation ||
		preview["ref"] != item.Ref || preview["type"] != kind || preview["x"] != x || preview["y"] != y ||
		preview["reason"] != "Make the entrance easier to spot." || preview["locked"] != nil || preview["apply"] != nil {
		t.Fatal("invalid preview event")
	}
	if out.(map[string]any)["applied"] != false || h.read(t).Type != "prop.lamp" {
		t.Fatal("a preview cannot apply changes")
	}
}

func TestSuggestionRefusesStaleAndLockedScopes(t *testing.T) {
	for name, change := range map[string]func(*module.Window){
		"missing":        func(w *module.Window) { *w = module.Window{} },
		"focus":          func(w *module.Window) { w.Focused = false },
		"another module": func(w *module.Window) { w.Module = "other" },
		"another view":   func(w *module.Window) { w.View = "other" },
		"another window": func(w *module.Window) { w.ID = "gamedesign-2" },
		"revision":       func(w *module.Window) { w.State["ref"] = "gamedesign:diner-" + strings.Repeat("b", 64) },
		"selection":      func(w *module.Window) { w.State["selection"] = "lamp-east" },
		"reselected": func(w *module.Window) {
			w.State["extra"].(map[string]any)["generation"] = "f604159b-1c54-48db-8955-8ebdab3cf554"
		},
		"locked": func(w *module.Window) { w.State["extra"].(map[string]any)["locked"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			h := roomHost(t)
			req := suggestion{selectionKey: h.read(t).selectionKey, Type: new("prop.lamp.lantern"), Reason: "Show the alternate lamp."}
			change(&h.desk.win)
			stop := h.Events().Subscribe("gamedesign", func(module.Event) { t.Error("published a stale request") })
			defer stop()
			if _, err := suggest(t.Context(), h, marshalTool(t, req)); err == nil {
				t.Error("accepted a stale request")
			}
			if name == "locked" && !h.read(t).Locked {
				t.Error("selection must show a locked item as locked")
			}
		})
	}
}

func TestSelectionRefusesUntrustedReport(t *testing.T) {
	h := roomHost(t)
	if _, err := selection(t.Context(), h, json.RawMessage(`{"window":"other"}`)); err == nil {
		t.Fatal("caller chose a nonfocused window")
	}
	for key, value := range map[string]any{"generation": "private", "locked": "false", "type": "pick-anything", "x": -1.0, "y": 15.0} {
		h := roomHost(t)
		h.desk.win.State["extra"].(map[string]any)[key] = value
		if _, err := selection(t.Context(), h, json.RawMessage(`{}`)); !errors.Is(err, noSelection) {
			t.Errorf("accepted invalid %s", key)
		}
	}
	for key, value := range map[string]any{"ref": "gamedesign:district:1", "selection": "private", "extra": nil, "kind": "document"} {
		h := roomHost(t)
		h.desk.win.State[key] = value
		if _, err := selection(t.Context(), h, json.RawMessage(`{}`)); !errors.Is(err, noSelection) {
			t.Errorf("accepted invalid %s", key)
		}
	}
}

func TestSuggestionRefusesUnexpectedFieldsAndBadEdits(t *testing.T) {
	h := roomHost(t)
	stop := h.Events().Subscribe("gamedesign", func(module.Event) { t.Error("unexpected event") })
	defer stop()
	prefix := strings.TrimSuffix(string(marshalTool(t, h.read(t).selectionKey)), "}")
	for _, delta := range []string{
		`"reason":"No edit"`, `"reason":"Same","type":"prop.lamp"`, `"reason":"Same","x":0.35,"y":0.35`,
		`"reason":"Partial","x":1`, `"reason":"Out","x":12,"y":8`, `"reason":"Too precise","x":0.0001,"y":1`,
		`"reason":"Change","type":"anything"`, `"reason":"Change","Type":"prop.table"`, `"reason":"Change","type":"prop.table","apply":true`,
		`"reason":"Change","type":"prop.table","locked":false`, `"reason":"Change","type":"prop.table","generation":"other"`,
		`"reason":"  ","x":1,"y":1`, `"reason":"line\nbreak","type":"prop.stool"`, `"type":"prop.stool"`,
		`"reason":"` + strings.Repeat("x", 241) + `","type":"prop.stool"`,
	} {
		if _, err := suggest(t.Context(), h, json.RawMessage(prefix+","+delta+"}")); err == nil {
			t.Errorf("accepted bad edit %s", delta)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := selection(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("selection ignored cancellation")
	}
	if _, err := suggest(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("suggestion ignored cancellation")
	}
}

func TestExplicitMoveOrSwap(t *testing.T) {
	for _, change := range []string{`"x":0,"y":0.5`, `"type":"prop.lamp.lantern"`} {
		h := roomHost(t)
		prefix := strings.TrimSuffix(string(marshalTool(t, h.read(t).selectionKey)), "}")
		var event *suggestion
		stop := h.Events().Subscribe("gamedesign.suggestion", func(ev module.Event) {
			if err := json.Unmarshal(ev.Data, &event); err != nil {
				t.Error(err)
			}
		})
		_, err := suggest(t.Context(), h, json.RawMessage(prefix+`,"reason":"Test a lamp.",`+change+"}"))
		stop()
		if err != nil || event == nil {
			t.Fatalf("preview request failed: %v", err)
		}
		if strings.HasPrefix(change, `"x"`) {
			if event.X == nil || *event.X != 0 || event.Y == nil || *event.Y != 0.5 || event.Type != nil {
				t.Fatal("expected just a move")
			}
		} else if event.Type == nil || *event.Type != "prop.lamp.lantern" || event.X != nil || event.Y != nil {
			t.Fatal("expected a centered replacement")
		}
	}
}
