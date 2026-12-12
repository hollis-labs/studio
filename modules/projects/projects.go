// Package projects is Studio's Projects module: what work is for. A project (the Glitch /
// Channel 404 project, game dev assets) has a name, a description and tags (the buckets usage
// is tied to: sandbox, homebrew, game-dev, the-city), the assets made under it or assigned to
// it, and links to related things anywhere in the system by reference (Tesseract records,
// Align proposals, notes, other projects). One project is current: the media module records
// every paid call under it (or the project the call names), so spend can be read per project
// and per tag.
//
// The module talks to the others through commands only (the modules do not import each
// other): media.spend for spend and what a project's calls made; its own projects.current,
// projects.get, projects.assign_asset and projects.of_asset for the media module and the
// pages. See README.md.
package projects

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"
)

//go:embed migrations/*.sql
var migrations embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module { return &mod{now: time.Now} }

type mod struct {
	module.Base
	h   module.Host
	st  *store
	now func() time.Time
}

const viewID = "projects"

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "projects", Title: "Projects", Version: "0.1.0",
		About: "Projects and tags: what work is for, its spend, its assets and the related things across the system.",
		Views: []module.View{{
			ID: viewID, Title: "Projects", Icon: "folder-kanban", Width: 1120, Height: 760, Menu: true, Bare: true,
			Render: module.Component("projects/main"),
			Describe: func(ctx context.Context, h module.Host, w module.Window) (module.WindowContext, error) {
				ref := "projects:list" // the page reports studio.project:<slug> while one is open
				if r, _ := w.State["ref"].(string); strings.HasPrefix(r, refKind+":") {
					ref = r
				}
				extra := map[string]any{}
				if cur, err := m.st.current(ctx); err == nil && cur != "" {
					extra["current_project"] = cur
				}
				return module.WindowContext{Kind: "data", Ref: ref, Extra: extra}, nil
			},
		}},
		Commands: m.commands(),
		Tools:    m.tools(),
		Store:    &module.Store{Migrations: migrations, Dir: "migrations"},
		Refs:     m.refs(),
		Around:   m.around,
		Slots: []module.Slot{{
			Name: "projects", About: "projects: what the work is for, with tags (the buckets usage is tied to), spend, assets and related things",
			Views: []string{viewID},
			Tools: []string{"projects_list", "projects_get", "projects_create", "projects_update", "projects_link", "projects_assign_asset", "projects_activate", "media_spend"},
			Where: "the projects store (projects_list, projects_get) and the media ledger (media_spend by project and by tag)",
			Instructions: "Name a project by its slug, and as studio.project:<slug> in text. Tags are lowercase buckets (sandbox, homebrew, game-dev, the-city). " +
				"Link related things to a project with projects_link (Tesseract records, Align proposals, notes, assets) so work can be found from it. " +
				"Switch the current project with projects_activate only when the owner's work has moved to another.",
		}},
	}
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h, m.st = h, &store{db: h.Store()}
	m.routes(h)
	return nil
}

func (m *mod) changed(slug, what string) {
	m.h.Events().Publish("projects.changed", map[string]any{"project": slug, "change": what})
}

// Brief is a project as other modules read it.
type Brief struct {
	Slug string   `json:"slug"`
	Name string   `json:"name"`
	Tags []string `json:"tags"`
	// Kit is the project's media Kit slug ("" for none): the media module's image and voice
	// calls under the project use it.
	Kit string `json:"kit"`
}

func briefOf(p Project) Brief { return Brief{Slug: p.Slug, Name: p.Name, Tags: p.Tags, Kit: p.Kit} }

func str(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return strings.TrimSpace(s)
}

// currentBrief is the current project, or nil.
func (m *mod) currentBrief(ctx context.Context) (*Brief, error) {
	slug, err := m.st.current(ctx)
	if err != nil || slug == "" {
		return nil, err
	}
	p, err := m.st.get(ctx, slug)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b := briefOf(p)
	return &b, nil
}

