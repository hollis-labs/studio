package assets

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Asset is one row of the index: what the suite's listing says of it, and, once read, the
// rest of its manifest.
type Asset struct {
	Suite     string   `json:"suite"`
	ID        string   `json:"id"`
	CreatedAt string   `json:"created_at"`
	Kind      string   `json:"kind"`
	Format    string   `json:"format"`
	Width     *int64   `json:"width,omitempty"`
	Height    *int64   `json:"height,omitempty"`
	DurationS *float64 `json:"duration_s,omitempty"`
	Provider  string   `json:"provider"`
	Model     string   `json:"model"`
	Tool      string   `json:"tool"`
	Prompt    string   `json:"prompt"`
	File      string   `json:"file"`
	Parents   []string `json:"parents"`

	// From the full manifest (ManifestRead says it has been read).
	CostUSD *float64 `json:"cost_usd"`
	// CostNote is the suite's note on the figure; CostIsEstimate reads it: a table price or
	// an estimate, rather than a billed or computed cost.
	CostNote       string          `json:"cost_note"`
	CostIsEstimate bool            `json:"cost_is_estimate"`
	Params         json.RawMessage `json:"params"`
	JobID          string          `json:"job_id"`
	SHA256         string          `json:"sha256"`
	Bytes          *int64          `json:"bytes,omitempty"`
	MIME           string          `json:"mime"`
	LicenseNote    string          `json:"license_note"`
	AIGenerated    *bool           `json:"ai_generated,omitempty"`
	ManifestRead   bool            `json:"manifest_read"`

	SyncedAt string `json:"synced_at"`
	// Missing: the suite no longer lists it. The row is kept so lineage still names it.
	Missing bool `json:"missing"`

	listHash string
}

// isEstimateNote says whether a suite's cost note marks its figure as an estimate or a table
// price (the media module reads the notes the same way).
func isEstimateNote(note string) bool {
	n := strings.ToLower(note)
	return strings.Contains(n, "estimate") || strings.Contains(n, "table") || strings.Contains(n, "unknown")
}

// tsLayout is how the suites write times, and so how this index keeps them.
const tsLayout = "2006-01-02T15:04:05Z"

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

// listItem is one entry of <suite>_assets_list. The design suite gives width and height,
// the audio suite duration_s and tool.
type listItem struct {
	AssetID   string   `json:"asset_id"`
	CreatedAt string   `json:"created_at"`
	Kind      string   `json:"kind"`
	Format    string   `json:"format"`
	Width     *float64 `json:"width"`
	Height    *float64 `json:"height"`
	DurationS *float64 `json:"duration_s"`
	Provider  string   `json:"provider"`
	Model     string   `json:"model"`
	Tool      string   `json:"tool"`
	Prompt    string   `json:"prompt"`
	File      string   `json:"file"`
	Parents   []string `json:"parents"`
}

// manifest is what <suite>_assets_get returns: the list fields and the rest.
type manifest struct {
	listItem
	CostUSD     *float64        `json:"cost_usd"`
	CostNote    string          `json:"cost_note"`
	Params      json.RawMessage `json:"params"`
	JobID       string          `json:"job_id"`
	SHA256      string          `json:"sha256"`
	Bytes       *float64        `json:"bytes"`
	MIME        string          `json:"mime"`
	LicenseNote string          `json:"license_note"`
	AIGenerated *bool           `json:"ai_generated"`
}

// hashOf is the hash of one listing entry as the suite gave it (its keys sorted), so any
// change to a list field reads the manifest again.
func hashOf(raw map[string]any) string {
	b, _ := json.Marshal(raw) // map keys marshal sorted
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:12])
}

func toInt(f *float64) any {
	if f == nil {
		return nil
	}
	return int64(*f)
}

