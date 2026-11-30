package media

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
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

const cols = `id, created_at, day, suite, tool, provider, model, summary, estimate_usd, actual_usd, cost_note, status, asset_ids, card_id, job_id, error`

func scan(r interface{ Scan(...any) error }) (Call, error) {
	var c Call
	var actual sql.NullFloat64
	var assets string
	if err := r.Scan(&c.ID, &c.CreatedAt, &c.Day, &c.Suite, &c.Tool, &c.Provider, &c.Model, &c.Summary, &c.EstimateUSD,
		&actual, &c.CostNote, &c.Status, &assets, &c.CardID, &c.JobID, &c.Error); err != nil {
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
	assets, _ := json.Marshal(c.AssetIDs)
	_, err := s.db.ExecContext(ctx, `INSERT INTO calls (`+cols+`, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.CreatedAt, c.Day, c.Suite, c.Tool, c.Provider, c.Model, c.Summary, c.EstimateUSD, nullable(c.ActualUSD),
		c.CostNote, c.Status, string(assets), c.CardID, c.JobID, c.Error, c.CreatedAt)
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

// spend is what counts against the day that starts at from (inclusive) and ends at to
// (exclusive): done rows at their actual cost (else their estimate), plus the estimate of
// every row still in flight, so calls made side by side cannot all slip under the cap.
func (s *store) spend(ctx context.Context, from, to time.Time) (float64, error) {
	var v float64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN status = 'done' THEN COALESCE(actual_usd, estimate_usd) ELSE estimate_usd END), 0)
		FROM calls WHERE created_at >= ? AND created_at < ? AND (status IN ('done', 'unknown') OR `+inFlight+`)`, ts(from), ts(to)).Scan(&v)
	return v, err
}

// ProviderSpend is one provider's share of a day.
type ProviderSpend struct {
	Suite    string  `json:"suite"`
	Provider string  `json:"provider"`
	Calls    int     `json:"calls"`
	USD      float64 `json:"usd"`
}

func (s *store) byProvider(ctx context.Context, from, to time.Time) ([]ProviderSpend, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT suite, provider, COUNT(*), COALESCE(SUM(CASE WHEN status = 'done' THEN COALESCE(actual_usd, estimate_usd) ELSE estimate_usd END), 0)
		FROM calls WHERE created_at >= ? AND created_at < ? AND (status IN ('done', 'unknown') OR `+inFlight+`)
		GROUP BY suite, provider ORDER BY 4 DESC, 1, 2`, ts(from), ts(to))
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
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *store) recent(ctx context.Context, limit int) ([]Call, error) {
	return s.query(ctx, `SELECT `+cols+` FROM calls ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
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
