package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hollis-labs/surface/module"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

const lookProps = `"palette":{"type":"string","description":"A gallery palette id (bench_specimens lists them); the first palette when absent."},` +
	`"theme":{"type":"string","enum":["light","dark",""],"description":"The mode; empty or absent follows the palette's own."},` +
	`"type":{"type":"string","enum":["mixed","mono"],"description":"The type style; mixed by default."},` +
	`"viewport":{"type":"integer","enum":[390,768,1280],"description":"The frame width in CSS pixels; 1280 by default."}`

func decode(in json.RawMessage, v any) error {
	if len(in) == 0 {
		return nil
	}
	if err := json.Unmarshal(in, v); err != nil {
		return errors.New("the input must be a JSON object of the tool's fields")
	}
	return nil
}

// MarkRow is one mark as bench_marks returns it.
type MarkRow struct {
	N       int                `json:"n"`
	ID      string             `json:"id"`
	Body    string             `json:"body"`
	Author  string             `json:"author"`
	Status  string             `json:"status"`
	Created string             `json:"created"`
	Where   string             `json:"where"`
	Anchor  *Anchor            `json:"anchor,omitempty"`
	Replies []module.MarkReply `json:"replies,omitempty"`
}

// lookFor is the look a tool uses when it is given none: the open bench window's frame A when
// it shows the same specimen, else the defaults; what the input names wins.
func (m *mod) lookFor(ctx context.Context, specimen string, in Look) (Look, error) {
	base := Look{}
	if w, ok := m.benchWindow(ctx); ok {
		if a := argsOf(w.Args); a.Specimen == specimen {
			base = a.A
		}
	}
	if in.Palette != "" {
		base.Palette = in.Palette
	}
	if in.Theme != "" {
		base.Theme = in.Theme
	}
	if in.Type != "" {
		base.Type = in.Type
	}
	if in.Viewport != 0 {
		base.Viewport = in.Viewport
	}
	return m.cat.normal(base)
}

// specimenOr is the specimen named, or the one the bench window shows.
func (m *mod) specimenOr(ctx context.Context, id string) (Specimen, error) {
	if id == "" {
		if w, ok := m.benchWindow(ctx); ok {
			id = argsOf(w.Args).Specimen
		}
	}
	if id == "" {
		return Specimen{}, errors.New("name a specimen (no bench window shows one)")
	}
	s, ok := m.cat.Specimen(id)
	if !ok {
		return Specimen{}, fmt.Errorf("no specimen %q (bench_specimens lists them)", id)
	}
	return s, nil
}

