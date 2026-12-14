package gamedesign

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/hollis-labs/surface/module"
)

type routingDesk struct {
	module.Desk
	mu sync.Mutex
	w  module.Window
}

func (d *routingDesk) Focused(context.Context) (module.Window, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.w, true
}

type routingHost struct {
	module.Host
	d *routingDesk
}

func (h routingHost) Desk() module.Desk { return h.d }

func TestNavigateSelectsOnlyLiveFurnishings(t *testing.T) {
	host := roomHost(t)
	w := host.desk.win
	extra := w.State["extra"].(map[string]any)
	extra["phase"] = "refine"
	extra["seed"] = float64(84)
	extra["items"] = []any{map[string]any{"type": "prop.lamp", "id": "lamp-west", "x": .35, "y": .35, "locked": true}}
	w.State["selection"] = "room"
	h := routingHost{host, &routingDesk{Desk: host.desk, w: w}}
	ctx := module.WithActor(t.Context(), module.ActorAgent)
	raw := json.RawMessage(`{"target":"room","id":"lamp-west"}`)
	if _, err := navigate(t.Context(), h, raw); err == nil {
		t.Fatal("non-agent navigation accepted")
	}
	if _, err := navigate(ctx, h, json.RawMessage(`{"target":"room","id":"fern"}`)); err == nil {
		t.Fatal("selected a missing item")
	}
	stop := h.Events().Subscribe("gamedesign.navigate", func(ev module.Event) {
		var r map[string]string
		if json.Unmarshal(ev.Data, &r) != nil || r["id"] != "lamp-west" || r["generation"] != generation {
			t.Error("bad selection request")
			return
		}
		fields := map[string]any{"generation": "0620c595-cb7f-4e53-8829-d3b0018a81cb", "seed": float64(84), "phase": "refine", "items": extra["items"]}
		h.d.mu.Lock()
		h.d.w.State = map[string]any{"kind": "data", "ref": w.State["ref"], "selection": "lamp-west", "extra": fields}
		h.d.mu.Unlock()
	})
	defer stop()
	got, err := navigate(ctx, h, raw)
	if err != nil {
		t.Fatal(err)
	}
	c := got.(canvasState)
	if c.Phase != "refine" || c.Selected != "lamp-west" || c.Generation == generation || !c.Items[0].Locked {
		t.Fatal("navigation lost the new session or bypassed a lock")
	}
}
