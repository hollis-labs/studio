package gamedesign

import (
	"encoding/json"
	"os"
	"testing"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module/moduletest"
)

func TestExploreReopensOldAndEmptyDrafts(t *testing.T) {
	h := moduletest.Start(t, New())
	legacy, err := os.ReadFile("testdata/last-ferry.json")
	if err != nil {
		t.Fatal(err)
	}
	code, blank := h.Do("GET", "/blank?seed=84", "")
	if code != 200 {
		t.Fatal(blank)
	}
	if status, _ := h.Do("GET", "/blank?seed=-1", ""); status != 400 {
		t.Fatal("accepted invalid seed")
	}
	for _, src := range []string{string(legacy), blank} {
		code, next := h.Do("POST", "/explore", `{"pack":`+src+`,"edits":[{"op":"add","type":"prop.lamp"}]}`)
		if code != 200 {
			t.Fatal(next)
		}
		var updated engine.Pack
		if err := json.Unmarshal([]byte(next), &updated); err != nil {
			t.Fatal(err)
		}
		code, edited := h.Do("POST", "/revise", `{"pack":`+next+`,"id":"`+updated.Proposal.SelectedRegion+`","locked":true}`)
		if code != 200 {
			t.Fatal(edited)
		}
		if code, result := h.Do("POST", "/validate", edited); code != 200 {
			t.Fatal(result)
		}
		if status, _ := h.Do("POST", "/explore", `{"pack":`+edited+`,"edits":[{"op":"add","type":"prop.plant","locked":false}]}`); status != 400 {
			t.Fatal("accepted extra fields")
		}
	}
}
