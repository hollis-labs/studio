package media

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// The ledger's statuses. approved_auto and approved_by_owner are in flight: the call was let
// through and its estimate counts against the day until the row is done or failed.
const (
	StatusAuto    = "approved_auto"
	StatusByOwner = "approved_by_owner"
	StatusDenied  = "denied"
	StatusDone    = "done"
	StatusFailed  = "failed"
	// StatusUnknown: the request broke before the suite answered, so whether it ran (and
	// charged) is unknown. It counts at its estimate, so an unknown never undercounts the day.
	StatusUnknown = "unknown"
)

// tsLayout is how times are kept: UTC, fixed width, so text order is time order.
const tsLayout = "2006-01-02T15:04:05.000Z"

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

// Call is one row of the ledger.
type Call struct {
	ID          string   `json:"id"`
	CreatedAt   string   `json:"created_at"`
	Day         string   `json:"day"`
	Suite       string   `json:"suite"`
	Tool        string   `json:"tool"`
	Provider    string   `json:"provider"`
	Model       string   `json:"model"`
	Summary     string   `json:"summary"`
	EstimateUSD float64  `json:"estimate_usd"`
	ActualUSD   *float64 `json:"actual_usd"`
	CostNote    string   `json:"cost_note"`
	Status      string   `json:"status"`
	AssetIDs    []string `json:"asset_ids"`
	CardID      string   `json:"card_id,omitempty"`
	JobID       string   `json:"job_id,omitempty"`
	Error       string   `json:"error,omitempty"`
	// Project is the slug of the project the call was made under ("" for none); Tags are the
	// project's tags and the call's own, as they were at the time of the call.
	Project string   `json:"project"`
	Tags    []string `json:"tags"`
	// Kit is the media Kit ref the call was pinned to (slug@n), "" for none.
	Kit string `json:"kit,omitempty"`
	// CostIsEstimate: the cost this row counts is an estimate (no actual, or the suite's own
	// figure is a table price).
	CostIsEstimate bool `json:"cost_is_estimate"`
}

type store struct{ db *sql.DB }

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "mc_" + hex.EncodeToString(b[:])
}

const cols = `id, created_at, day, suite, tool, provider, model, summary, estimate_usd, actual_usd, cost_note, status, asset_ids, card_id, job_id, error, project, tags, kit`

func scan(r interface{ Scan(...any) error }) (Call, error) {
	var c Call
	var actual sql.NullFloat64
	var assets, tags string
	if err := r.Scan(&c.ID, &c.CreatedAt, &c.Day, &c.Suite, &c.Tool, &c.Provider, &c.Model, &c.Summary, &c.EstimateUSD,
		&actual, &c.CostNote, &c.Status, &assets, &c.CardID, &c.JobID, &c.Error, &c.Project, &tags, &c.Kit); err != nil {
		return c, err
	}
	if actual.Valid {
		v := actual.Float64
		c.ActualUSD = &v
	}
	_ = json.Unmarshal([]byte(assets), &c.AssetIDs)
	if c.AssetIDs == nil {
		c.AssetIDs = []string{}
	}
	_ = json.Unmarshal([]byte(tags), &c.Tags)
	if c.Tags == nil {
		c.Tags = []string{}
	}
	c.CostIsEstimate = c.ActualUSD == nil || isEstimateNote(c.CostNote)
	return c, nil
}

func (s *store) insert(ctx context.Context, c Call, now time.Time) (Call, error) {
	if c.ID == "" {
		c.ID = newID()
	}
	c.CreatedAt = ts(now)
	if c.AssetIDs == nil {
		c.AssetIDs = []string{}
	}
	if c.Tags == nil {
		c.Tags = []string{}
	}
	assets, _ := json.Marshal(c.AssetIDs)
	tags, _ := json.Marshal(c.Tags)
	_, err := s.db.ExecContext(ctx, `INSERT INTO calls (`+cols+`, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.CreatedAt, c.Day, c.Suite, c.Tool, c.Provider, c.Model, c.Summary, c.EstimateUSD, nullable(c.ActualUSD),
		c.CostNote, c.Status, string(assets), c.CardID, c.JobID, c.Error, c.Project, string(tags), c.Kit, c.CreatedAt)
	c.CostIsEstimate = c.ActualUSD == nil || isEstimateNote(c.CostNote)
	return c, err
}

func nullable(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func (s *store) get(ctx context.Context, id string) (Call, error) {
	return scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM calls WHERE id = ?`, id))
}

