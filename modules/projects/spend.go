package projects

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

// The media module keeps the ledger: what each paid call cost, under which project and tags,
// and what it made. This module asks it with its media.spend command (the modules do not
// import each other). Without the media module, or when it fails, a project has no spend to
// show and only its assigned assets; nothing else stops working.

// spendLookup bounds one question to the media module.
const spendLookup = 3 * time.Second

// mediaSpend is media.spend's answer, as far as this module reads it.
type mediaSpend struct {
	PeriodUSD   float64         `json:"period_usd"`
	PeriodCalls int             `json:"period_calls"`
	ByProvider  []ProviderSpend `json:"by_provider"`
	ByProject   []GroupSpend    `json:"by_project"`
	ByTag       []GroupSpend    `json:"by_tag"`
	Assets      []struct {
		Suite     string `json:"suite"`
		AssetID   string `json:"asset_id"`
		CreatedAt string `json:"created_at"`
	} `json:"assets"`
}

// ProviderSpend is one provider's share of a project's spend.
type ProviderSpend struct {
	Suite    string  `json:"suite"`
	Provider string  `json:"provider"`
	Calls    int     `json:"calls"`
	USD      float64 `json:"usd"`
}

// GroupSpend is one project's or tag's share.
type GroupSpend struct {
	Key   string  `json:"key"`
	Calls int     `json:"calls"`
	USD   float64 `json:"usd"`
}

func (m *mod) mediaSpend(ctx context.Context, args map[string]any) (mediaSpend, error) {
	c, cancel := context.WithTimeout(ctx, spendLookup)
	defer cancel()
	out, err := m.h.RunCommand(c, "media.spend", args)
	if err != nil {
		return mediaSpend{}, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return mediaSpend{}, err
	}
	var s mediaSpend
	err = json.Unmarshal(b, &s)
	return s, err
}

// Totals is a project's spend today, over the last seven days (today and the six before) and
// all time, in the media module's day_timezone.
type Totals struct {
	TodayUSD float64 `json:"today_usd"`
	WeekUSD  float64 `json:"week_usd"`
	AllUSD   float64 `json:"all_usd"`
	Calls    int     `json:"calls"`
}

// totals is every project's spend, by slug, in three questions; nil when the ledger cannot
// be read.
func (m *mod) totals(ctx context.Context) map[string]*Totals {
	out := map[string]*Totals{}
	for _, period := range []string{"today", "7d", "all"} {
		s, err := m.mediaSpend(ctx, map[string]any{"since": period})
		if err != nil {
			return nil
		}
		for _, g := range s.ByProject {
			t := out[g.Key]
			if t == nil {
				t = &Totals{}
				out[g.Key] = t
			}
			switch period {
			case "today":
				t.TodayUSD = g.USD
			case "7d":
				t.WeekUSD = g.USD
			case "all":
				t.AllUSD, t.Calls = g.USD, g.Calls
			}
		}
	}
	return out
}

// Spend is one project's spend: the totals and, all time, by provider and by tag.
type Spend struct {
	Totals
	ByProvider []ProviderSpend `json:"by_provider"`
	ByTag      []GroupSpend    `json:"by_tag"`
}

// AssetItem is an asset of a project: made under it (its media calls made it), assigned to
// it by hand, or both.
type AssetItem struct {
	Suite    string `json:"suite"`
	AssetID  string `json:"asset_id"`
	Made     bool   `json:"made"`
	Assigned bool   `json:"assigned"`
	At       string `json:"at"`
}

// projectSpend reads one project's spend and the assets its calls made. ok is false when the
// ledger could not be read.
func (m *mod) projectSpend(ctx context.Context, slug string) (sp Spend, made []AssetItem, ok bool) {
	all, err := m.mediaSpend(ctx, map[string]any{"project": slug, "since": "all"})
	if err != nil {
		return Spend{}, nil, false
	}
	sp.AllUSD, sp.Calls = all.PeriodUSD, all.PeriodCalls
	sp.ByProvider, sp.ByTag = nonNil(all.ByProvider), nonNil(all.ByTag)
	for _, period := range []string{"today", "7d"} {
		s, err := m.mediaSpend(ctx, map[string]any{"project": slug, "since": period})
		if err != nil {
			return Spend{}, nil, false
		}
		if period == "today" {
			sp.TodayUSD = s.PeriodUSD
		} else {
			sp.WeekUSD = s.PeriodUSD
		}
	}
	return sp, madeOf(all), true
}

// madeAssets is what a project's calls made (none when the ledger cannot be read).
func (m *mod) madeAssets(ctx context.Context, slug string) []AssetItem {
	s, err := m.mediaSpend(ctx, map[string]any{"project": slug, "since": "all"})
	if err != nil {
		return nil
	}
	return madeOf(s)
}

func madeOf(s mediaSpend) []AssetItem {
	var out []AssetItem
	for _, a := range s.Assets {
		out = append(out, AssetItem{Suite: a.Suite, AssetID: a.AssetID, Made: true, At: a.CreatedAt})
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// mergeAssets is made and assigned together, each asset once, newest first.
func mergeAssets(made []AssetItem, assigned []Assigned) []AssetItem {
	idx := map[string]int{}
	out := []AssetItem{}
	for _, a := range made {
		k := a.Suite + "/" + a.AssetID
		if _, ok := idx[k]; ok {
			continue
		}
		idx[k] = len(out)
		out = append(out, a)
	}
	for _, a := range assigned {
		k := a.Suite + "/" + a.AssetID
		if i, ok := idx[k]; ok {
			out[i].Assigned = true
			continue
		}
		idx[k] = len(out)
		out = append(out, AssetItem{Suite: a.Suite, AssetID: a.AssetID, Assigned: true, At: a.AddedAt})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}
