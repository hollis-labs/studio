package gamedesign

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hollis-labs/surface/module"
)

func TestExploreNeedsActiveEditableCanvas(t *testing.T) {
	m := &mod{}
	h := roomHost(t)
	w := &h.desk.win
	fields := w.State["extra"].(map[string]any)
	fields["phase"] = "refine"
	fields["seed"] = float64(84)
	fields["items"] = []any{map[string]any{"type": "prop.lamp", "id": "lamp-west", "x": .35, "y": .35, "locked": true, "note": "private-marker"}}
	ctx := module.WithActor(t.Context(), module.ActorAgent)
	c, err := readCanvas(ctx, h)
	if err != nil || c.Selected != "lamp-west" || !c.Items[0].Locked || strings.Contains(string(marshalTool(t, c)), "private-marker") {
		t.Fatal("unusable or overbroad view", err)
	}
	stop := h.Events().Subscribe("gamedesign.explore", func(module.Event) { t.Error("unsafe event published") })
	defer stop()
	cmd := canvasEdit{Window: w.ID, Generation: generation, Action: "generate"}
	raw := marshalTool(t, cmd)
	if _, err = m.explore(ctx, h, raw); err == nil {
		t.Fatal("edited in Refine")
	}
	fields["phase"] = "explore"
	if _, err = m.explore(t.Context(), h, raw); err == nil {
		t.Fatal("editor exposed outside embedded agent")
	}
	fields["generation"] = "0620c595-cb7f-4e53-8829-d3b0018a81cb"
	if _, err = m.explore(ctx, h, raw); err == nil {
		t.Fatal("stale change")
	}
	w.Focused = false
	if _, err = readCanvas(ctx, h); err == nil {
		t.Fatal("background canvas")
	}
}

func TestExploreAwaitsCommittedRoomAndConsumesReceipt(t *testing.T) {
	m := &mod{}
	h := roomHost(t)
	w := &h.desk.win
	fields := w.State["extra"].(map[string]any)
	fields["phase"] = "new"
	w.State["ref"] = "gamedesign:new"
	ctx := module.WithActor(t.Context(), module.ActorAgent)
	stop := h.Events().Subscribe("gamedesign.explore", func(ev module.Event) {
		var data struct{ Request string }
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Error(err)
			return
		}
		ref := "gamedesign:diner-" + strings.Repeat("b", 64)
		body, _ := json.Marshal(outcome{Request: data.Request, Status: "updated", Ref: ref})
		deliver := func() error {
			_, err := m.receive(httptest.NewRequest("POST", "/outcome", strings.NewReader(string(body))))
			return err
		}
		w.State["ref"] = ref
		fields["phase"] = "explore"
		fields["generation"] = "0620c595-cb7f-4e53-8829-d3b0018a81cb"
		if err := deliver(); err != nil {
			t.Error(err)
		}
		if deliver() == nil {
			t.Error("receipt replay succeeded")
		}
	})
	defer stop()
	_, err := m.explore(ctx, h, marshalTool(t, canvasEdit{Window: w.ID, Generation: generation, Action: "generate"}))
	if err != nil {
		t.Fatal(err)
	}
}
