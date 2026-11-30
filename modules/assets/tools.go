package assets

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hollis-labs/surface/module"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// Row is one asset as assets_search returns it: enough to choose, by id.
type Row struct {
	ID             string   `json:"id"`
	Suite          string   `json:"suite"`
	Kind           string   `json:"kind"`
	Format         string   `json:"format,omitempty"`
	Prompt         string   `json:"prompt"`
	Provider       string   `json:"provider"`
	Model          string   `json:"model,omitempty"`
	Tool           string   `json:"tool,omitempty"`
	CostUSD        *float64 `json:"cost_usd"`
	CostIsEstimate bool     `json:"cost_is_estimate,omitempty"`
	CreatedAt      string   `json:"created"`
	Missing        bool     `json:"missing,omitempty"`
}

func rowOf(a Asset) Row {
	return Row{ID: a.ID, Suite: a.Suite, Kind: a.Kind, Format: a.Format, Prompt: clip(a.Prompt, 140), Provider: a.Provider,
		Model: a.Model, Tool: a.Tool, CostUSD: a.CostUSD, CostIsEstimate: a.CostIsEstimate, CreatedAt: a.CreatedAt, Missing: a.Missing}
}

func (m *mod) tools() []module.Tool {
	return []module.Tool{
		{
			Name: "assets_search", Level: module.LevelRead,
			Description: "Search the library of assets the design suite (images, vectors, 3D) and the audio suite (voice, sound effects, music) have made. " +
				"query matches every word in the prompt, provider, model, tool or id. Newest first unless sort says otherwise. " +
				"Returns compact rows (id, suite, kind, clipped prompt, provider/model, cost, created) and the total; use assets_get for one in full.",
			Input: raw(`{"type":"object","properties":{"query":{"type":"string"},"suite":{"type":"string","enum":["design","audio"]},` +
				`"kind":{"type":"string","description":"design: raster, vector, 3d; audio: audio, video, data, text, subtitle"},"provider":{"type":"string"},` +
				`"since":{"type":"string","description":"made on or after: a date (2026-11-30), a time (RFC 3339) or an age (7d, 12h)"},` +
				`"sort":{"type":"string","enum":["newest","oldest","cost"]},"limit":{"type":"integer","description":"Default 20, at most 100."},` +
				`"include_missing":{"type":"boolean","description":"Also list assets the suites no longer have."}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ Query string }
				_ = json.Unmarshal(in, &a)
				return "Search assets: " + clip(a.Query, 80)
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct {
					Query, Suite, Kind, Provider, Since, Sort string
					Limit                                     int
					IncludeMissing                            bool `json:"include_missing"`
				}
				if len(in) > 0 {
					if err := json.Unmarshal(in, &a); err != nil {
						return nil, errors.New("the input must be a JSON object")
					}
				}
				if a.Limit <= 0 {
					a.Limit = 20
				}
				f, err := filterOf(a.Query, a.Suite, a.Kind, a.Provider, a.Since, a.Sort, min(a.Limit, 100), 0, m.now())
				if err != nil {
					return nil, err
				}
				f.Missing = a.IncludeMissing
				found, total, err := m.st.search(ctx, f)
				if err != nil {
					return nil, err
				}
				rows := make([]Row, 0, len(found))
				for _, x := range found {
					rows = append(rows, rowOf(x))
				}
				out := map[string]any{"total": total, "count": len(rows), "assets": rows}
				var down []string
				for _, s := range m.statuses() {
					if s.State == "down" || s.State == "never" {
						down = append(down, s.Suite+" ("+s.State+")")
					}
				}
				if len(down) > 0 {
					out["note"] = "Not synced just now: " + strings.Join(down, ", ") + ". The index has what it last read of them."
				}
				return out, nil
			},
		},
		{
			Name: "assets_get", Level: module.LevelRead,
			Description: "One asset in full: its provenance manifest (prompt, provider, model, params, cost and how it was costed, job, hash, size, licence note), " +
				"its parents (what it was made from) and its children (what was made from it), and whether a variation can be made of it.",
			Input: raw(`{"type":"object","required":["id"],"properties":{"id":{"type":"string","description":"the asset id (ast_... design, aas_... audio)"},"suite":{"type":"string","enum":["design","audio"]}}}`),
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ ID, Suite string }
				_ = json.Unmarshal(in, &a)
				if strings.TrimSpace(a.ID) == "" {
					return nil, errors.New("id is required")
				}
				d, err := m.detail(ctx, a.Suite, strings.TrimSpace(a.ID))
				if errors.Is(err, errNotFound) {
					return nil, errors.New("no asset " + a.ID + " in the index (assets_search finds them; a new one shows after the next sync)")
				}
				return d, err
			},
		},
		{
			Name: "assets_open", Level: module.LevelAct,
			Description: "Open an asset's file in the Viewer, where the owner can look at it and mark what they mean on it. Pictures, video and sound.",
			Input:       raw(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"suite":{"type":"string","enum":["design","audio"]}}}`),
			Describe: func(in json.RawMessage) string {
				var a struct{ ID string }
				_ = json.Unmarshal(in, &a)
				return "Open " + clip(a.ID, 40) + " in the Viewer"
			},
			Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
				var a struct{ ID, Suite string }
				_ = json.Unmarshal(in, &a)
				if strings.TrimSpace(a.ID) == "" {
					return nil, errors.New("id is required")
				}
				x, err := m.st.get(ctx, a.Suite, strings.TrimSpace(a.ID))
				if err != nil {
					return nil, errors.New("no asset " + a.ID + " in the index")
				}
				return m.openInViewer(ctx, x)
			},
		},
	}
}
