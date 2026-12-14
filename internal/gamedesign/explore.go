package gamedesign

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

const maxFixtures = 64

// Command is one operation in an atomic room revision. Added items get a
// stable ID from their position in the operation log, never from caller text.
type Command struct {
	Op   string   `json:"op"`
	ID   string   `json:"id,omitempty"`
	Type string   `json:"type,omitempty"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

// CheckCommands checks the vocabulary only. Existence, locks, occupancy and
// final clearances are checked against the actual draft by Explore.
func CheckCommands(commands []Command) error {
	if len(commands) < 1 || len(commands) > 32 {
		return errors.New("include 1 to 32 furnishing edits")
	}
	for _, c := range commands {
		if c.Op != "add" && !IsFurnishingID(c.ID) {
			return errors.New("select a furnishing ID")
		}
		if c.Type != "" {
			if _, ok := fixture(c.Type); !ok {
				return errors.New("choose a supported furnishing type")
			}
		}
		if (c.X == nil) != (c.Y == nil) {
			return errors.New("provide both coordinates in metres")
		}
		if c.X != nil && (!validAxis(*c.X, 12) || !validAxis(*c.Y, 8)) {
			return errors.New("coordinates must be within the room at millimetre precision")
		}
		switch c.Op {
		case "add":
			if c.ID != "" || c.Type == "" {
				return errors.New("add needs a type and no ID")
			}
		case "move":
			if c.X == nil || c.Type != "" {
				return errors.New("move needs a position and no type")
			}
		case "replace":
			if c.Type == "" {
				return errors.New("replace needs a type")
			}
		case "remove":
			if c.X != nil || c.Type != "" {
				return errors.New("remove needs only an ID")
			}
		default:
			return errors.New("choose add, move, replace or remove")
		}
	}
	return nil
}

func validAxis(v, limit float64) bool { return v >= 0 && v <= limit && round(v) == v }

// Explore returns a new revision only when every operation succeeds.
func Explore(pack json.RawMessage, edits []Command) (Pack, error) {
	if err := CheckCommands(edits); err != nil {
		return Pack{}, err
	}
	base, err := Validate(bytes.NewReader(pack))
	if err != nil {
		return Pack{}, fmt.Errorf("base: %w", err)
	}
	p := base.Proposal
	return build(p.Provenance.Generator, p.Seed, p.Variant, append(p.Edits, Edit{ID: "room", Batch: edits}))
}

// applyBatch mutates only a private replay. Check spatial constraints at the
// transaction boundary so two items may exchange positions without a buffer.
func (r *Room) applyBatch(commands []Command, start int, protected []string) (string, string, error) {
	if err := CheckCommands(commands); err != nil {
		return "", "", err
	}
	var region, change string
	for i, c := range commands {
		if slices.Contains(protected, c.ID) {
			return "", "", fmt.Errorf("%s is locked", c.ID)
		}
		// Own the coordinate values in the saved log, normalizing negative zero
		// just as in a single-item revision.
		if c.X != nil {
			x, y := round(*c.X), round(*c.Y)
			commands[i].X, commands[i].Y = &x, &y
		}
		region = c.ID
		switch c.Op {
		case "add":
			region = fmt.Sprintf("item-%d", start+i+1)
			f, _ := fixture(c.Type)
			item := Prop{ID: region, Fixture: f}
			if c.X != nil {
				item.X, item.Y = round(*c.X), round(*c.Y)
			} else if !r.place(&item) {
				return "", "", errors.New("no free placement on the quarter-metre grid; move another item or specify a position")
			}
			r.Items = append(r.Items, item)
			change = "Added " + region + " · " + c.Type
		case "remove":
			j := slices.IndexFunc(r.Items, func(p Prop) bool { return p.ID == c.ID })
			if j < 0 {
				return "", "", errors.New("choose an existing furnishing to remove")
			}
			r.Items = slices.Delete(r.Items, j, j+1)
			region = "room"
			change = "Removed " + c.ID
		default:
			var err error
			change, err = r.apply(Edit{ID: c.ID, Type: c.Type, X: c.X, Y: c.Y}, &protected)
			if err != nil {
				return "", "", err
			}
		}
	}
	if len(r.Items) > maxFixtures {
		return "", "", errors.New("use at most 64 furnishings per room")
	}
	if len(commands) > 1 {
		change = fmt.Sprintf("Applied %d furnishing edits together", len(commands))
	}
	return region, change, nil
}

func (r Room) place(item *Prop) bool {
	for y := .25; y+item.H <= float64(r.H); y += .25 {
		for x := .25; x+item.W <= float64(r.W); x += .25 {
			item.X, item.Y = x, y
			if item.check(r.Items) == nil {
				return true
			}
		}
	}
	return false
}
