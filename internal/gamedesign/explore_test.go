package gamedesign

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func TestLayoutsVarySeatingAndKeepClearances(t *testing.T) {
	for variant := range blankVariant {
		a, _ := layout(variant, 84)
		b, _ := layout(variant, 85)
		moved := false
		for i, p := range a.Items {
			q := b.Items[i]
			if (p.Type == "prop.table" || p.Type == "prop.sofa.booth") && math.Hypot(p.X-q.X, p.Y-q.Y) > 1 {
				moved = true
			}
		}
		if !moved {
			t.Errorf("variant %d only changed surface details", variant)
		}
		for seed := range uint32(2048) {
			r, _ := layout(variant, seed)
			if err := r.check(); err != nil {
				t.Fatalf("variant %d seed %d: %v", variant, seed, err)
			}
		}
	}
}

func TestEmptyRoomAndAtomicSwap(t *testing.T) {
	p, err := Blank(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Objects[0].Payload.(Room).Items) != 0 || len(p.Objects[1].Payload.(Set).Items) != 0 {
		t.Fatal("unexpected starter furniture")
	}
	step := func(base Pack, edits ...Command) Pack {
		t.Helper()
		next, err := Explore(encode(t, base), edits)
		if err != nil {
			t.Fatal(err)
		}
		if next.Proposal.Revision != base.Proposal.Revision+1 {
			t.Fatal("one action should create one revision")
		}
		reopened, err := Validate(bytes.NewReader(encode(t, next)))
		if err != nil {
			t.Fatal(err)
		}
		return reopened
	}
	one := step(p, Command{Op: "add", Type: "prop.lamp"})
	two := step(one, Command{Op: "add", Type: "prop.lamp.lantern"})
	items := two.Objects[0].Payload.(Room).Items
	a, b := items[0], items[1]
	if !IsFurnishingID(a.ID) || !IsFurnishingID(b.ID) || a.ID == b.ID {
		t.Fatal("added items need distinct selectable IDs")
	}
	left := Command{Op: "move", ID: a.ID, X: &b.X, Y: &b.Y}
	right := Command{Op: "move", ID: b.ID, X: &a.X, Y: &a.Y}
	if _, err := Explore(encode(t, two), []Command{left}); err == nil {
		t.Fatal("accepted overlap")
	}
	swapped := step(two, left, right)
	got := swapped.Objects[0].Payload.(Room).Items
	if got[0].X != b.X || got[1].X != a.X {
		t.Fatal("failed to swap")
	}
	yes := true
	pinned, err := Revise(Revision{Pack: encode(t, two), Edit: Edit{ID: b.ID, Locked: &yes}})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]Command{{left, right}, {{Op: "remove", ID: b.ID}}, {{Op: "replace", ID: b.ID, Type: "prop.lamp"}}} {
		if _, err := Explore(encode(t, pinned), bad); err == nil {
			t.Fatal("changed locked fixture")
		}
	}
	changed := step(pinned, Command{Op: "replace", ID: a.ID, Type: "prop.lamp.lantern"})
	if !slices.Contains(changed.Proposal.ProtectedIDs, b.ID) {
		t.Fatal("lost a lock")
	}
	empty := step(swapped, Command{Op: "remove", ID: a.ID}, Command{Op: "remove", ID: b.ID})
	again := step(empty, Command{Op: "add", Type: "prop.lamp"})
	if again.Proposal.SelectedRegion == a.ID || again.Proposal.SelectedRegion == b.ID {
		t.Fatal("reassigned a removed ID")
	}
}

func TestRejectInvalidTransactions(t *testing.T) {
	p, err := Blank(1)
	if err != nil {
		t.Fatal(err)
	}
	x, y, bad := 5.5, 4., 1.0001
	for _, commands := range [][]Command{
		nil, {{Op: "unlock", ID: "lamp-west"}}, {{Op: "remove", ID: "room"}},
		{{Op: "move", ID: "item-1", X: &x, Y: &y}}, {{Op: "add", Type: "prop.lamp", X: &x, Y: &y}},
		{{Op: "add", Type: "prop.table", ID: "lamp-west"}}, {{Op: "add", Type: "prop.lamp", X: &bad, Y: &y}},
		{{Op: "add", Type: "unknown"}}, {{Op: "add", Type: "prop.lamp", X: &x}},
		{{Op: "add", Type: "prop.lamp"}, {Op: "remove", ID: "item-99"}},
	} {
		if _, err := Explore(encode(t, p), commands); err == nil {
			t.Errorf("accepted invalid edits %+v", commands)
		}
	}
}
