package projects

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hollis-labs/surface/module"
)

// refKind is the reference kind of a project: studio.project:<slug>. The page draws it as a
// chip where a view puts one (CiteRef); finding it inline in free text needs a detector in
// Surface's page (web/src/cite/core), which this module cannot add.
const refKind = "studio.project"

func money(v float64) string {
	if v > 0 && v < 0.01 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

func (m *mod) refs() []module.RefKind {
	return []module.RefKind{{
		Kind: refKind, Label: "Project", ID: slugRe,
		Resolve: func(ctx context.Context, _ module.Host, ids []string) (map[string]module.RefEntity, error) {
			out := map[string]module.RefEntity{}
			cur, err := m.st.current(ctx)
			if err != nil {
				return nil, err
			}
			// One read of the ledger for the batch: all-time spend by project.
			var spend map[string]GroupSpend
			if s, err := m.mediaSpend(ctx, map[string]any{"since": "all"}); err == nil {
				spend = map[string]GroupSpend{}
				for _, g := range s.ByProject {
					spend[g.Key] = g
				}
			}
			for _, id := range ids {
				p, err := m.st.get(ctx, id)
				if errors.Is(err, errNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				e := entity(p, p.Slug == cur)
				if spend != nil {
					e.Fields = append(e.Fields, module.RefField{Label: "Spend, all time", Value: money(spend[p.Slug].USD)})
				}
				out[id] = e
			}
			return out, nil
		},
		Record: func(ctx context.Context, _ module.Host, id string) (module.RefEntity, error) {
			d, err := m.detail(ctx, id)
			if errors.Is(err, errNotFound) {
				return module.RefEntity{}, module.ErrRefNotFound
			}
			if err != nil {
				return module.RefEntity{}, err
			}
			e := entity(d.Project, d.Current)
			if d.Spend != nil {
				e.Fields = append(e.Fields, module.RefField{Label: "Spend", Value: fmt.Sprintf("today %s · 7 days %s · all time %s",
					money(d.Spend.TodayUSD), money(d.Spend.WeekUSD), money(d.Spend.AllUSD))})
			}
			e.Fields = append(e.Fields, module.RefField{Label: "Assets", Value: fmt.Sprint(len(d.Assets))})
			e.Body = body(d)
			return e, nil
		},
	}}
}

func entity(p Project, current bool) module.RefEntity {
	st := &module.RefStatus{Label: p.Status, Tone: module.StatusTone(p.Status)}
	if current {
		st = &module.RefStatus{Label: "current", Tone: "info"}
	}
	e := module.RefEntity{
		Title: p.Name, Subtitle: "Project · " + p.Slug, Description: clip(p.Description, 280),
		Status: st, UpdatedAt: p.UpdatedAt, ChipLabel: "Project: " + p.Name,
		Open:   &module.RefOpen{Command: "projects.open", Args: map[string]any{"slug": p.Slug}},
		Fields: []module.RefField{{Label: "Ref", Value: refKind + ":" + p.Slug, Mono: true}},
	}
	if len(p.Tags) > 0 {
		e.Fields = append(e.Fields, module.RefField{Label: "Tags", Value: strings.Join(p.Tags, ", ")})
	}
	if p.Kit != "" {
		e.Fields = append(e.Fields, module.RefField{Label: "Kit", Value: p.Kit, Mono: true})
	}
	return e
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// body is the record as Markdown: the description, the tags, spend, the related things and
// the assets.
func body(d Detail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", d.Name)
	if d.Description != "" {
		b.WriteString(d.Description + "\n\n")
	}
	if len(d.Tags) > 0 {
		fmt.Fprintf(&b, "**Tags:** %s\n\n", strings.Join(d.Tags, ", "))
	}
	if d.KitInfo != nil {
		fmt.Fprintf(&b, "**Kit:** %s (%s)\n\n", d.KitInfo.Ref, d.KitInfo.Title)
	} else if d.Kit != "" {
		fmt.Fprintf(&b, "**Kit:** %s\n\n", d.Kit)
	}
	if d.Spend != nil {
		fmt.Fprintf(&b, "**Spend:** today %s, 7 days %s, all time %s (%d calls)\n\n", money(d.Spend.TodayUSD), money(d.Spend.WeekUSD), money(d.Spend.AllUSD), d.Spend.Calls)
	}
	if len(d.Links) > 0 {
		b.WriteString("## Related\n\n")
		for _, l := range d.Links {
			if l.Label != "" {
				fmt.Fprintf(&b, "- %s: %s\n", l.Label, l.Ref)
			} else {
				fmt.Fprintf(&b, "- %s\n", l.Ref)
			}
		}
		b.WriteString("\n")
	}
	if len(d.Assets) > 0 {
		fmt.Fprintf(&b, "## Assets (%d)\n\n", len(d.Assets))
		for i, a := range d.Assets {
			if i == 30 {
				fmt.Fprintf(&b, "- … and %d more\n", len(d.Assets)-30)
				break
			}
			how := "assigned"
			if a.Made {
				how = "made under it"
			}
			fmt.Fprintf(&b, "- %s/%s (%s)\n", a.Suite, a.AssetID, how)
		}
	}
	return strings.TrimSpace(b.String())
}
