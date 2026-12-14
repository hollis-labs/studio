package gamedesign

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
)

// Bound input before decoding. A duplicate property could make two readers
// disagree on what the author selected. Reject it at every depth.
func checkValue(d *json.Decoder, depth int) error {
	if depth > 16 {
		return errors.New("too many nested levels")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch t {
	case json.Delim('{'):
		keys := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return e
			}
			key, ok := k.(string)
			// encoding/json otherwise accepts case-insensitive aliases.
			key = strings.ToLower(key)
			if !ok || keys[key] {
				return errors.New("duplicate or invalid field")
			}
			keys[key] = true
			if err := checkValue(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if err := checkValue(d, depth+1); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case nil:
		return errors.New("leave unused fields out instead of passing null")
	}
	return err
}

const limit = 128 * 1024

// Read accepts one small, closed JSON document and never returns untrusted
// field names or values in errors surfaced to the agent or page.
func Read(r io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(raw) > limit {
		return errors.New("expected at most 128 KiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := checkValue(d, 0); err != nil {
		return errors.New("malformed JSON, duplicate fields, nulls or excessive nesting")
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("expected a single JSON value")
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("unsupported fields or invalid types in the v1 document")
	}
	return nil
}

func Validate(r io.Reader) (Pack, error) {
	var p Pack
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return Pack{}, err
	}
	if err := Read(bytes.NewReader(raw), &p); err != nil {
		return Pack{}, err
	}
	if p.Version != 1 || p.Proposal.Version != 1 {
		return Pack{}, errors.New("expected version 1 diner pack and proposal")
	}
	if len(p.Objects) != 2 || p.Objects[0].ID != "room" || p.Objects[1].ID != "set" || !slices.Equal(p.Objects[0].Links, []string{"set"}) {
		return Pack{}, errors.New("include room and its linked furnishing set in order")
	}
	canonical, err := build(p.Proposal.Provenance.Generator, p.Proposal.Seed, p.Proposal.Variant, p.Proposal.Edits)
	if err != nil {
		return Pack{}, err
	}
	// Only the fully reproduced allowlisted projection is ever returned. Compare
	// JSON values to catch missing zero-valued fields, aliases and hidden data.
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return Pack{}, err
	}
	var expected, actual map[string]any
	if err = json.Unmarshal(encoded, &expected); err != nil {
		return Pack{}, err
	}
	if err = json.Unmarshal(raw, &actual); err != nil {
		return Pack{}, err
	}
	if !reflect.DeepEqual(expected["objects"], actual["objects"]) {
		return Pack{}, errors.New("geometry, links, inventory or audience changed outside revision history; reopen the original and revise a furnishing")
	}
	if p.Proposal.ID != canonical.Proposal.ID {
		return Pack{}, errors.New("proposal ID does not match the revision; reopen the original pack")
	}
	if !reflect.DeepEqual(expected, actual) {
		return Pack{}, errors.New("proposal metadata or revision is stale; reopen the original pack")
	}
	return canonical, nil
}

type Revision struct {
	Pack json.RawMessage `json:"pack"`
	Edit
}

func Revise(req Revision) (Pack, error) {
	base, err := Validate(bytes.NewReader(req.Pack))
	if err != nil {
		return Pack{}, fmt.Errorf("base: %w", err)
	}
	p := base.Proposal
	if req.Batch != nil {
		return Pack{}, errors.New("submit a transaction through explore")
	}
	return build(p.Provenance.Generator, p.Seed, p.Variant, append(p.Edits, req.Edit))
}