func toFloat(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func jsonList(s []string) string {
	if s == nil {
		s = []string{}
	}
	b, _ := json.Marshal(s)
	return string(b)
}

type store struct{ db *sql.DB }

const cols = `suite, asset_id, created_at, kind, format, width, height, duration_s, provider, model, tool, prompt, file, parents,
	list_hash, manifest_ok, cost_usd, cost_note, params, job_id, sha256, bytes, mime, license_note, ai_generated, synced_at, missing`

func scanAsset(r interface{ Scan(...any) error }) (Asset, error) {
	var a Asset
	var w, h, b sql.NullInt64
	var dur, cost sql.NullFloat64
	var ai sql.NullBool
	var parents, params string
	if err := r.Scan(&a.Suite, &a.ID, &a.CreatedAt, &a.Kind, &a.Format, &w, &h, &dur, &a.Provider, &a.Model, &a.Tool, &a.Prompt,
		&a.File, &parents, &a.listHash, &a.ManifestRead, &cost, &a.CostNote, &params, &a.JobID, &a.SHA256, &b, &a.MIME,
		&a.LicenseNote, &ai, &a.SyncedAt, &a.Missing); err != nil {
		return a, err
	}
	if w.Valid {
		a.Width = &w.Int64
	}
	if h.Valid {
		a.Height = &h.Int64
	}
	if b.Valid {
		a.Bytes = &b.Int64
	}
	if dur.Valid {
		a.DurationS = &dur.Float64
	}
	if cost.Valid {
		a.CostUSD = &cost.Float64
	}
	if ai.Valid {
		a.AIGenerated = &ai.Bool
	}
	_ = json.Unmarshal([]byte(parents), &a.Parents)
	if a.Parents == nil {
		a.Parents = []string{}
	}
	if params == "" || !json.Valid([]byte(params)) {
		params = "{}"
	}
	a.Params = json.RawMessage(params)
	a.CostIsEstimate = a.CostUSD != nil && isEstimateNote(a.CostNote)
	return a, nil
}

// known is what the index holds of a suite: each asset's list hash, whether its manifest
// has been read, and whether it is marked missing.
type knownRow struct {
	hash       string
	manifestOK bool
	missing    bool
}

func (s *store) known(ctx context.Context, suite string) (map[string]knownRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT asset_id, list_hash, manifest_ok, missing FROM assets WHERE suite = ?`, suite)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]knownRow{}
	for rows.Next() {
		var id string
		var k knownRow
		if err := rows.Scan(&id, &k.hash, &k.manifestOK, &k.missing); err != nil {
			return nil, err
		}
		out[id] = k
	}
	return out, rows.Err()
}

// listed records a new or changed listing entry. The manifest fields are left as they were
// and manifest_ok is cleared, so the manifest is read again.
func (s *store) listed(ctx context.Context, suite string, it listItem, hash string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO assets (suite, asset_id, created_at, kind, format, width, height, duration_s, provider, model,
		tool, prompt, file, parents, list_hash, manifest_ok, synced_at, missing) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,0)
		ON CONFLICT (suite, asset_id) DO UPDATE SET created_at = excluded.created_at, kind = excluded.kind, format = excluded.format,
		width = excluded.width, height = excluded.height, duration_s = excluded.duration_s, provider = excluded.provider,
		model = excluded.model, tool = CASE WHEN excluded.tool = '' THEN assets.tool ELSE excluded.tool END, prompt = excluded.prompt,
		file = excluded.file, parents = excluded.parents, list_hash = excluded.list_hash, manifest_ok = 0,
		synced_at = excluded.synced_at, missing = 0`,
		suite, it.AssetID, it.CreatedAt, it.Kind, it.Format, toInt(it.Width), toInt(it.Height), toFloat(it.DurationS), it.Provider,
		it.Model, it.Tool, it.Prompt, it.File, jsonList(it.Parents), hash, ts(now))
	return err
}

// read records an asset's full manifest. The manifest is the suite's whole record, so it
// also replaces the list fields.
func (s *store) read(ctx context.Context, suite, id string, mf manifest, now time.Time) error {
	params := "{}"
	if len(mf.Params) > 0 && json.Valid(mf.Params) && string(mf.Params) != "null" {
		params = string(mf.Params)
	}
	var ai any
	if mf.AIGenerated != nil {
		ai = *mf.AIGenerated
	}
	_, err := s.db.ExecContext(ctx, `UPDATE assets SET created_at = COALESCE(NULLIF(?, ''), created_at), kind = COALESCE(NULLIF(?, ''), kind),
		format = COALESCE(NULLIF(?, ''), format), width = COALESCE(?, width), height = COALESCE(?, height), duration_s = COALESCE(?, duration_s),
		provider = ?, model = ?, tool = ?, prompt = ?, file = COALESCE(NULLIF(?, ''), file), parents = ?,
		cost_usd = ?, cost_note = ?, params = ?, job_id = ?, sha256 = ?, bytes = ?, mime = ?, license_note = ?, ai_generated = ?,
		manifest_ok = 1, synced_at = ? WHERE suite = ? AND asset_id = ?`,
		mf.CreatedAt, mf.Kind, mf.Format, toInt(mf.Width), toInt(mf.Height), toFloat(mf.DurationS),
		mf.Provider, mf.Model, mf.Tool, mf.Prompt, mf.File, jsonList(mf.Parents),
		toFloat(mf.CostUSD), mf.CostNote, params, mf.JobID, mf.SHA256, toInt(mf.Bytes), mf.MIME, mf.LicenseNote, ai,
		ts(now), suite, id)
	return err
}

// seen marks unchanged entries as listed now (and back, if they were missing). It returns
// how many came back.
func (s *store) seen(ctx context.Context, suite string, ids []string, now time.Time) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	b, _ := json.Marshal(ids)
	var back int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE suite = ? AND missing = 1 AND asset_id IN (SELECT value FROM json_each(?))`,
		suite, string(b)).Scan(&back); err != nil {
		return 0, err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE assets SET synced_at = ?, missing = 0 WHERE suite = ? AND asset_id IN (SELECT value FROM json_each(?))`,
		ts(now), suite, string(b))
	return back, err
}