func (m *mod) commands() []module.Command {
	return []module.Command{
		{
			ID: "projects.open", Title: "Projects: open", Section: "Projects", Keywords: "projects tags spend buckets",
			Run: func(ctx context.Context, h module.Host, args map[string]any) (any, error) {
				opts := module.OpenOptions{}
				if s := str(args, "slug"); s != "" {
					opts.Args = map[string]any{"project": s}
				}
				return h.Desk().Open(ctx, viewID, opts)
			},
		},
		{
			// For the media module: the project a call is recorded under when it names none.
			ID: "projects.current", Title: "Projects: the current project", Section: "Projects", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, _ map[string]any) (any, error) {
				b, err := m.currentBrief(ctx)
				if err != nil || b == nil {
					return map[string]any{}, err
				}
				return b, nil
			},
		},
		{
			// For the media module: the project a call names, with its tags; found false when there is none.
			ID: "projects.get", Title: "Projects: a project", Section: "Projects", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				p, err := m.st.get(ctx, strings.ToLower(str(args, "slug")))
				if errors.Is(err, errNotFound) {
					return map[string]any{"found": false}, nil
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"found": true, "slug": p.Slug, "name": p.Name, "tags": p.Tags, "status": p.Status, "kit": p.Kit}, nil
			},
		},
		{
			ID: "projects.assign_asset", Title: "Projects: assign an asset", Section: "Projects", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				return m.assign(ctx, strings.ToLower(str(args, "project")), str(args, "suite"), str(args, "asset_id"))
			},
		},
		{
			ID: "projects.of_asset", Title: "Projects: the projects of an asset", Section: "Projects", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				ps, err := m.ofAsset(ctx, str(args, "suite"), str(args, "asset_id"))
				return map[string]any{"projects": ps}, err
			},
		},
	}
}

func (m *mod) assign(ctx context.Context, slug, suite, id string) (map[string]any, error) {
	added, err := m.st.assign(ctx, slug, suite, id, m.now())
	if err != nil {
		return nil, err
	}
	if added {
		m.changed(slug, "asset")
	}
	return map[string]any{"project": slug, "suite": suite, "asset_id": id, "added": added}, nil
}

// AssetProject is a project an asset belongs to, and how: made under it, assigned, or both.
type AssetProject struct {
	Brief
	Made     bool `json:"made"`
	Assigned bool `json:"assigned"`
}

// ofAsset is the projects an asset belongs to: assigned here, or made under them (the media
// ledger, when it can be read).
func (m *mod) ofAsset(ctx context.Context, suite, id string) ([]AssetProject, error) {
	if err := validAsset(suite, id); err != nil {
		return nil, err
	}
	assigned, err := m.st.ofAsset(ctx, suite, id)
	if err != nil {
		return nil, err
	}
	how := map[string]*AssetProject{}
	order := []string{}
	add := func(slug string) *AssetProject {
		if a, ok := how[slug]; ok {
			return a
		}
		a := &AssetProject{Brief: Brief{Slug: slug, Name: slug, Tags: []string{}}}
		how[slug] = a
		order = append(order, slug)
		return a
	}
	if s, err := m.mediaSpend(ctx, map[string]any{"asset": suite + "/" + id, "since": "all"}); err == nil {
		for _, g := range s.ByProject {
			if g.Key != "" {
				add(g.Key).Made = true
			}
		}
	}
	for _, a := range assigned {
		add(a.Project).Assigned = true
	}
	out := []AssetProject{}
	for _, slug := range order {
		a := how[slug]
		if p, err := m.st.get(ctx, slug); err == nil {
			a.Brief = briefOf(p)
		}
		out = append(out, *a)
	}
	return out, nil
}

// around is the line the agent carries with every message: the current project.
func (m *mod) around(ctx context.Context, _ module.Host) (string, error) {
	b, err := m.currentBrief(ctx)
	if err != nil {
		return "", err
	}
	if b != nil {
		tags := "no tags"
		if len(b.Tags) > 0 {
			tags = "tags " + strings.Join(b.Tags, ", ")
		}
		kit := ""
		if b.Kit != "" {
			kit = fmt.Sprintf(" Its media Kit is %s: image and voice calls use it (projects_get names its identities, variants and voices).", b.Kit)
		}
		return fmt.Sprintf("Current project: %s (%s:%s; %s). media_* calls are recorded under it and its tags unless you pass project; say it when you generate.%s",
			b.Name, refKind, b.Slug, tags, kit), nil
	}
	ps, err := m.st.list(ctx)
	if err != nil {
		return "", err
	}
	var active []string
	for _, p := range ps {
		if p.Status == statusActive {
			active = append(active, p.Slug)
		}
	}
	if len(active) == 0 {
		return "", nil
	}
	if len(active) > 8 {
		active = append(active[:8], "…")
	}
	return "No current project (active: " + strings.Join(active, ", ") + "). media_* calls are recorded under no project unless you pass one.", nil
}

