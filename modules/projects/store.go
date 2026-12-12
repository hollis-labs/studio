package projects

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Project is one project.
type Project struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Status      string   `json:"status"` // active | archived
	// Kit is the slug of the project's media Kit in the design suite, "" for none.
	Kit       string `json:"kit"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Link is a related thing, by reference.
type Link struct {
	Ref       string `json:"ref"`
	Label     string `json:"label"`
	AddedBy   string `json:"added_by"` // owner | agent
	CreatedAt string `json:"created_at"`
}

// Assigned is an asset assigned to a project by hand.
type Assigned struct {
	Project string `json:"project"`
	Suite   string `json:"suite"`
	AssetID string `json:"asset_id"`
	AddedAt string `json:"added_at"`
}

const (
	statusActive   = "active"
	statusArchived = "archived"
)

var (
	errNotFound = errors.New("no such project")
	// slugRe is what a project's slug looks like. "none" is kept for "no project".
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	suiteRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	assetRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	reserved = map[string]bool{"none": true, "all": true}
	// kitRe is a media Kit's slug, as the design suite makes them.
	kitRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
)

// tsLayout is how times are kept: UTC, fixed width, so text order is time order.
const tsLayout = "2006-01-02T15:04:05.000Z"

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

// slugify makes a slug or a tag: lower case letters and digits, any run of anything else one
// dash, at most n characters. The media module makes its tags the same way.
func slugify(s string, n int) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				if b.Len()+1 >= n {
					break
				}
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			if b.Len() >= n {
				break
			}
			continue
		}
		dash = true
	}
	return b.String()
}

func normTag(s string) string { return slugify(s, 40) }

// maxTags bounds a project's tags.
const maxTags = 20

// normTags makes each a tag, keeps it once, in order.
func normTags(in []string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, s := range in {
		t := normTag(s)
		if t == "" || seen[t] || len(out) >= maxTags {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// validSlug reports whether s can name a project.
func validSlug(s string) bool { return slugRe.MatchString(s) && !reserved[s] }

type store struct{ db *sql.DB }

const cols = `slug, name, description, tags, status, kit, created_at, updated_at`

func scan(r interface{ Scan(...any) error }) (Project, error) {
	var p Project
	var tags string
	if err := r.Scan(&p.Slug, &p.Name, &p.Description, &tags, &p.Status, &p.Kit, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(tags), &p.Tags)
	if p.Tags == nil {
		p.Tags = []string{}
	}
	return p, nil
}

func (s *store) get(ctx context.Context, slug string) (Project, error) {
	p, err := scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM projects WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: %q", errNotFound, slug)
	}
	return p, err
}

// list is every project: the active ones first, then by name.
func (s *store) list(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM projects ORDER BY status = 'archived', lower(name), slug`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Project{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// create adds a project. With no slug, one is made from the name (with -2, -3 … when taken);
// a slug given that is taken is an error.
func (s *store) create(ctx context.Context, name, slug, description string, tags []string, now time.Time) (Project, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return Project{}, errors.New("a project needs a name")
	}
	if len([]rune(name)) > 120 {
		return Project{}, errors.New("the name is at most 120 characters")
	}
	if len(description) > 4000 {
		return Project{}, errors.New("the description is at most 4000 characters")
	}
	given := strings.TrimSpace(slug) != ""
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !given {
		slug = slugify(name, 48)
		if slug == "" || reserved[slug] {
			slug = "project"
		}
	}
	if !validSlug(slug) {
		return Project{}, fmt.Errorf("a slug is lower case letters, digits and dashes (not none or all), not %q", slug)
	}
	p := Project{Name: name, Description: strings.TrimSpace(description), Tags: normTags(tags), Status: statusActive, CreatedAt: ts(now), UpdatedAt: ts(now)}
	tj, _ := json.Marshal(p.Tags)
	for i := 1; ; i++ {
		p.Slug = slug
		if i > 1 {
			p.Slug = fmt.Sprintf("%s-%d", slug, i)
		}
		res, err := s.db.ExecContext(ctx, `INSERT INTO projects (`+cols+`) VALUES (?,?,?,?,?,?,?,?) ON CONFLICT (slug) DO NOTHING`,
			p.Slug, p.Name, p.Description, string(tj), p.Status, p.Kit, p.CreatedAt, p.UpdatedAt)
		if err != nil {
			return Project{}, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return p, nil
		}
		if given {
			return Project{}, fmt.Errorf("there is already a project %q", slug)
		}
		if i > 100 {
			return Project{}, errors.New("no free slug for that name")
		}
	}
}

