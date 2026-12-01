package bench

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// catalogueJSON is the gallery's specimen catalogue, generated from the installed
// @hollis-labs/surface-page/gallery by scripts/bench-catalogue.mjs (make generate). CI fails
// when it is stale, and TestCatalogueMatchesSurface compares its ids with the Surface module's
// own list.
//
//go:embed catalogue.json
var catalogueJSON []byte

// Specimen is one entry of the gallery's catalogue (SPECIMENS).
type Specimen struct {
	// ID is "<section>/<name>": what specimen.html?specimen= takes.
	ID      string `json:"id"`
	Section string `json:"section"`
	// Item is the registry item it shows, when it is about one.
	Item    string `json:"item,omitempty"`
	Variant string `json:"variant,omitempty"`
	State   string `json:"state,omitempty"`
	Title   string `json:"title"`
}

// Section is one gallery tab.
type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Palette is one of GALLERY_PALETTES: the palettes a specimen can be drawn in.
type Palette struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Mode is the palette's own mode, "light" or "dark": what a specimen gets when no mode is asked for.
	Mode string `json:"mode"`
}

// Catalogue is catalogue.json.
type Catalogue struct {
	Surface  string `json:"surface"`
	Registry struct {
		// URL is ui.lock.json's template: {ref} and {name}.
		URL string `json:"url"`
		Ref string `json:"ref"`
	} `json:"registry"`
	Sections  []Section  `json:"sections"`
	Palettes  []Palette  `json:"palettes"`
	Specimens []Specimen `json:"specimens"`

	byID map[string]int
}

func loadCatalogue(b []byte) (*Catalogue, error) {
	var c Catalogue
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("bench: catalogue.json: %w", err)
	}
	if len(c.Specimens) == 0 || len(c.Palettes) == 0 {
		return nil, fmt.Errorf("bench: catalogue.json has no specimens or palettes")
	}
	c.byID = make(map[string]int, len(c.Specimens))
	for i, s := range c.Specimens {
		c.byID[s.ID] = i
	}
	return &c, nil
}

// Specimen is one specimen by id.
func (c *Catalogue) Specimen(id string) (Specimen, bool) {
	i, ok := c.byID[id]
	if !ok {
		return Specimen{}, false
	}
	return c.Specimens[i], true
}

// Palette is one palette by id.
func (c *Catalogue) Palette(id string) (Palette, bool) {
	for _, p := range c.Palettes {
		if p.ID == id {
			return p, true
		}
	}
	return Palette{}, false
}

// Search lists the specimens whose title, id, item, variant or state hold every word of
// query (any case), in catalogue order; section and item narrow it when given.
func (c *Catalogue) Search(query, section, item string) []Specimen {
	words := strings.Fields(strings.ToLower(query))
	out := []Specimen{}
	for _, s := range c.Specimens {
		if section != "" && s.Section != section {
			continue
		}
		if item != "" && s.Item != item {
			continue
		}
		hay := strings.ToLower(strings.Join([]string{s.Title, s.ID, s.Item, s.Variant, s.State}, " "))
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, s)
		}
	}
	return out
}

// Viewports are the frame widths the bench offers, in CSS pixels.
var Viewports = []int{390, 768, 1280}

// Look is how one frame draws a specimen: the palette, the mode, the type style and the
// viewport width. Theme "" follows the palette's own mode.
type Look struct {
	Palette  string `json:"palette"`
	Theme    string `json:"theme,omitempty"`
	Type     string `json:"type"`
	Viewport int    `json:"viewport"`
}

// normal fills in what a look leaves out and refuses what the page would not draw.
func (c *Catalogue) normal(l Look) (Look, error) {
	if l.Palette == "" {
		l.Palette = c.Palettes[0].ID
	} else if _, ok := c.Palette(l.Palette); !ok {
		return l, fmt.Errorf("no palette %q: use one of %s", l.Palette, strings.Join(c.paletteIDs(), ", "))
	}
	switch l.Theme {
	case "", "light", "dark":
	case "default", "palette":
		l.Theme = ""
	default:
		return l, fmt.Errorf("theme is light, dark or empty (the palette's own), not %q", l.Theme)
	}
	switch l.Type {
	case "":
		l.Type = "mixed"
	case "mixed", "mono":
	default:
		return l, fmt.Errorf("type is mixed or mono, not %q", l.Type)
	}
	if l.Viewport == 0 {
		l.Viewport = 1280
	}
	ok := false
	for _, v := range Viewports {
		ok = ok || v == l.Viewport
	}
	if !ok {
		return l, fmt.Errorf("viewport is 390, 768 or 1280, not %d", l.Viewport)
	}
	return l, nil
}

// Mode is the mode the look draws in: the one asked for, else the palette's own.
func (c *Catalogue) Mode(l Look) string {
	if l.Theme != "" {
		return l.Theme
	}
	if p, ok := c.Palette(l.Palette); ok {
		return p.Mode
	}
	return "dark"
}

// Describe says a look in words: "1280 px, Nord (nord), dark, mixed type".
func (c *Catalogue) Describe(l Look) string {
	name := l.Palette
	if p, ok := c.Palette(l.Palette); ok {
		name = p.Name + " (" + p.ID + ")"
	}
	mode := c.Mode(l)
	if l.Theme == "" {
		mode += " (the palette's own)"
	}
	return fmt.Sprintf("%d px, %s, %s, %s type", l.Viewport, name, mode, l.Type)
}

func (c *Catalogue) paletteIDs() []string {
	out := make([]string, 0, len(c.Palettes))
	for _, p := range c.Palettes {
		out = append(out, p.ID)
	}
	return out
}