// Row is a project as the list shows it.
type Row struct {
	Project
	Current    bool    `json:"current"`
	AssetCount int     `json:"asset_count"`
	LinkCount  int     `json:"link_count"`
	Spend      *Totals `json:"spend"` // nil: the ledger could not be read
}

// List is the projects with what the list shows.
type List struct {
	Current  string     `json:"current"`
	Projects []Row      `json:"projects"`
	Tags     []TagCount `json:"tags"`
	// NoProject is the spend of calls made under no project (nil when unread).
	NoProject *Totals `json:"no_project,omitempty"`
	SpendNote string  `json:"spend_note,omitempty"`
}

// listFilter narrows the list.
type listFilter struct {
	status, query, tag string
}

func (m *mod) list(ctx context.Context, f listFilter) (List, error) {
	ps, err := m.st.list(ctx)
	if err != nil {
		return List{}, err
	}
	cur, err := m.st.current(ctx)
	if err != nil {
		return List{}, err
	}
	links, err := m.st.linkCounts(ctx)
	if err != nil {
		return List{}, err
	}
	totals := m.totals(ctx)
	out := List{Current: cur, Projects: []Row{}, Tags: tagCounts(ps)}
	if totals == nil {
		out.SpendNote = "The media ledger could not be read: spend is not shown."
	} else if t, ok := totals[""]; ok {
		out.NoProject = t
	}
	q := strings.ToLower(strings.TrimSpace(f.query))
	tag := normTag(f.tag)
	for _, p := range ps {
		switch f.status {
		case "", statusActive:
			if p.Status != statusActive {
				continue
			}
		case statusArchived:
			if p.Status != statusArchived {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Slug+" "+p.Description+" "+strings.Join(p.Tags, " ")), q) {
			continue
		}
		if tag != "" && !contains(p.Tags, tag) {
			continue
		}
		r := Row{Project: p, Current: p.Slug == cur, LinkCount: links[p.Slug]}
		if totals != nil {
			r.Spend = &Totals{}
			if t, ok := totals[p.Slug]; ok {
				r.Spend = t
			}
		}
		assigned, err := m.st.assigned(ctx, p.Slug)
		if err != nil {
			return List{}, err
		}
		var made []AssetItem
		if totals != nil && r.Spend.Calls > 0 {
			made = m.madeAssets(ctx, p.Slug)
		}
		r.AssetCount = len(mergeAssets(made, assigned))
		out.Projects = append(out.Projects, r)
	}
	return out, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Detail is one project whole: its links, assets and spend.
type Detail struct {
	Project
	Current   bool        `json:"current"`
	Ref       string      `json:"ref"`
	Links     []Link      `json:"links"`
	Assets    []AssetItem `json:"assets"`
	Spend     *Spend      `json:"spend"` // nil: the ledger could not be read
	SpendNote string      `json:"spend_note,omitempty"`
	// KitInfo is the project's Kit as the design suite has it now (nil: no Kit, or it could
	// not be read, and KitNote says why).
	KitInfo *KitInfo `json:"kit_info,omitempty"`
	KitNote string   `json:"kit_note,omitempty"`
}

func (m *mod) detail(ctx context.Context, slug string) (Detail, error) {
	p, err := m.st.get(ctx, slug)
	if err != nil {
		return Detail{}, err
	}
	cur, err := m.st.current(ctx)
	if err != nil {
		return Detail{}, err
	}
	links, err := m.st.links(ctx, slug)
	if err != nil {
		return Detail{}, err
	}
	assigned, err := m.st.assigned(ctx, slug)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Project: p, Current: cur == slug, Ref: refKind + ":" + slug, Links: links}
	sp, made, ok := m.projectSpend(ctx, slug)
	if ok {
		d.Spend = &sp
	} else {
		d.SpendNote = "The media ledger could not be read: spend and the assets made under the project are not shown."
	}
	d.Assets = mergeAssets(made, assigned)
	if p.Kit != "" {
		if k, err := m.kitInfo(ctx, p.Kit); err != nil {
			d.KitNote = fmt.Sprintf("The Kit %s could not be read from the design suite: %v", p.Kit, err)
		} else {
			d.KitInfo = k
		}
	}
	return d, nil
}