// errSettled: the row is no longer in flight (another path settled it first).
var errSettled = errors.New("media: the call is already settled")

// inFlight is the SQL condition for a row the ledger still waits on.
const inFlight = `status IN ('approved_auto', 'approved_by_owner')`

// submitted records what the suite said on accepting the call: its job and its own estimate.
func (s *store) submitted(ctx context.Context, id, jobID string, estimate float64, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE calls SET job_id = ?, estimate_usd = MAX(estimate_usd, ?), updated_at = ? WHERE id = ? AND `+inFlight,
		jobID, estimate, ts(now), id)
	return err
}

// finish settles an in-flight row as done or failed. Only an in-flight row is changed, so a
// row is settled once whichever path (the call, the background check) gets there first.
func (s *store) finish(ctx context.Context, id, status string, f finish, now time.Time) error {
	assets, _ := json.Marshal(nonNil(f.assets))
	q := `UPDATE calls SET status = ?, actual_usd = ?, cost_note = ?, asset_ids = ?, error = ?, updated_at = ?`
	args := []any{status, nullable(f.actual), f.note, string(assets), clip(f.err, 500), ts(now)}
	if f.provider != "" {
		q += `, provider = ?`
		args = append(args, f.provider)
	}
	if f.model != "" {
		q += `, model = ?`
		args = append(args, f.model)
	}
	res, err := s.db.ExecContext(ctx, q+` WHERE id = ? AND `+inFlight, append(args, id)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errSettled
	}
	return nil
}

type finish struct {
	actual          *float64
	note, err       string
	provider, model string
	assets          []string
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// costed is what a row counts at: done rows at their actual cost (else their estimate), the
// rest at their estimate. counted is the rows that count at all: done, unknown and in flight.
const (
	costed  = `CASE WHEN status = 'done' THEN COALESCE(actual_usd, estimate_usd) ELSE estimate_usd END`
	counted = `(status IN ('done', 'unknown') OR ` + inFlight + `)`
)

// spend is what counts against the day that starts at from (inclusive) and ends at to
// (exclusive): done rows at their actual cost (else their estimate), plus the estimate of
// every row still in flight, so calls made side by side cannot all slip under the cap.
func (s *store) spend(ctx context.Context, from, to time.Time) (float64, error) {
	var v float64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(`+costed+`), 0)
		FROM calls WHERE created_at >= ? AND created_at < ? AND `+counted, ts(from), ts(to)).Scan(&v)
	return v, err
}

// noProject, as a project filter, is the calls made under no project. It is not a slug a
// project may take.
const noProject = "none"

// match is which ledger rows a spend question is about. Every field is optional.
type match struct {
	project  string // a slug, or noProject
	tag      string
	asset    string // "<suite>/<asset id>": the calls that made it
	from, to string // created_at bounds (ts), from inclusive, to exclusive
}

// where is the SQL condition for m, with its arguments; "1" when m is empty.
func (m match) where() (string, []any) {
	parts, args := []string{}, []any{}
	if m.from != "" {
		parts, args = append(parts, "created_at >= ?"), append(args, m.from)
	}
	if m.to != "" {
		parts, args = append(parts, "created_at < ?"), append(args, m.to)
	}
	switch m.project {
	case "":
	case noProject:
		parts = append(parts, "project = ''")
	default:
		parts, args = append(parts, "project = ?"), append(args, m.project)
	}
	if m.tag != "" {
		parts, args = append(parts, "EXISTS (SELECT 1 FROM json_each(calls.tags) t WHERE t.value = ?)"), append(args, m.tag)
	}
	if suite, id, ok := strings.Cut(m.asset, "/"); ok {
		parts = append(parts, "suite = ? AND EXISTS (SELECT 1 FROM json_each(calls.asset_ids) a WHERE a.value = ?)")
		args = append(args, suite, id)
	}
	if len(parts) == 0 {
		return "1", args
	}
	return strings.Join(parts, " AND "), args
}