// Patch is a change to a project; nil fields are left alone.
type Patch struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Tags        *[]string `json:"tags"`
	AddTags     []string  `json:"add_tags"`
	RemoveTags  []string  `json:"remove_tags"`
	Status      *string   `json:"status"`
	// Kit sets the project's media Kit by slug ("" or "none" clears it). The module checks it
	// against the design suite's Kits before the store sees it.
	Kit *string `json:"kit"`
}

func (s *store) update(ctx context.Context, slug string, c Patch, now time.Time) (Project, error) {
	p, err := s.get(ctx, slug)
	if err != nil {
		return p, err
	}
	if c.Name != nil {
		n := strings.Join(strings.Fields(*c.Name), " ")
		if n == "" || len([]rune(n)) > 120 {
			return p, errors.New("a name is 1 to 120 characters")
		}
		p.Name = n
	}
	if c.Description != nil {
		if len(*c.Description) > 4000 {
			return p, errors.New("the description is at most 4000 characters")
		}
		p.Description = strings.TrimSpace(*c.Description)
	}
	if c.Tags != nil {
		p.Tags = normTags(*c.Tags)
	}
	if len(c.AddTags) > 0 {
		p.Tags = normTags(append(p.Tags, c.AddTags...))
	}
	if len(c.RemoveTags) > 0 {
		drop := map[string]bool{}
		for _, t := range c.RemoveTags {
			drop[normTag(t)] = true
		}
		kept := []string{}
		for _, t := range p.Tags {
			if !drop[t] {
				kept = append(kept, t)
			}
		}
		p.Tags = kept
	}
	if c.Status != nil {
		if *c.Status != statusActive && *c.Status != statusArchived {
			return p, errors.New("status is active or archived")
		}
		p.Status = *c.Status
	}
	if c.Kit != nil {
		k := strings.ToLower(strings.TrimSpace(*c.Kit))
		if k == "none" {
			k = ""
		}
		if k != "" && !kitRe.MatchString(k) {
			return p, fmt.Errorf("a Kit is named by its slug (lower case letters, digits and dashes), not %q", *c.Kit)
		}
		p.Kit = k
	}
	p.UpdatedAt = ts(now)
	tj, _ := json.Marshal(p.Tags)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET name = ?, description = ?, tags = ?, status = ?, kit = ?, updated_at = ? WHERE slug = ?`,
		p.Name, p.Description, string(tj), p.Status, p.Kit, p.UpdatedAt, p.Slug); err != nil {
		return p, err
	}
	if p.Status == statusArchived {
		// An archived project is not current.
		if _, err := tx.ExecContext(ctx, `DELETE FROM state WHERE key = 'current' AND value = ?`, p.Slug); err != nil {
			return p, err
		}
	}
	return p, tx.Commit()
}

// current is the current project's slug, "" for none.
func (s *store) current(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM state WHERE key = 'current'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// setCurrent makes slug the current project ("" for none). An archived project cannot be.
func (s *store) setCurrent(ctx context.Context, slug string) (Project, error) {
	if slug == "" || slug == "none" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM state WHERE key = 'current'`)
		return Project{}, err
	}
	p, err := s.get(ctx, slug)
	if err != nil {
		return p, err
	}
	if p.Status != statusActive {
		return p, fmt.Errorf("%q is archived; make it active first", slug)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO state (key, value) VALUES ('current', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, slug)
	return p, err
}