// ---- routes ------------------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusUnprocessableEntity
	if errors.Is(err, errNotFound) {
		code = http.StatusNotFound
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be a JSON object: " + err.Error()})
		return false
	}
	return true
}

// owner is who acts through the routes: the owner at the page.
const owner = "owner"

func (m *mod) routes(h module.Host) {
	h.Handle("GET /list", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		l, err := m.list(r.Context(), listFilter{status: q.Get("status"), query: q.Get("q"), tag: q.Get("tag")})
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, l)
	}))
	h.Handle("POST /projects", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name        string   `json:"name"`
			Slug        string   `json:"slug"`
			Description string   `json:"description"`
			Tags        []string `json:"tags"`
		}
		if !decode(w, r, &in) {
			return
		}
		p, err := m.st.create(r.Context(), in.Name, in.Slug, in.Description, in.Tags, m.now())
		if err != nil {
			writeErr(w, err)
			return
		}
		m.changed(p.Slug, "created")
		writeJSON(w, http.StatusCreated, p)
	}))
	h.Handle("GET /project/{slug}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, err := m.detail(r.Context(), r.PathValue("slug"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}))
	h.Handle("POST /project/{slug}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c Patch
		if !decode(w, r, &c) {
			return
		}
		p, err := m.update(r.Context(), r.PathValue("slug"), c)
		if err != nil {
			writeErr(w, err)
			return
		}
		m.changed(p.Slug, "updated")
		writeJSON(w, http.StatusOK, p)
	}))
	h.Handle("GET /kits", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ks, err := m.kits(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the design suite's Kits could not be listed: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"kits": ks})
	}))
	h.Handle("GET /current", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := m.currentBrief(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"current": b})
	}))
	h.Handle("POST /current", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Slug string `json:"slug"`
		}
		if !decode(w, r, &in) {
			return
		}
		if _, err := m.activate(r.Context(), in.Slug); err != nil {
			writeErr(w, err)
			return
		}
		b, _ := m.currentBrief(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"current": b})
	}))
	h.Handle("POST /project/{slug}/links", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Ref   string `json:"ref"`
			Label string `json:"label"`
		}
		if !decode(w, r, &in) {
			return
		}
		l, err := m.st.link(r.Context(), r.PathValue("slug"), in.Ref, in.Label, owner, m.now())
		if err != nil {
			writeErr(w, err)
			return
		}
		m.changed(r.PathValue("slug"), "link")
		writeJSON(w, http.StatusOK, l)
	}))
	h.Handle("DELETE /project/{slug}/links", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := m.st.unlink(r.Context(), r.PathValue("slug"), r.URL.Query().Get("ref"))
		if err != nil {
			writeErr(w, err)
			return
		}
		if ok {
			m.changed(r.PathValue("slug"), "link")
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": ok})
	}))
	h.Handle("POST /project/{slug}/assets", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Suite   string `json:"suite"`
			AssetID string `json:"asset_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		out, err := m.assign(r.Context(), r.PathValue("slug"), strings.TrimSpace(in.Suite), strings.TrimSpace(in.AssetID))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}))
	h.Handle("DELETE /project/{slug}/assets", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ok, err := m.st.unassign(r.Context(), r.PathValue("slug"), q.Get("suite"), q.Get("asset_id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		if ok {
			m.changed(r.PathValue("slug"), "asset")
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": ok})
	}))
	h.Handle("GET /of_asset/{suite}/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ps, err := m.ofAsset(r.Context(), r.PathValue("suite"), r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": ps})
	}))
}

// activate makes slug the current project ("" or "none": no project).
func (m *mod) activate(ctx context.Context, slug string) (*Brief, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if _, err := m.st.setCurrent(ctx, slug); err != nil {
		return nil, err
	}
	m.changed(slug, "current")
	return m.currentBrief(ctx)
}