// total is what the matching rows count at, and how many count.
func (s *store) total(ctx context.Context, m match) (float64, int, error) {
	w, args := m.where()
	var v float64
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(`+costed+`), 0), COUNT(*) FROM calls WHERE `+counted+` AND `+w, args...).Scan(&v, &n)
	return v, n, err
}

// ProviderSpend is one provider's share of a period.
type ProviderSpend struct {
	Suite    string  `json:"suite"`
	Provider string  `json:"provider"`
	Calls    int     `json:"calls"`
	USD      float64 `json:"usd"`
}

func (s *store) byProvider(ctx context.Context, m match) ([]ProviderSpend, error) {
	w, args := m.where()
	rows, err := s.db.QueryContext(ctx, `SELECT suite, provider, COUNT(*), COALESCE(SUM(`+costed+`), 0)
		FROM calls WHERE `+counted+` AND `+w+` GROUP BY suite, provider ORDER BY 4 DESC, 1, 2`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ProviderSpend{}
	for rows.Next() {
		var p ProviderSpend
		if err := rows.Scan(&p.Suite, &p.Provider, &p.Calls, &p.USD); err != nil {
			return nil, err
		}
		p.USD = round4(p.USD)
		out = append(out, p)
	}
	return out, rows.Err()
}

// GroupSpend is one project's or one tag's share of a period. Key "" is the calls made under
// no project (by project); untagged calls are not listed by tag.
type GroupSpend struct {
	Key   string  `json:"key"`
	Calls int     `json:"calls"`
	USD   float64 `json:"usd"`
}

// byProject and byTag break the matching rows down. A call with two tags counts under each.
func (s *store) byProject(ctx context.Context, m match) ([]GroupSpend, error) {
	w, args := m.where()
	return s.groups(ctx, `SELECT project, COUNT(*), COALESCE(SUM(`+costed+`), 0) FROM calls
		WHERE `+counted+` AND `+w+` GROUP BY project ORDER BY 3 DESC, 1`, args)
}

func (s *store) byTag(ctx context.Context, m match) ([]GroupSpend, error) {
	w, args := m.where()
	return s.groups(ctx, `SELECT g.value, COUNT(*), COALESCE(SUM(`+costed+`), 0) FROM calls, json_each(calls.tags) g
		WHERE `+counted+` AND `+w+` GROUP BY g.value ORDER BY 3 DESC, 1`, args)
}

func (s *store) groups(ctx context.Context, q string, args []any) ([]GroupSpend, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []GroupSpend{}
	for rows.Next() {
		var g GroupSpend
		if err := rows.Scan(&g.Key, &g.Calls, &g.USD); err != nil {
			return nil, err
		}
		g.USD = round4(g.USD)
		out = append(out, g)
	}
	return out, rows.Err()
}

// LedgerAsset is an asset a finished call made.
type LedgerAsset struct {
	Suite     string `json:"suite"`
	AssetID   string `json:"asset_id"`
	CallID    string `json:"call_id"`
	Project   string `json:"project"`
	CreatedAt string `json:"created_at"`
}

// assets lists what the matching finished calls made, newest first, at most limit.
func (s *store) assets(ctx context.Context, m match, limit int) ([]LedgerAsset, error) {
	w, args := m.where()
	rows, err := s.db.QueryContext(ctx, `SELECT c.suite, a.value, c.id, c.project, c.created_at FROM calls c, json_each(c.asset_ids) a
		WHERE c.status = 'done' AND c.id IN (SELECT id FROM calls WHERE `+w+`) ORDER BY c.created_at DESC, c.rowid DESC, a.key LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []LedgerAsset{}
	for rows.Next() {
		var a LedgerAsset
		if err := rows.Scan(&a.Suite, &a.AssetID, &a.CallID, &a.Project, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// recent lists the latest matching rows, whatever their status.
func (s *store) recent(ctx context.Context, limit int, m match) ([]Call, error) {
	w, args := m.where()
	return s.query(ctx, `SELECT `+cols+` FROM calls WHERE `+w+` ORDER BY created_at DESC, rowid DESC LIMIT ?`, append(args, limit)...)
}

// open lists the rows still in flight.
func (s *store) open(ctx context.Context) ([]Call, error) {
	return s.query(ctx, `SELECT `+cols+` FROM calls WHERE `+inFlight+` ORDER BY created_at`)
}

func (s *store) query(ctx context.Context, q string, args ...any) ([]Call, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Call{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
