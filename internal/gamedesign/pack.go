package gamedesign

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

const maxEdits = 128

type Entry struct {
	Type     string `json:"type"`
	Quantity int    `json:"quantity"`
}

// Set is the closed inventory format. Metadata belongs on Object.
type Set struct {
	Version int     `json:"version"`
	Kind    string  `json:"kind"`
	Title   string  `json:"title"`
	Summary string  `json:"summary"`
	Seed    uint32  `json:"seed"`
	Items   []Entry `json:"items"`
}

func inventory(room Room, variant int, seed uint32, summary string) Set {
	set := Set{1, "furnishing-set", titles[variant], summary, seed, []Entry{}}
	for _, item := range room.Items {
		i := slices.IndexFunc(set.Items, func(e Entry) bool { return e.Type == item.Type })
		if i < 0 {
			set.Items = append(set.Items, Entry{item.Type, 1})
		} else {
			set.Items[i].Quantity++
		}
	}
	return set
}

type Object struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Version  int      `json:"version"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	Template string   `json:"template"`
	Theme    string   `json:"theme"`
	Audience string   `json:"audience"`
	Source   string   `json:"source"`
	Revision int      `json:"revision"`
	Payload  any      `json:"payload"`
	Links    []string `json:"links"`
}
type Provenance struct {
	Generator   string   `json:"generator"`
	KitRevision string   `json:"kitRevision"`
	Usage       string   `json:"usage"`
	Inputs      []string `json:"inputs"`
}
type Proposal struct {
	Version        int            `json:"version"`
	ID             string         `json:"id"`
	Revision       int            `json:"revision"`
	ProjectRef     string         `json:"projectRef"`
	InputRevisions map[string]int `json:"inputRevisions"`
	SelectedRegion string         `json:"selectedRegion"`
	ProtectedIDs   []string       `json:"protectedIds"`
	Seed           uint32         `json:"seed"`
	Variant        int            `json:"variant"`
	Constraints    []string       `json:"constraints"`
	Changes        []string       `json:"changes"`
	Warnings       []string       `json:"warnings"`
	Dependencies   []string       `json:"dependencies"`
	PreviewRefs    []string       `json:"previewRefs"`
	Provenance     Provenance     `json:"provenance"`
	Edits          []Edit         `json:"edits"`
}
type Pack struct {
	Version  int      `json:"version"`
	Proposal Proposal `json:"proposal"`
	Objects  []Object `json:"objects"`
}
type Batch struct {
	Proposals []Pack    `json:"proposals"`
	Catalog   []Fixture `json:"catalog"`
}

func Generate(seed uint32) (Batch, error) {
	result := Batch{Catalog: Catalog()}
	for i := range blankVariant {
		p, err := build(currentGenerator, seed, i, []Edit{})
		if err != nil {
			return Batch{}, err
		}
		result.Proposals = append(result.Proposals, p)
	}
	return result, nil
}

func Blank(seed uint32) (Pack, error) { return build(currentGenerator, seed, blankVariant, []Edit{}) }

func replay(seed uint32, variant int, edits []Edit) (Pack, error) {
	return build(legacyGenerator, seed, variant, edits)
}

func build(generator string, seed uint32, variant int, edits []Edit) (Pack, error) {
	if generator != legacyGenerator && generator != currentGenerator {
		return Pack{}, errors.New("unsupported diner generator")
	}
	if generator == legacyGenerator && variant == blankVariant {
		return Pack{}, errors.New("this generator has no blank template")
	}
	if variant < 0 || variant >= len(titles) {
		return Pack{}, errors.New("unknown layout variant")
	}
	if len(edits) > maxEdits {
		return Pack{}, errors.New("this study supports up to 128 edits")
	}
	edits = slices.Clone(edits)
	var room Room
	var summary string
	if generator == legacyGenerator {
		room = furnish(variant, seed)
		summary = summaries[variant]
	} else {
		room, summary = layout(variant, seed)
	}
	if err := room.check(); err != nil {
		return Pack{}, err
	}
	protected := []string{"room", "door"}
	region := "room"
	changes := []string{"Furnished the locked room"}
	if variant == blankVariant {
		changes[0] = "Started with an empty room"
	}
	rev := 1 + len(edits)
	operations := 0
	for i, e := range edits {
		steps := max(1, len(e.Batch))
		if operations+steps > maxEdits {
			return Pack{}, errors.New("this study supports up to 128 edits")
		}
		if e.X != nil && e.Y != nil {
			if *e.X < 0 || *e.Y < 0 || *e.X > 12 || *e.Y > 8 {
				return Pack{}, errors.New("furnishing outside the locked footprint")
			}
			x, y := round(*e.X), round(*e.Y)
			e.X, e.Y = &x, &y
			edits[i] = e
		}
		var change string
		var err error
		if e.Batch != nil {
			if e.ID != "room" || e.Type != "" || e.Locked != nil || e.X != nil || e.Y != nil {
				return Pack{}, errors.New("a transaction contains only room and batch")
			}
			e.Batch = slices.Clone(e.Batch)
			edits[i] = e
			region, change, err = room.applyBatch(e.Batch, operations, protected)
		} else {
			change, err = room.apply(e, &protected)
			region = e.ID
		}
		if err == nil {
			err = room.check()
		}
		if err != nil {
			return Pack{}, fmt.Errorf("edit %d: %w", i+1, err)
		}
		changes = append(changes, change)
		operations += steps
	}
	p := Proposal{
		Version: 1, Revision: rev, ProjectRef: "waterfront", InputRevisions: map[string]int{"diner": 1, "coastal": 1},
		SelectedRegion: region, ProtectedIDs: protected, Seed: seed, Variant: variant,
		Constraints: []string{"Fixed shell and entrance", "Clear central aisle", "No overlapping fixtures"},
		Changes:     changes, Warnings: []string{}, Dependencies: []string{"set"}, PreviewRefs: []string{"room"},
		Provenance: Provenance{generator, "coastal-v1", "Synthetic study. No publication rights granted.", []string{"diner", "coastal"}}, Edits: edits,
	}
	object := func(id, kind string, value any, links []string) Object {
		return Object{id, kind, 1, titles[variant], []string{"diner"}, "diner", "coastal", "player", generator, rev, value, links}
	}
	set := inventory(room, variant, seed, summary)
	if len(edits) > 0 {
		set.Summary = "Revised furnishings for " + set.Title + ". The room retains the selected placement."
	}
	out := Pack{1, p, []Object{
		object("room", "room", room, []string{"set"}),
		object("set", "furnishing-set", set, []string{}),
	}}
	// Use a content identifier, not a capability. Two branches of the same
	// revision are distinguishable even when they share a seed and edit count.
	raw, err := json.Marshal(out)
	if err != nil {
		return Pack{}, errors.New("invalid coordinates")
	}
	out.Proposal.ID = fmt.Sprintf("diner-%x", sha256.Sum256(raw))
	return out, nil
}
