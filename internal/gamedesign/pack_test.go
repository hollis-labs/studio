package gamedesign

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func encode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPlayableTemplatesAndStableReplay(t *testing.T) {
	for _, seed := range []uint32{0, 1, 8, 42, 84, math.MaxUint32} {
		batch, err := Generate(seed)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, draft := range batch.Proposals {
			restored, err := Validate(bytes.NewReader(encode(t, draft)))
			if err != nil {
				t.Fatal(err)
			}
			if restored.Proposal.ID != draft.Proposal.ID {
				t.Fatal("reopening must preserve identity")
			}
			if seen[draft.Proposal.ID] {
				t.Fatal("variants must be individually addressable")
			}
			seen[draft.Proposal.ID] = true
			if err := restored.Objects[0].Payload.(Room).check(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestScopedRevisionAndLockedCopy(t *testing.T) {
	p, err := replay(84, 0, []Edit{})
	if err != nil {
		t.Fatal(err)
	}
	revise := func(base Pack, e Edit) Pack {
		t.Helper()
		next, err := Revise(Revision{Pack: encode(t, base), Edit: e})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	x, y := .85, .85
	changed := revise(p, Edit{ID: "lamp-west", X: &x, Y: &y})
	lock := true
	pinned := revise(changed, Edit{ID: "lamp-west", Locked: &lock})
	revised := revise(pinned, Edit{ID: "fern"})
	if revised.Proposal.ID == pinned.Proposal.ID {
		t.Fatal("a revision needs its own identifier")
	}
	if !slices.Contains(revised.Proposal.ProtectedIDs, "lamp-west") {
		t.Fatal("lost an unrelated lock")
	}
	before := pinned.Objects[0].Payload.(Room)
	after := revised.Objects[0].Payload.(Room)
	for i, item := range before.Items {
		if item.ID != "fern" && after.Items[i] != item {
			t.Fatalf("changed unrelated item %s", item.ID)
		}
	}
	if !reflect.DeepEqual(p.Objects[0].Payload, furnish(0, 84)) {
		t.Fatal("edited original")
	}
	if _, err := Validate(bytes.NewReader(encode(t, revised))); err != nil {
		t.Fatal(err)
	}
	doorX, doorY := 5.7, 7.3
	for _, bad := range []Edit{
		{ID: "room"}, {ID: "door"}, {ID: "lamp-west"}, {ID: "fern", Type: "unsupported"},
		{ID: "fern", X: &doorX, Y: &doorY}, {ID: "fern", X: &x, Y: &y},
		{ID: "fern", Locked: &lock, X: &x, Y: &y}, {ID: "fern", X: &x},
	} {
		if _, err := Revise(Revision{encode(t, pinned), bad}); err == nil {
			t.Errorf("accepted invalid change %+v", bad)
		}
	}
}

func TestRejectedPacks(t *testing.T) {
	p, err := replay(84, 0, []Edit{})
	if err != nil {
		t.Fatal(err)
	}
	src := string(encode(t, p))
	for _, replace := range [][2]string{
		{`"version":1`, `"version":2`},
		{`"version":1`, `"version":1,"version":1`},
		{`"kind":"room"`, `"kind":"room","hidden":"private"`},
		{`"links":["set"]`, `"links":["missing"]`},
		{`"audience":"player"`, `"audience":"author"`},
		{`"coastal":1`, `"coastal":2`},
		{`"protectedIds":["room","door"]`, `"protectedIds":[]`},
		{`"quantity":1`, `"quantity":25`},
		{`"x":5,"y":8`, `"x":3,"y":8`},
	} {
		invalid := strings.Replace(src, replace[0], replace[1], 1)
		if _, err := Validate(strings.NewReader(invalid)); err == nil {
			t.Errorf("accepted %s", replace[1])
		}
	}
}

func TestSiblingRevisionsCannotShareApproval(t *testing.T) {
	base, err := replay(84, 0, []Edit{})
	if err != nil {
		t.Fatal(err)
	}
	branch := func(id string) Pack {
		t.Helper()
		p, err := Revise(Revision{encode(t, base), Edit{ID: id}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := branch("lamp-west"), branch("lamp-east")
	if a.Proposal.ID == b.Proposal.ID {
		t.Fatal("distinct edits with the same revision number must have different approval identities")
	}
	repeat := branch("lamp-west")
	if repeat.Proposal.ID != a.Proposal.ID {
		t.Fatal("identical retries must be detectable")
	}
	a.Proposal.ID = b.Proposal.ID
	if _, err := Validate(bytes.NewReader(encode(t, a))); err == nil {
		t.Fatal("accepted a stale sibling identity")
	}
}