func (s *store) links(ctx context.Context, slug string) ([]Link, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT ref, label, added_by, created_at FROM links WHERE project = ? ORDER BY created_at, rowid`, slug)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Link{}
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.Ref, &l.Label, &l.AddedBy, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// cleanRef checks a reference as written: one line, at most 500 characters.
func cleanRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("a link needs a ref (tesseract:01…, registry:project:x, align:ap_…, a path, studio.project:other, design/ast_…)")
	}
	if len(ref) > 500 || strings.ContainsAny(ref, "\n\r") {
		return "", errors.New("a ref is one line of at most 500 characters")
	}
	return ref, nil
}

// link adds a reference to a project, or changes its label when it is there already.
func (s *store) link(ctx context.Context, slug, ref, label, by string, now time.Time) (Link, error) {
	if _, err := s.get(ctx, slug); err != nil {
		return Link{}, err
	}
	ref, err := cleanRef(ref)
	if err != nil {
		return Link{}, err
	}
	if ref == "studio.project:"+slug {
		return Link{}, errors.New("a project is not related to itself")
	}
	label = strings.Join(strings.Fields(label), " ")
	if len([]rune(label)) > 200 {
		return Link{}, errors.New("a label is at most 200 characters")
	}
	l := Link{Ref: ref, Label: label, AddedBy: by, CreatedAt: ts(now)}
	_, err = s.db.ExecContext(ctx, `INSERT INTO links (project, ref, label, added_by, created_at) VALUES (?,?,?,?,?)
		ON CONFLICT (project, ref) DO UPDATE SET label = excluded.label`, slug, l.Ref, l.Label, l.AddedBy, l.CreatedAt)
	if err != nil {
		return l, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT label, added_by, created_at FROM links WHERE project = ? AND ref = ?`, slug, ref).Scan(&l.Label, &l.AddedBy, &l.CreatedAt)
	return l, err
}

func (s *store) unlink(ctx context.Context, slug, ref string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM links WHERE project = ? AND ref = ?`, slug, strings.TrimSpace(ref))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func validAsset(suite, id string) error {
	if !suiteRe.MatchString(suite) {
		return fmt.Errorf("suite is the suite's name (design, audio, video), not %q", suite)
	}
	if !assetRe.MatchString(id) {
		return fmt.Errorf("%q is not an asset id", id)
	}
	return nil
}

// assign assigns an asset to a project; added is false when it was already.
func (s *store) assign(ctx context.Context, slug, suite, id string, now time.Time) (bool, error) {
	if _, err := s.get(ctx, slug); err != nil {
		return false, err
	}
	if err := validAsset(suite, id); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO project_assets (project, suite, asset_id, added_at) VALUES (?,?,?,?) ON CONFLICT DO NOTHING`,
		slug, suite, id, ts(now))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *store) unassign(ctx context.Context, slug, suite, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM project_assets WHERE project = ? AND suite = ? AND asset_id = ?`, slug, suite, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *store) assigned(ctx context.Context, slug string) ([]Assigned, error) {
	return s.assignedWhere(ctx, `project = ? ORDER BY added_at DESC, rowid DESC`, slug)
}

func (s *store) ofAsset(ctx context.Context, suite, id string) ([]Assigned, error) {
	return s.assignedWhere(ctx, `suite = ? AND asset_id = ? ORDER BY added_at`, suite, id)
}

func (s *store) assignedWhere(ctx context.Context, where string, args ...any) ([]Assigned, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project, suite, asset_id, added_at FROM project_assets WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Assigned{}
	for rows.Next() {
		var a Assigned
		if err := rows.Scan(&a.Project, &a.Suite, &a.AssetID, &a.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// linkCounts is how many links each project has.
func (s *store) linkCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project, COUNT(*) FROM links GROUP BY project`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		out[p] = n
	}
	return out, rows.Err()
}

// TagCount is a tag and how many projects carry it.
type TagCount struct {
	Tag      string `json:"tag"`
	Projects int    `json:"projects"`
}

// tagCounts are the tags the projects carry, most used first.
func tagCounts(ps []Project) []TagCount {
	n := map[string]int{}
	for _, p := range ps {
		for _, t := range p.Tags {
			n[t]++
		}
	}
	out := make([]TagCount, 0, len(n))
	for t, c := range n {
		out = append(out, TagCount{Tag: t, Projects: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Projects != out[j].Projects {
			return out[i].Projects > out[j].Projects
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}
