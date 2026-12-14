package gamedesign

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
)

func selectionTool() module.Tool {
	return module.Tool{
		Name: "game_design_selection", Level: module.LevelRead,
		Description: "Read just the selected furnishing in the focused Game Design room. Coordinates are top-left metres. Use the exact window, ref, generation and id for a requested suggestion. Never suggest edits to a locked furnishing.",
		Input:       json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
		Run:         selection,
	}
}

func suggestionTool() module.Tool {
	return module.Tool{
		Name: "game_design_suggest", Level: module.LevelAct,
		Description: "Offer one change to the current unlocked selection for author review. Use game_design_selection first. Supply a replacement catalog type, a new top-left x and y in metres to millimetre precision, or both. Include a short single-line reason. The view checks geometry. Publishing is not delivery or approval. Never retries, applies or saves.",
		Input: json.RawMessage(`{
            "type":"object","additionalProperties":false,
            "required":["window","ref","generation","id","reason"],
            "properties":{
                "window":{"type":"string","minLength":1,"maxLength":128},
                "ref":{"type":"string","pattern":"^gamedesign:diner-[0-9a-f]{64}$"},
                "generation":{"type":"string","pattern":"^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"},
                "id":{"type":"string","minLength":1,"maxLength":32},
                "type":{"type":"string","description":"Replacement type from the current catalog"},
                "x":{"type":"number","minimum":0,"maximum":12},
                "y":{"type":"number","minimum":0,"maximum":8},
                "reason":{"type":"string","minLength":1,"maxLength":240}
            }
        }`),
		Run: suggest,
	}
}

type selectionKey struct {
	Window     string `json:"window"`
	Ref        string `json:"ref"`
	Generation string `json:"generation"`
	ID         string `json:"id"`
}

type selectedItem struct {
	selectionKey
	Type    string           `json:"type"`
	X       float64          `json:"x"`
	Y       float64          `json:"y"`
	Locked  bool             `json:"locked"`
	Catalog []engine.Fixture `json:"catalog"`
}

type suggestion struct {
	selectionKey
	Type   *string  `json:"type,omitempty"`
	X      *float64 `json:"x,omitempty"`
	Y      *float64 `json:"y,omitempty"`
	Reason string   `json:"reason"`
}

var (
	noSelection         = errors.New("focus an editable Game Design room and select a furnishing")
	staleSelection      = errors.New("the selection changed. Read game_design_selection again before suggesting anything")
	windowID            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	roomRef             = regexp.MustCompile(`^gamedesign:diner-[0-9a-f]{64}$`)
	selectionGeneration = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

func validPosition(x, y float64, f engine.Fixture) bool {
	return x >= 0 && y >= 0 && x+f.W <= 12+1e-7 && y+f.H <= 8+1e-7 &&
		math.Round(x*1000)/1000 == x && math.Round(y*1000)/1000 == y
}

func findFixture(catalog []engine.Fixture, kind string) (engine.Fixture, bool) {
	for _, f := range catalog {
		if f.Type == kind {
			return f, true
		}
	}
	return engine.Fixture{}, false
}

// Focused returns a single snapshot of the window and page report. Desk.Context
// does not expose the extra fields reported by the page. Never return raw state.
func focusedItem(ctx context.Context, h module.Host) (selectedItem, error) {
	if err := ctx.Err(); err != nil {
		return selectedItem{}, err
	}
	w, ok := h.Desk().Focused(ctx)
	if !ok || !w.Focused || w.View != "gamedesign" || w.Module != "gamedesign" || !windowID.MatchString(w.ID) || w.State["kind"] != "data" {
		return selectedItem{}, noSelection
	}
	ref, _ := w.State["ref"].(string)
	id, _ := w.State["selection"].(string)
	extra, _ := w.State["extra"].(map[string]any)
	generation, _ := extra["generation"].(string)
	kind, _ := extra["type"].(string)
	locked, hasLock := extra["locked"].(bool)
	x, hasX := extra["x"].(float64)
	y, hasY := extra["y"].(float64)
	catalog := engine.Catalog()
	f, known := findFixture(catalog, kind)
	if !roomRef.MatchString(ref) || !selectionGeneration.MatchString(generation) || !engine.IsFurnishingID(id) ||
		!hasLock || !hasX || !hasY || !known || !validPosition(x, y, f) {
		return selectedItem{}, noSelection
	}
	return selectedItem{
		selectionKey: selectionKey{Window: w.ID, Ref: ref, Generation: generation, ID: id},
		Type:         kind, X: x, Y: y, Locked: locked, Catalog: catalog,
	}, ctx.Err()
}

func selection(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var empty struct{}
	if engine.Read(bytes.NewReader(in), &empty) != nil {
		return nil, errors.New("game_design_selection takes no arguments")
	}
	item, err := focusedItem(ctx, h)
	if err != nil {
		return nil, err
	}
	return item, nil
}

func checkSuggestion(s suggestion, current selectedItem) error {
	if s.selectionKey != current.selectionKey {
		return staleSelection
	}
	if current.Locked {
		return errors.New("this furnishing is locked. The author must choose an unlocked item")
	}
	if (s.X == nil) != (s.Y == nil) {
		return errors.New("supply both x and y in metres")
	}
	kind := current.Type
	if s.Type != nil {
		kind = *s.Type
	}
	f, ok := findFixture(current.Catalog, kind)
	if !ok {
		return errors.New("choose a type from the furnishing catalog")
	}
	if s.X != nil && !validPosition(*s.X, *s.Y, f) {
		return errors.New("keep the furnishing inside the 12 × 8 m room at millimetre precision")
	}
	if kind == current.Type && (s.X == nil || (*s.X == current.X && *s.Y == current.Y)) {
		return errors.New("suggest an explicit change of type or position")
	}
	return nil
}

func suggest(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var s suggestion
	if !utf8.Valid(in) || engine.Read(bytes.NewReader(in), &s) != nil {
		return nil, errors.New("supply only window, ref, generation, id, reason and the requested type or coordinates")
	}
	// The standard decoder accepts case-insensitive field aliases. The
	// published tool schema and the preview listener require exact names.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(in, &fields); err != nil {
		return nil, errors.New("expected a suggestion object")
	}
	for field := range fields {
		switch field {
		case "window", "ref", "id", "generation", "type", "reason", "x", "y":
		default:
			return nil, errors.New("unexpected suggestion field")
		}
	}
	if strings.IndexFunc(s.Reason, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError
	}) >= 0 {
		return nil, errors.New("give a single-line reason")
	}
	s.Reason = strings.TrimSpace(s.Reason)
	if s.Reason == "" || utf8.RuneCountInString(s.Reason) > 240 {
		return nil, errors.New("give a reason of 1–240 characters")
	}
	current, err := focusedItem(ctx, h)
	if err != nil {
		return nil, err
	}
	if err = checkSuggestion(s, current); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	// This is a transient UI request. The view rechecks the key and lock even
	// after geometry validation, and only the author can apply a preview.
	h.Events().Publish("gamedesign.suggestion", s)
	return map[string]any{"status": "published", "applied": false, "message": "Preview requested. Delivery and geometry are unconfirmed. Wait for the author."}, nil
}
