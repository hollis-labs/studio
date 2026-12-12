package projects

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hollis-labs/surface/module"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// agent is who acts through the tools.
const agent = "agent"

func decodeIn(in json.RawMessage, v any) error {
	if len(in) == 0 || string(in) == "null" {
		in = raw(`{}`)
	}
	if err := json.Unmarshal(in, v); err != nil {
		return errors.New("the input must be a JSON object: " + err.Error())
	}
	return nil
}

func (m *mod) tools() []module.Tool {
	return []module.Tool{
		{
			Name: "projects_list", Level: module.LevelRead,
			Description: "The owner's projects (what work is for) with their tags, spend (today, 7 days, all time), asset count and which one is current (current: true; the top-level current names it). " +
				"Check it before you generate: media_* calls are recorded under the current project. Also lists every tag in use.",
			Input: raw(`{"type":"object","properties":{"status":{"type":"string","enum":["active","archived","all"],"description":"Default active."},` +
				`"query":{"type":"string","description":"Words in the name, slug, description or tags."},"tag":{"type":"string","description":"Only projects with this tag."}}}`),
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ Status, Query, Tag string }
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				return m.list(ctx, listFilter{status: a.Status, query: a.Query, tag: a.Tag})
			},
		},
		{
			Name: "projects_get", Level: module.LevelRead,
			Description: "One project whole: description, tags, its media Kit (kit_info: the current version and the identity, variant and voice ids image and voice calls can name), whether it is current, its related links (references to Tesseract records, Align proposals, notes, other projects), " +
				"its assets (made under it by media_* calls, or assigned) and its spend (today, 7 days, all time, by provider and by tag).",
			Input: raw(`{"type":"object","required":["slug"],"properties":{"slug":{"type":"string"}}}`),
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ Slug string }
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				return m.detail(ctx, strings.ToLower(strings.TrimSpace(a.Slug)))
			},
		},
		{
			Name: "projects_create", Level: module.LevelWrite,
			Description: "Make a project. The slug is made from the name unless given. Tags are lowercase buckets (sandbox, homebrew, game-dev, the-city); every media call under the project carries them. " +
				"It does not become current: projects_activate does that.",
			Input: raw(`{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"slug":{"type":"string","description":"Lower case letters, digits and dashes. Default: from the name."},` +
				`"description":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Name string }
				_ = json.Unmarshal(in, &a)
				return "Create the project " + clip(a.Name, 80)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Name, Slug, Description string
					Tags                    []string
				}
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				p, err := m.st.create(ctx, a.Name, a.Slug, a.Description, a.Tags, m.now())
				if err != nil {
					return nil, err
				}
				m.changed(p.Slug, "created")
				return p, nil
			},
		},
		{
			Name: "projects_update", Level: module.LevelWrite,
			Description: "Change a project: name, description, tags (tags replaces them all; add_tags and remove_tags change some), status (active, archived; an archived project stops being current) " +
				"or kit (the slug of a media Kit in the design suite, checked against its Kits; \"\" clears it). Calls already made keep the tags they were recorded with.",
			Input: raw(`{"type":"object","required":["slug"],"properties":{"slug":{"type":"string"},"name":{"type":"string"},"description":{"type":"string"},` +
				`"tags":{"type":"array","items":{"type":"string"}},"add_tags":{"type":"array","items":{"type":"string"}},"remove_tags":{"type":"array","items":{"type":"string"}},` +
				`"status":{"type":"string","enum":["active","archived"]},` +
				`"kit":{"type":"string","description":"The media Kit (the project's style bible in the design suite) its image and voice calls use: a slug design_kit_list names. \"\" clears it. Studio does not edit Kits."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Slug string }
				_ = json.Unmarshal(in, &a)
				return "Update the project " + clip(a.Slug, 80)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Slug string `json:"slug"`
					Patch
				}
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				p, err := m.update(ctx, strings.ToLower(strings.TrimSpace(a.Slug)), a.Patch)
				if err != nil {
					return nil, err
				}
				m.changed(p.Slug, "updated")
				return p, nil
			},
		},
		{
			Name: "projects_link", Level: module.LevelWrite,
			Description: "Relate something to a project by reference, so work across the system can be found from it: a Tesseract record (tesseract:01…), a Registry record (registry:project:x), " +
				"an Align proposal (align:ap_…), a note or file path, another project (studio.project:<slug>), an asset (design/ast_…). Give a short label. remove: true takes the link away.",
			Input: raw(`{"type":"object","required":["slug","ref"],"properties":{"slug":{"type":"string"},"ref":{"type":"string","description":"The reference as written in text."},` +
				`"label":{"type":"string","description":"What it is to the project, in a few words."},"remove":{"type":"boolean"}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct {
					Slug, Ref string
					Remove    bool
				}
				_ = json.Unmarshal(in, &a)
				if a.Remove {
					return "Unlink " + clip(a.Ref, 60) + " from " + a.Slug
				}
				return "Link " + clip(a.Ref, 60) + " to " + a.Slug
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Slug, Ref, Label string
					Remove           bool
				}
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				slug := strings.ToLower(strings.TrimSpace(a.Slug))
				if a.Remove {
					if _, err := m.st.get(ctx, slug); err != nil {
						return nil, err
					}
					ok, err := m.st.unlink(ctx, slug, a.Ref)
					if err != nil {
						return nil, err
					}
					if ok {
						m.changed(slug, "link")
					}
					return map[string]any{"removed": ok}, nil
				}
				l, err := m.st.link(ctx, slug, a.Ref, a.Label, agent, m.now())
				if err != nil {
					return nil, err
				}
				m.changed(slug, "link")
				return l, nil
			},
		},
		{
			Name: "projects_assign_asset", Level: module.LevelWrite,
			Description: "Assign an asset to a project by hand (one made before the project, or under another). What a project's media_* calls make is its own already. remove: true takes it away.",
			Input: raw(`{"type":"object","required":["slug","suite","asset_id"],"properties":{"slug":{"type":"string"},"suite":{"type":"string","description":"design or audio"},` +
				`"asset_id":{"type":"string"},"remove":{"type":"boolean"}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct {
					Slug    string `json:"slug"`
					Suite   string `json:"suite"`
					AssetID string `json:"asset_id"`
				}
				_ = json.Unmarshal(in, &a)
				return "Assign " + a.Suite + "/" + clip(a.AssetID, 40) + " to " + a.Slug
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Slug    string `json:"slug"`
					Suite   string `json:"suite"`
					AssetID string `json:"asset_id"`
					Remove  bool   `json:"remove"`
				}
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				slug := strings.ToLower(strings.TrimSpace(a.Slug))
				if a.Remove {
					ok, err := m.st.unassign(ctx, slug, strings.TrimSpace(a.Suite), strings.TrimSpace(a.AssetID))
					if err != nil {
						return nil, err
					}
					if ok {
						m.changed(slug, "asset")
					}
					return map[string]any{"removed": ok}, nil
				}
				return m.assign(ctx, slug, strings.TrimSpace(a.Suite), strings.TrimSpace(a.AssetID))
			},
		},
		{
			Name: "projects_activate", Level: module.LevelAct,
			Description: "Make a project the current one: media_* calls are recorded under it and its tags from now on (Create's picker follows). slug \"\" or none: no current project. " +
				"Switch only when the owner's work has moved, and say that you did.",
			Input: raw(`{"type":"object","required":["slug"],"properties":{"slug":{"type":"string"}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Slug string }
				_ = json.Unmarshal(in, &a)
				if a.Slug == "" || a.Slug == "none" {
					return "No current project"
				}
				return "Make " + clip(a.Slug, 60) + " the current project"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ Slug string }
				if err := decodeIn(in, &a); err != nil {
					return nil, err
				}
				b, err := m.activate(ctx, a.Slug)
				if err != nil {
					return nil, err
				}
				return map[string]any{"current": b}, nil
			},
		},
	}
}
