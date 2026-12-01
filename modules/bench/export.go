package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"
)

// Anchor is where a bench mark points: the specimen and the look of the frame it was made on,
// and a box as fractions of that frame (a pin has no size).
type Anchor struct {
	Specimen string  `json:"specimen"`
	Palette  string  `json:"palette"`
	Theme    string  `json:"theme"`
	Type     string  `json:"type"`
	Viewport int     `json:"viewport"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
}

// ref is what a specimen's marks are pinned to, and what its window reports.
func ref(specimen string) string { return "bench:" + specimen }

func anchorOf(m module.Mark) (Anchor, bool) {
	var a Anchor
	if len(m.Anchor) == 0 || json.Unmarshal(m.Anchor, &a) != nil || a.Viewport == 0 {
		return a, false
	}
	return a, true
}

// Feedback is a specimen's feedback as a note: its title and its Markdown.
type Feedback struct {
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
	Open     int    `json:"open"`
	Resolved int    `json:"resolved"`
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

// where says a mark's anchor in words.
func (c *Catalogue) where(a Anchor) string {
	box := fmt.Sprintf("a pin at x %s, y %s", pct(a.X), pct(a.Y))
	if a.W > 0 || a.H > 0 {
		box = fmt.Sprintf("a box at x %s, y %s, %s wide, %s high", pct(a.X), pct(a.Y), pct(a.W), pct(a.H))
	}
	mode := a.Theme
	if mode == "" {
		mode = c.Mode(Look{Palette: a.Palette})
	}
	name := a.Palette
	if p, ok := c.Palette(a.Palette); ok {
		name = p.Name
	}
	return fmt.Sprintf("%s of the frame; %d px, %s, %s, %s type", box, a.Viewport, name, mode, a.Type)
}

// feedback builds the Markdown for a specimen: what it is, the settings in front, and every
// open mark with its anchor and its thread. Resolved marks are counted, not listed.
func (c *Catalogue) feedback(s Specimen, a Look, b *Look, marks []module.Mark, now time.Time) Feedback {
	f := Feedback{Title: "Workbench: " + s.Title}
	var w strings.Builder
	fmt.Fprintf(&w, "# %s\n\n", f.Title)
	fmt.Fprintf(&w, "- **Specimen:** `%s` (%s)\n", s.ID, c.sectionTitle(s.Section))
	if s.Item != "" {
		fmt.Fprintf(&w, "- **Registry item:** `%s` at Surface %s\n", s.Item, c.Registry.Ref)
	} else {
		w.WriteString("- **Registry item:** none (a composition of several)\n")
	}
	if s.Variant != "" {
		fmt.Fprintf(&w, "- **Variant:** %s\n", s.Variant)
	}
	if s.State != "" {
		fmt.Fprintf(&w, "- **State:** %s\n", s.State)
	}
	if b != nil {
		fmt.Fprintf(&w, "- **Frame A:** %s\n", c.Describe(a))
		fmt.Fprintf(&w, "- **Frame B:** %s\n", c.Describe(*b))
	} else {
		fmt.Fprintf(&w, "- **Settings:** %s\n", c.Describe(a))
	}
	fmt.Fprintf(&w, "- **Exported:** %s\n", now.UTC().Format("2006-01-02 15:04 UTC"))

	var open []module.Mark
	for _, m := range marks {
		if m.Status == "resolved" {
			f.Resolved++
			continue
		}
		open = append(open, m)
	}
	f.Open = len(open)
	fmt.Fprintf(&w, "\n## Open marks (%d)\n", len(open))
	if len(open) == 0 {
		w.WriteString("\nNo open marks.\n")
	}
	for i, m := range open {
		body := strings.TrimSpace(m.Body)
		head, _, _ := strings.Cut(body, "\n")
		fmt.Fprintf(&w, "\n### %d. %s\n\n", i+1, clip(head, 80))
		if an, ok := anchorOf(m); ok {
			fmt.Fprintf(&w, "- **Where:** %s\n", c.where(an))
		} else {
			w.WriteString("- **Where:** the specimen as a whole\n")
		}
		fmt.Fprintf(&w, "- **By:** %s, %s\n\n", m.Author, day(m.Created))
		w.WriteString(quote(body))
		for _, r := range m.Replies {
			fmt.Fprintf(&w, "\n**%s** (%s):\n\n%s", r.Author, day(r.Created), quote(strings.TrimSpace(r.Body)))
		}
	}
	if f.Resolved > 0 {
		fmt.Fprintf(&w, "\n%d resolved mark(s) not listed.\n", f.Resolved)
	}
	f.Markdown = w.String()
	return f
}

func (c *Catalogue) sectionTitle(id string) string {
	for _, s := range c.Sections {
		if s.ID == id {
			return s.Title
		}
	}
	return id
}

func quote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

func day(ts string) string {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.UTC().Format("2006-01-02 15:04")
	}
	return ts
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ExportRequest is what the view and bench_export send: the specimen and the looks in front.
type ExportRequest struct {
	Specimen string `json:"specimen"`
	A        Look   `json:"a"`
	B        *Look  `json:"b,omitempty"`
}

// feedbackFor reads the specimen's marks and builds its feedback.
func (m *mod) feedbackFor(ctx context.Context, req ExportRequest) (Feedback, error) {
	s, ok := m.cat.Specimen(req.Specimen)
	if !ok {
		return Feedback{}, fmt.Errorf("no specimen %q (bench_specimens lists them)", req.Specimen)
	}
	a, err := m.cat.normal(req.A)
	if err != nil {
		return Feedback{}, err
	}
	var b *Look
	if req.B != nil {
		bb, err := m.cat.normal(*req.B)
		if err != nil {
			return Feedback{}, err
		}
		b = &bb
	}
	marks, err := m.h.Marks().List(ctx, ref(s.ID))
	if err != nil {
		return Feedback{}, err
	}
	return m.cat.feedback(s, a, b, marks, m.now()), nil
}

// export makes the feedback a note: notes.new {title, text} creates it and opens it.
func (m *mod) export(ctx context.Context, req ExportRequest) (map[string]any, error) {
	f, err := m.feedbackFor(ctx, req)
	if err != nil {
		return nil, err
	}
	note, err := m.h.RunCommand(ctx, "notes.new", map[string]any{"title": f.Title, "text": f.Markdown})
	if err != nil {
		return nil, fmt.Errorf("the note could not be made: %w", err)
	}
	return map[string]any{"title": f.Title, "open": f.Open, "resolved": f.Resolved, "note": note}, nil
}
