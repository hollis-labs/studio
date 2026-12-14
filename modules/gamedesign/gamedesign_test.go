package gamedesign

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

func TestToolsAreDetached(t *testing.T) {
	h := moduletest.Start(t, New())
	for _, tool := range h.Manifest().Tools {
		want := module.LevelRead
		if tool.Name == "game_design_navigate" || tool.Name == "game_design_suggest" || tool.Name == "game_design_explore" {
			want = module.LevelAct
		} else if tool.Name == "game_design_delegate" {
			want = module.LevelConfirm
		}
		if tool.Level != want {
			t.Errorf("%s permission is %s, want %s", tool.Name, tool.Level, want)
		}
	}
	for _, raw := range []string{`{}`, `{"seed":-1}`, `{"seed":0.3}`, `{"seed":4294967296}`, `{"seed":8,"private":"exclude"}`, `{"seed":84,"save":true}`} {
		if _, err := h.Tool("game_design_propose", raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := propose(ctx, nil, json.RawMessage(`{"seed":8}`)); !errors.Is(err, context.Canceled) {
		t.Fatal("did not respect cancellation")
	}
	out, err := h.Tool("game_design_propose", `{"seed":84}`)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := json.Marshal(out.(engine.Batch).Proposals[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Tool("game_design_validate", `{"pack":`+string(pack)+`}`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Tool("game_design_validate", `{"pack":{},"save":true}`); err == nil {
		t.Fatal("accepted a write request")
	}
}

func TestOneRevisionReopens(t *testing.T) {
	h := moduletest.Start(t, New())
	code, data := h.Do("GET", "/proposals?seed=84", "")
	if code != 200 {
		t.Fatalf("generate: %d", code)
	}
	var result struct {
		Proposals []json.RawMessage `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	original := string(result.Proposals[0])
	code, revision := h.Do("POST", "/revise", `{"pack":`+original+`,"id":"lamp-west","locked":true}`)
	if code != 200 {
		t.Fatalf("lock: %d %s", code, revision)
	}
	code, reopened := h.Do("POST", "/validate", revision)
	if code != 200 {
		t.Fatalf("reopen: %d %s", code, reopened)
	}
	code, errBody := h.Do("POST", "/revise", `{"pack":`+reopened+`,"id":"lamp-west"}`)
	if code != 400 || !strings.Contains(errBody, "locked") {
		t.Fatalf("locked change: %d %s", code, errBody)
	}
}

func TestUnknownPrivateFieldsAreNotReflected(t *testing.T) {
	h := moduletest.Start(t, New())
	code, body := h.Do("POST", "/validate", `{"version":1,"private-example":"unrelated-scratch"}`)
	if code != 400 || strings.Contains(body, "private-example") || strings.Contains(body, "unrelated-scratch") {
		t.Fatal("untrusted fields must not escape in error messages")
	}
}
