package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A project may point at a media Kit: a versioned style bible the design suite owns (Studio
// never edits one). The project keeps only the slug. The media module reads the Kit for each
// image or voice call under the project and pins it (slug@n); this module asks the media
// module's commands for the Kits there are (media.kits) and for one to show (media.kit_get),
// so it needs no suite client of its own.

// kitLookup bounds one question about Kits to the media module (which asks the design suite).
const kitLookup = 20 * time.Second

func (m *mod) askMedia(ctx context.Context, id string, args map[string]any, into any) error {
	c, cancel := context.WithTimeout(ctx, kitLookup)
	defer cancel()
	out, err := m.h.RunCommand(c, id, args)
	if err != nil {
		return err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

// KitEntry is one Kit as design_kit_list names it (through media.kits).
type KitEntry struct {
	Slug       string   `json:"slug"`
	Version    int      `json:"version"`
	Title      string   `json:"title"`
	Archived   bool     `json:"archived"`
	Identities []string `json:"identities"`
	Variants   []string `json:"variants"`
	VoiceCast  []string `json:"voice_cast"`
	Error      string   `json:"error,omitempty"`
}

// kits is the design suite's Kits, archived ones too.
func (m *mod) kits(ctx context.Context) ([]KitEntry, error) {
	var out struct {
		Kits []KitEntry `json:"kits"`
	}
	if err := m.askMedia(ctx, "media.kits", map[string]any{"include_archived": true}, &out); err != nil {
		return nil, err
	}
	if out.Kits == nil {
		out.Kits = []KitEntry{}
	}
	return out.Kits, nil
}

// checkKit refuses a Kit the design suite does not list (or lists archived, or cannot read).
// It never lets an unchecked slug through: when the Kits cannot be listed, nothing changes.
func (m *mod) checkKit(ctx context.Context, slug string) error {
	ks, err := m.kits(ctx)
	if err != nil {
		return fmt.Errorf("the Kit %q could not be checked: the design suite's Kits could not be listed (%v). Nothing was changed", slug, err)
	}
	var known []string
	for _, k := range ks {
		if k.Slug == slug {
			switch {
			case k.Error != "":
				return fmt.Errorf("the Kit %q cannot be read in the design suite (%s). Nothing was changed", slug, k.Error)
			case k.Archived:
				return fmt.Errorf("the Kit %q is archived in the design suite. Nothing was changed", slug)
			}
			return nil
		}
		if !k.Archived && k.Error == "" {
			known = append(known, k.Slug)
		}
	}
	list := "there are none yet"
	if len(known) > 0 {
		list = "it has " + strings.Join(known, ", ")
	}
	return fmt.Errorf("there is no Kit %q in the design suite (%s). Kits are made in the design suite; a project only points at one. Nothing was changed", slug, list)
}

// KitInfo is the project's Kit as the media module reads it now (media.kit_get): its current
// version, title and the ids a call can name. Shown, never stored.
type KitInfo struct {
	Ref        string `json:"ref"`
	Slug       string `json:"slug"`
	Version    int    `json:"version"`
	Title      string `json:"title"`
	Archived   bool   `json:"archived"`
	Versions   []int  `json:"versions"`
	Identities []struct {
		ID    string `json:"id"`
		Kind  string `json:"kind,omitempty"`
		Title string `json:"title,omitempty"`
	} `json:"identities"`
	Variants       []string `json:"variants"`
	DefaultVariant string   `json:"default_variant,omitempty"`
	Framing        []string `json:"framing"`
	VoiceCast      []struct {
		ID       string `json:"id"`
		Provider string `json:"provider"`
		Voice    string `json:"voice"`
		Model    string `json:"model,omitempty"`
	} `json:"voice_cast"`
	ImageDefaults map[string]any `json:"image_defaults,omitempty"`
}

func (m *mod) kitInfo(ctx context.Context, slug string) (*KitInfo, error) {
	var k KitInfo
	if err := m.askMedia(ctx, "media.kit_get", map[string]any{"slug": slug}, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// update is a change to a project from the tool or the route: a Kit it sets is checked first.
func (m *mod) update(ctx context.Context, slug string, c Patch) (Project, error) {
	if _, err := m.st.get(ctx, slug); err != nil {
		return Project{}, err
	}
	if c.Kit != nil {
		k := strings.ToLower(strings.TrimSpace(*c.Kit))
		if k != "" && k != "none" {
			if !kitRe.MatchString(k) {
				return Project{}, fmt.Errorf("a Kit is named by its slug (lower case letters, digits and dashes), not %q", *c.Kit)
			}
			if err := m.checkKit(ctx, k); err != nil {
				return Project{}, err
			}
		}
	}
	return m.st.update(ctx, slug, c, m.now())
}