// gone marks missing every asset of the suite that the listing (present) no longer has, and
// returns how many it marked.
func (s *store) gone(ctx context.Context, suite string, present []string) (int, error) {
	b, _ := json.Marshal(nonNil(present))
	res, err := s.db.ExecContext(ctx, `UPDATE assets SET missing = 1 WHERE suite = ? AND missing = 0 AND asset_id NOT IN (SELECT value FROM json_each(?))`,
		suite, string(b))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

var errNotFound = errors.New("assets: no such asset in the index")

// get returns an asset by id, in the named suite or, with suite "", in either.
func (s *store) get(ctx context.Context, suite, id string) (Asset, error) {
	q := `SELECT ` + cols + ` FROM assets WHERE asset_id = ?`
	args := []any{id}
	if suite != "" {
		q += ` AND suite = ?`
		args = append(args, suite)
	}
	a, err := scanAsset(s.db.QueryRowContext(ctx, q+` ORDER BY missing, suite LIMIT 1`, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return a, errNotFound
	}
	return a, err
}

// children are the indexed assets that name id among their parents.
func (s *store) children(ctx context.Context, id string) ([]Asset, error) {
	return s.query(ctx, `SELECT `+cols+` FROM assets WHERE EXISTS (SELECT 1 FROM json_each(assets.parents) p WHERE p.value = ?)
		ORDER BY created_at DESC, asset_id`, id)
}

func (s *store) query(ctx context.Context, q string, args ...any) ([]Asset, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Filter narrows a search of the index.
type Filter struct {
	// Query matches every one of its words (case-insensitively) somewhere in the prompt,
	// provider, model, tool or id.
	Query    string
	Suite    string
	Kind     string
	Provider string
	// Since is the earliest created_at, as the suites write it ("2026-11-30T00:00:00Z").
	Since string
	// Sort is newest (the default), oldest or cost (the dearest first).
	Sort    string
	Limit   int
	Offset  int
	Missing bool // include assets the suites no longer list
	// IDs, when set, keeps only these assets ("<suite>/<id>"): a project's assets, which the
	// page reads from the projects module. Empty IDs with HasIDs set matches nothing.
	IDs    []string
	HasIDs bool
}

func likeTerm(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// search returns a page of the assets that pass f, and how many pass in all.
func (s *store) search(ctx context.Context, f Filter) ([]Asset, int, error) {
	where := []string{"1=1"}
	var args []any
	if !f.Missing {
		where = append(where, "missing = 0")
	}
	for _, w := range strings.Fields(f.Query) {
		where = append(where, `(prompt LIKE ? ESCAPE '\' OR provider LIKE ? ESCAPE '\' OR model LIKE ? ESCAPE '\' OR tool LIKE ? ESCAPE '\' OR asset_id LIKE ? ESCAPE '\')`)
		t := likeTerm(w)
		args = append(args, t, t, t, t, t)
	}
	for _, c := range []struct{ col, v string }{{"suite", f.Suite}, {"kind", f.Kind}, {"provider", f.Provider}} {
		if c.v != "" {
			where = append(where, c.col+" = ?")
			args = append(args, c.v)
		}
	}
	if f.Since != "" {
		where = append(where, "created_at >= ?")
		args = append(args, f.Since)
	}
	if f.HasIDs {
		b, _ := json.Marshal(f.IDs)
		where = append(where, "(suite || '/' || asset_id) IN (SELECT value FROM json_each(?))")
		args = append(args, string(b))
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "created_at DESC, asset_id"
	switch f.Sort {
	case "oldest":
		order = "created_at ASC, asset_id"
	case "cost":
		order = "cost_usd IS NULL, cost_usd DESC, created_at DESC, asset_id"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	out, err := s.query(ctx, `SELECT `+cols+` FROM assets WHERE `+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, limit, max(0, f.Offset))...)
	return out, total, err
}

// Facet is one value a filter can take, with how many assets have it.
type Facet struct {
	Suite string `json:"suite,omitempty"`
	Value string `json:"value"`
	Count int    `json:"count"`
}

// facets are the providers and kinds the index holds (present assets only).
func (s *store) facets(ctx context.Context) (providers, kinds []Facet, err error) {
	read := func(col string) ([]Facet, error) {
		rows, err := s.db.QueryContext(ctx, `SELECT suite, `+col+`, COUNT(*) FROM assets WHERE missing = 0 GROUP BY suite, `+col+` ORDER BY suite, 3 DESC, 2`)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		out := []Facet{}
		for rows.Next() {
			var f Facet
			if err := rows.Scan(&f.Suite, &f.Value, &f.Count); err != nil {
				return nil, err
			}
			out = append(out, f)
		}
		return out, rows.Err()
	}
	if providers, err = read("provider"); err != nil {
		return nil, nil, err
	}
	kinds, err = read("kind")
	return providers, kinds, err
}

// counts are a suite's indexed assets: present, missing, and present without their manifest.
func (s *store) counts(ctx context.Context, suite string) (present, missing, unread int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(missing = 0), 0), COALESCE(SUM(missing = 1), 0), COALESCE(SUM(missing = 0 AND manifest_ok = 0), 0)
		FROM assets WHERE suite = ?`, suite).Scan(&present, &missing, &unread)
	return
}