func (m *mod) tools() []module.Tool {
	return []module.Tool{
		{
			Name: "bench_open", Level: module.LevelAct,
			Description: "Open the Component Workbench on a gallery specimen, in a look: palette, mode (theme), type style and viewport width. " +
				"Give compare with a second look to show two frames side by side (say 1280 dark beside 390 light, or two palettes). " +
				"An open bench window moves to it. Use bench_specimens to find the id.",
			Input: raw(`{"type":"object","required":["specimen"],"properties":{"specimen":{"type":"string","description":"The specimen id, <section>/<name>, such as controls/button-outline."},` +
				lookProps + `,"compare":{"type":"object","description":"Frame B's look, to compare; absent shows one frame.","properties":{` + lookProps + `}}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Specimen string }
				_ = json.Unmarshal(in, &a)
				return "Open the Component Workbench on " + a.Specimen
			},
			Run: func(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Specimen string `json:"specimen"`
					Look
					Compare *Look `json:"compare"`
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				s, ok := m.cat.Specimen(a.Specimen)
				if !ok {
					return nil, fmt.Errorf("no specimen %q (bench_specimens lists them)", a.Specimen)
				}
				la, err := m.cat.normal(a.Look)
				if err != nil {
					return nil, err
				}
				args := Args{Specimen: s.ID, A: la}
				if a.Compare != nil {
					lb, err := m.cat.normal(*a.Compare)
					if err != nil {
						return nil, fmt.Errorf("compare: %w", err)
					}
					args.Compare, args.B = true, &lb
				}
				w, err := h.Desk().Open(ctx, view, module.OpenOptions{Args: args.toMap(), Title: "Workbench: " + s.Title, Reason: "review " + s.ID})
				if err != nil {
					return nil, err
				}
				out := map[string]any{"window": w.ID, "specimen": s.ID, "frame_a": m.cat.Describe(la)}
				if args.B != nil {
					out["frame_b"] = m.cat.Describe(*args.B)
				}
				if w.Held {
					out["held"] = "The owner is working in the bench window; the change waits for them."
				}
				return out, nil
			},
		},
		{
			Name: "bench_specimens", Level: module.LevelRead,
			Description: "Search the gallery's specimen catalogue: every component Studio has installed, in its variants and states. " +
				"query matches every word in the title, id, registry item, variant or state; section and item narrow it. " +
				"Returns the specimens (id, section, item, variant, state, title), the sections and the palettes a frame can use.",
			Input: raw(`{"type":"object","properties":{"query":{"type":"string"},"section":{"type":"string","description":"A gallery section id: view-kit, cards, workflows, theme, controls, display, overlays, chat, cite, genui, ade, windows."},` +
				`"item":{"type":"string","description":"A registry item name, such as button or card-approval."},"limit":{"type":"integer","description":"Default 40, at most 250."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Query string }
				_ = json.Unmarshal(in, &a)
				return "Search the specimens: " + clip(a.Query, 60)
			},
			Run: func(_ context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Query, Section, Item string
					Limit                int
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				if a.Limit <= 0 {
					a.Limit = 40
				}
				found := m.cat.Search(a.Query, a.Section, a.Item)
				total := len(found)
				if len(found) > min(a.Limit, 250) {
					found = found[:min(a.Limit, 250)]
				}
				return map[string]any{"total": total, "count": len(found), "specimens": found, "sections": m.cat.Sections,
					"palettes": m.cat.Palettes, "viewports": Viewports, "surface": m.cat.Registry.Ref}, nil
			},
		},
		{
			Name: "bench_marks", Level: module.LevelRead,
			Description: "The marks on a specimen in the Component Workbench: each comment with where it points (a box or pin as fractions of the frame, " +
				"and the frame's palette, mode, type and viewport) and its replies. Open marks only unless include_resolved. " +
				"Without specimen, the one the bench window shows.",
			Input: raw(`{"type":"object","properties":{"specimen":{"type":"string"},"include_resolved":{"type":"boolean"}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Specimen string }
				_ = json.Unmarshal(in, &a)
				return "Read the marks on " + a.Specimen
			},
			Run: func(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Specimen        string `json:"specimen"`
					IncludeResolved bool   `json:"include_resolved"`
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				s, err := m.specimenOr(ctx, a.Specimen)
				if err != nil {
					return nil, err
				}
				marks, err := h.Marks().List(ctx, ref(s.ID))
				if err != nil {
					return nil, err
				}
				rows := []MarkRow{}
				n := 0
				for _, mk := range marks {
					if mk.Status != "resolved" {
						n++
					} else if !a.IncludeResolved {
						continue
					}
					r := MarkRow{ID: mk.ID, Body: mk.Body, Author: mk.Author, Status: mk.Status, Created: mk.Created, Replies: mk.Replies, Where: "the specimen as a whole"}
					if mk.Status != "resolved" {
						r.N = n
					}
					if an, ok := anchorOf(mk); ok {
						r.Anchor, r.Where = &an, m.cat.where(an)
					}
					rows = append(rows, r)
				}
				return map[string]any{"specimen": s.ID, "ref": ref(s.ID), "open": n, "marks": rows}, nil
			},
		},
		{
			Name: "bench_mark", Level: module.LevelWrite,
			Description: "Pin a comment to a region of a specimen's frame in the Component Workbench, as the owner would: a box with x, y, w and h as fractions " +
				"of the frame (0 to 1; w and h 0 for a pin). The look (palette, theme, type, viewport) defaults to the bench window's frame A when it shows " +
				"this specimen; give it when the mark is about another look. Be precise: the box should cover just the part the comment is about.",
			Input: raw(`{"type":"object","required":["specimen","comment","x","y","w","h"],"properties":{"specimen":{"type":"string"},"comment":{"type":"string","description":"Markdown."},` +
				`"x":{"type":"number","minimum":0,"maximum":1},"y":{"type":"number","minimum":0,"maximum":1},"w":{"type":"number","minimum":0,"maximum":1},"h":{"type":"number","minimum":0,"maximum":1},` +
				lookProps + `}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Specimen, Comment string }
				_ = json.Unmarshal(in, &a)
				return "Mark " + a.Specimen + ": " + clip(a.Comment, 80)
			},
			Run: func(ctx context.Context, h module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Specimen string `json:"specimen"`
					Comment  string `json:"comment"`
					Look
				}
				// The box apart, so a missing field is told from a zero.
				var box struct{ X, Y, W, H *float64 }
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				_ = json.Unmarshal(in, &box)
				s, ok := m.cat.Specimen(a.Specimen)
				if !ok {
					return nil, fmt.Errorf("no specimen %q (bench_specimens lists them)", a.Specimen)
				}
				if a.Comment == "" {
					return nil, errors.New("a mark needs a comment")
				}
				if box.X == nil || box.Y == nil || box.W == nil || box.H == nil {
					return nil, errors.New("give x, y, w and h, fractions of the frame (w and h 0 for a pin)")
				}
				x, y, w, hh := *box.X, *box.Y, *box.W, *box.H
				for _, f := range []float64{x, y, w, hh} {
					if f < 0 || f > 1 {
						return nil, errors.New("x, y, w and h are fractions of the frame, 0 to 1")
					}
				}
				if x+w > 1.0001 || y+hh > 1.0001 {
					return nil, errors.New("the box runs off the frame: x+w and y+h must be at most 1")
				}
				look, err := m.lookFor(ctx, s.ID, a.Look)
				if err != nil {
					return nil, err
				}
				an := Anchor{Specimen: s.ID, Palette: look.Palette, Theme: m.cat.Mode(look), Type: look.Type, Viewport: look.Viewport, X: x, Y: y, W: w, H: hh}
				b, _ := json.Marshal(an)
				mk, err := h.Marks().Add(ctx, module.Mark{Ref: ref(s.ID), Anchor: b, Body: a.Comment, Author: "agent"})
				if err != nil {
					return nil, err
				}
				return map[string]any{"id": mk.ID, "ref": mk.Ref, "where": m.cat.where(an)}, nil
			},
		},
		{
			Name: "bench_export", Level: module.LevelAct,
			Description: "Export a specimen's feedback from the Component Workbench as a new note, and open it: the specimen (id, title, item, variant, state), " +
				"the look in front, and every open mark with where it points and its replies. Without specimen, the bench window's, in its looks.",
			Input: raw(`{"type":"object","properties":{"specimen":{"type":"string"},` + lookProps + `}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Specimen string }
				_ = json.Unmarshal(in, &a)
				return "Export the workbench feedback on " + a.Specimen + " as a note"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Specimen string `json:"specimen"`
					Look
				}
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				s, err := m.specimenOr(ctx, a.Specimen)
				if err != nil {
					return nil, err
				}
				req := ExportRequest{Specimen: s.ID}
				if w, ok := m.benchWindow(ctx); ok {
					if wa := argsOf(w.Args); wa.Specimen == s.ID && wa.Compare && wa.B != nil {
						req.B = wa.B
					}
				}
				if req.A, err = m.lookFor(ctx, s.ID, a.Look); err != nil {
					return nil, err
				}
				return m.export(ctx, req)
			},
		},
		{
			Name: "bench_source", Level: module.LevelRead,
			Description: "The source of the Surface registry item a specimen shows (or of an item by name), from Surface's public registry at Studio's pinned " +
				"version: its files (the component's TSX, any CSS), dependencies and the registry items it builds on. Read it before judging a component.",
			Input: raw(`{"type":"object","properties":{"specimen":{"type":"string","description":"A specimen id; its registry item is read."},"item":{"type":"string","description":"A registry item name, such as button."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Specimen, Item string }
				_ = json.Unmarshal(in, &a)
				return "Read the registry source of " + a.Item + a.Specimen
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ Specimen, Item string }
				if err := decode(in, &a); err != nil {
					return nil, err
				}
				item := a.Item
				if item == "" {
					s, err := m.specimenOr(ctx, a.Specimen)
					if err != nil {
						return nil, err
					}
					if s.Item == "" {
						return nil, fmt.Errorf("%s draws a composition of several items, not one: name the item", s.ID)
					}
					item = s.Item
				}
				return m.source(ctx, item)
			},
		},
	}
}
