// Package gamedesign implements the deterministic diner profile of the v1 exchange.
// It has no network, credentials, clock, mutable store or dependency on the desk.
package gamedesign

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type Fixture struct {
	Type string  `json:"type"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

var catalog = []Fixture{
	{"prop.bar.counter", 2.4, .7}, {"prop.table", 1.6, 1}, {"prop.chair", .55, .55},
	{"prop.lamp", .5, .5}, {"prop.plant", .7, .7}, {"prop.sofa.booth", 2.2, 1.2},
	{"prop.stool", .45, .45}, {"prop.sofa.bench", 1.8, .5}, {"prop.lamp.lantern", .4, .4},
	{"prop.stool.steel", .45, .45},
}

// Catalog returns the available fixtures without exposing shared generator state.
func Catalog() []Fixture { return slices.Clone(catalog) }

// Fixture positions and styles vary with the seed, but the IDs belong to
// the layout. Window reports may name only objects in this vocabulary.
var furnishingIDs = func() map[string]bool {
	ids := make(map[string]bool)
	for variant := range blankVariant {
		for _, item := range furnish(variant, 0).Items {
			ids[item.ID] = true
		}
	}
	for i := 1; i <= maxEdits; i++ {
		ids[fmt.Sprintf("item-%d", i)] = true
	}
	return ids
}()

func IsFurnishingID(id string) bool { return furnishingIDs[id] }

type Prop struct {
	ID string `json:"id"`
	Fixture
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Door struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
}
type Room struct {
	W         int    `json:"w"`
	H         int    `json:"h"`
	Door      Door   `json:"door"`
	Units     string `json:"units"`
	Scale     int    `json:"scale"`
	Anchor    string `json:"anchor"`
	Placement string `json:"placement"`
	Items     []Prop `json:"items"`
}
type Edit struct {
	ID     string    `json:"id"`
	Type   string    `json:"type,omitempty"`
	X      *float64  `json:"x,omitempty"`
	Y      *float64  `json:"y,omitempty"`
	Locked *bool     `json:"locked,omitempty"`
	Batch  []Command `json:"batch,omitempty"`
}

func fixture(kind string) (Fixture, bool) {
	for _, f := range catalog {
		if f.Type == kind {
			return f, true
		}
	}
	return Fixture{}, false
}
func round(v float64) float64 {
	n := math.Round(v * 1000)
	if n == 0 {
		return 0
	} // Avoid negative zero when round-tripping through a browser.
	return n / 1000
}

var titles = []string{"Last Ferry", "Harbor Booths", "Night Market", "Custom room"}
var summaries = []string{
	"Two family tables flank the central aisle. A counter faces the south entrance.",
	"Four window booths leave the entrance open. Three stools face the side counter.",
	"A pair of service islands separates quick counter seats from a long shared table.",
}

// The seed changes placement within clearances and the mix of lighting and seats.
// The templates set the topology. All measurements are top-left metres.
func furnish(variant int, seed uint32) Room {
	r := Room{12, 8, Door{5, 8, 2}, "m", 1, "top-left", "clear-centre-v1", nil}
	place := func(id, kind string, x, y float64) {
		f, ok := fixture("prop." + kind)
		if !ok {
			panic("unknown fixture in diner template")
		}
		r.Items = append(r.Items, Prop{id, f, round(x), round(y)})
	}
	shift := float64(int(seed%9)-4) * .05
	lamp := "lamp"
	if seed%2 == 1 {
		lamp = "lamp.lantern"
	}
	stool := "stool"
	if seed%4 >= 2 {
		stool = "stool.steel"
	}
	table := func(id string, x, y float64) {
		place(id, "table", x, y)
		for i, dx := range []float64{.1, .95} {
			place(fmt.Sprintf("%s-n%d", id, i), "chair", x+dx, y-.75)
			place(fmt.Sprintf("%s-s%d", id, i), "chair", x+dx, y+1.2)
		}
	}
	counter := func(id string, x, y float64) {
		place(id, "bar.counter", x, y)
		for i := range 3 {
			place(fmt.Sprintf("%s-%d", id, i), stool, x+.2+float64(i)*.78, y+1)
		}
	}
	switch variant {
	case 0:
		counter("bar", 4.8, .55)
		table("west", 1.55+shift, 3.6)
		table("east", 8.85-shift, 3.6)
		place("fern", "plant", .55, 6.8)
	case 1:
		counter("bar", 8.65, .45)
		for i, x := range []float64{.6, 8.65} {
			for j, y := range []float64{2.7, 5.45} {
				id := fmt.Sprintf("bay-%d-%d", i, j)
				place(id, "sofa.booth", x+shift, y)
				place(id+"-table", "table", x+.3+shift, y+1.35)
			}
		}
		place("fern", "plant", 4, .6)
	case 2:
		counter("west-bar", 1+shift, 4.85)
		counter("east-bar", 8.7-shift, 4.85)
		place("west", "table", 2.25, .95)
		place("east", "table", 4.05, .95)
		place("bench", "sofa.bench", 2.15, 2.2)
		place("bench-north", "sofa.bench", 4, .2)
		place("fern", "plant", 10.4, 2.85)
	}
	place("lamp-west", lamp, .35, .35)
	place("lamp-east", lamp, 11.35, 6.95)
	return r
}

func (r Room) check() error {
	for i, p := range r.Items {
		if err := p.check(r.Items[:i]); err != nil {
			return err
		}
	}
	return nil
}

func (p Prop) check(others []Prop) error {
	if p.X < 0 || p.Y < 0 || p.X+p.W > 12.000001 || p.Y+p.H > 8.000001 {
		return fmt.Errorf("%s falls outside the locked footprint", p.ID)
	}
	// The protected walk runs from the door to the service area. Keep the
	// central 1.5 m clear and a wider landing immediately inside the entrance.
	if (p.Y+p.H > 3 && p.X < 6.75 && p.X+p.W > 5.25) || (p.Y+p.H > 7 && p.X < 7 && p.X+p.W > 5) {
		return fmt.Errorf("%s blocks the entrance or central aisle", p.ID)
	}
	for _, q := range others {
		if p.X < q.X+q.W-1e-7 && p.X+p.W > q.X+1e-7 && p.Y < q.Y+q.H-1e-7 && p.Y+p.H > q.Y+1e-7 {
			return fmt.Errorf("%s overlaps %s", p.ID, q.ID)
		}
	}
	return nil
}

func (r *Room) apply(e Edit, protected *[]string) (string, error) {
	i := slices.IndexFunc(r.Items, func(p Prop) bool { return p.ID == e.ID })
	if i < 0 {
		return "", errors.New("choose one known furnishing; the footprint and door are fixed")
	}
	p := &r.Items[i]
	pinned := slices.Contains(*protected, e.ID)
	if e.Locked != nil {
		if e.X != nil || e.Y != nil || e.Type != "" {
			return "", errors.New("lock changes must be separate from edits")
		}
		if pinned == *e.Locked {
			return "", errors.New("lock unchanged")
		}
		if *e.Locked {
			*protected = append(*protected, e.ID)
			return "Locked " + e.ID, nil
		}
		*protected = slices.DeleteFunc(*protected, func(s string) bool { return s == e.ID })
		return "Unlocked " + e.ID, nil
	}
	if pinned {
		return "", fmt.Errorf("%s is locked", p.ID)
	}
	old := *p
	if (e.X == nil) != (e.Y == nil) {
		return "", errors.New("provide both coordinates in metres")
	}
	if e.X == nil && e.Type == "" {
		swap := map[string]string{
			"prop.chair": "prop.stool", "prop.stool": "prop.stool.steel", "prop.stool.steel": "prop.stool",
			"prop.lamp": "prop.lamp.lantern", "prop.lamp.lantern": "prop.lamp", "prop.plant": "prop.lamp",
			"prop.table": "prop.sofa.bench", "prop.sofa.bench": "prop.stool", "prop.sofa.booth": "prop.sofa.bench",
			"prop.bar.counter": "prop.sofa.bench",
		}
		e.Type = swap[p.Type]
	}
	if e.Type != "" {
		f, ok := fixture(e.Type)
		if !ok {
			return "", errors.New("choose a supported furnishing type")
		}
		p.X, p.Y = round(p.X+(p.W-f.W)/2), round(p.Y+(p.H-f.H)/2)
		p.Fixture = f
	}
	if e.X != nil {
		p.X, p.Y = round(*e.X), round(*e.Y)
	}
	if *p == old {
		return "", errors.New("furnishing unchanged")
	}
	if old.Type != p.Type {
		return fmt.Sprintf("%s · %s → %s", p.ID, old.Type, p.Type), nil
	}
	return fmt.Sprintf("Moved %s to %g, %g m", p.ID, p.X, p.Y), nil
}
