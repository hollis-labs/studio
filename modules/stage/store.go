package stage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Scenario is a saved scenario.
type Scenario struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Width       int    `json:"width"`
	Steps       []Step `json:"steps"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Snapshot is a scenario as a run plays it.
type Snapshot struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Width       int    `json:"width"`
	Steps       []Step `json:"steps"`
}

// Run is one recording.
type Run struct {
	ID         string   `json:"id"`
	ScenarioID string   `json:"scenario_id"`
	Scenario   Snapshot `json:"scenario"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Status     string   `json:"status"`
	CreatedBy  string   `json:"created_by"`
	CreatedAt  string   `json:"created_at"`
	StartedAt  string   `json:"started_at,omitempty"`
	FinishedAt string   `json:"finished_at,omitempty"`
	DurationMS int64    `json:"duration_ms"`
	Error      string   `json:"error,omitempty"`
	VideoRel   string   `json:"video_rel,omitempty"`
	StepsRel   string   `json:"steps_rel,omitempty"`
	PosterRel  string   `json:"poster_rel,omitempty"`
	TmpDir     string   `json:"-"`
}

const (
	statusQueued    = "queued"
	statusRunning   = "running"
	statusDone      = "done"
	statusFailed    = "failed"
	statusCancelled = "cancelled"
)

func finished(status string) bool {
	return status == statusDone || status == statusFailed || status == statusCancelled
}

var (
	errNotFound  = errors.New("not found")
	scenarioIDRe = regexp.MustCompile(`^sc_[a-z0-9]{6,40}$`)
	runIDRe      = regexp.MustCompile(`^run_[a-z0-9]{6,40}$`)
)

// tsLayout is how times are kept: UTC, fixed width, so text order is time order.
const tsLayout = "2006-01-02T15:04:05.000Z"

func ts(t time.Time) string { return t.UTC().Format(tsLayout) }

// newID is a prefix and a time-ordered, random tail: lower case letters and digits only, so it
// can name a directory.
func newID(prefix string, now time.Time) string {
	b := make([]byte, scenarioIDBytes)
	_, _ = rand.Read(b)
	return prefix + strconv.FormatInt(now.UnixMilli(), 36) + hex.EncodeToString(b)
}

func heightOf(width int) int {
	if width == phoneWidth {
		return phoneHeight
	}
	return desktopHeight
}

type store struct{ db *sql.DB }

const scenarioCols = `id, title, description, width, steps, created_by, created_at, updated_at`

func scanScenario(r interface{ Scan(...any) error }) (Scenario, error) {
	var s Scenario
	var steps string
	if err := r.Scan(&s.ID, &s.Title, &s.Description, &s.Width, &steps, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return s, err
	}
	_ = json.Unmarshal([]byte(steps), &s.Steps)
	if s.Steps == nil {
		s.Steps = []Step{}
	}
	return s, nil
}

func (st *store) scenarios(ctx context.Context) ([]Scenario, error) {
	rows, err := st.db.QueryContext(ctx, `SELECT `+scenarioCols+` FROM scenarios ORDER BY updated_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Scenario{}
	for rows.Next() {
		s, err := scanScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (st *store) scenario(ctx context.Context, id string) (Scenario, error) {
	s, err := scanScenario(st.db.QueryRowContext(ctx, `SELECT `+scenarioCols+` FROM scenarios WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return s, fmt.Errorf("no scenario %q: %w", id, errNotFound)
	}
	return s, err
}

// ScenarioInput is what saving a scenario takes. Steps is the raw JSON array, validated here.
type ScenarioInput struct {
	ID          string          `json:"id,omitempty"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Width       int             `json:"width,omitempty"`
	Steps       json.RawMessage `json:"steps"`
}

// checkScenario validates a scenario's title, width and steps.
func checkScenario(in ScenarioInput) (Snapshot, []StepError) {
	snap := Snapshot{Title: strings.TrimSpace(in.Title), Description: strings.TrimSpace(in.Description), Width: in.Width}
	var errs []StepError
	if snap.Title == "" {
		errs = append(errs, StepError{Field: "title", Message: "a scenario needs a title"})
	} else if len([]rune(snap.Title)) > maxTitleLen {
		errs = append(errs, StepError{Field: "title", Message: fmt.Sprintf("at most %d characters", maxTitleLen)})
	}
	if len([]rune(snap.Description)) > maxDescription {
		errs = append(errs, StepError{Field: "description", Message: fmt.Sprintf("at most %d characters", maxDescription)})
	}
	if snap.Width == 0 {
		snap.Width = defaultWidth
	}
	if snap.Width != defaultWidth && snap.Width != phoneWidth {
		errs = append(errs, StepError{Field: "width", Message: "1280 (a desktop, 1280×800) or 390 (a phone, 390×844)"})
	}
	steps, serrs := parseSteps(in.Steps)
	errs = append(errs, serrs...)
	snap.Steps = steps
	return snap, errs
}

// saveScenario creates a scenario (no id) or replaces one's title, description, width and steps.
func (st *store) saveScenario(ctx context.Context, in ScenarioInput, by string, now time.Time) (Scenario, error) {
	snap, errs := checkScenario(in)
	if len(errs) > 0 {
		return Scenario{}, stepsError(errs)
	}
	steps, _ := json.Marshal(snap.Steps)
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = newID("sc_", now)
		_, err := st.db.ExecContext(ctx, `INSERT INTO scenarios (`+scenarioCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, snap.Title, snap.Description, snap.Width, string(steps), by, ts(now), ts(now))
		if err != nil {
			return Scenario{}, err
		}
		return st.scenario(ctx, id)
	}
	if !scenarioIDRe.MatchString(id) {
		return Scenario{}, fmt.Errorf("no scenario %q: %w", id, errNotFound)
	}
	res, err := st.db.ExecContext(ctx, `UPDATE scenarios SET title = ?, description = ?, width = ?, steps = ?, updated_at = ? WHERE id = ?`,
		snap.Title, snap.Description, snap.Width, string(steps), ts(now), id)
	if err != nil {
		return Scenario{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Scenario{}, fmt.Errorf("no scenario %q: %w", id, errNotFound)
	}
	return st.scenario(ctx, id)
}

func (st *store) deleteScenario(ctx context.Context, id string) error {
	res, err := st.db.ExecContext(ctx, `DELETE FROM scenarios WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("no scenario %q: %w", id, errNotFound)
	}
	return nil
}

const runCols = `id, scenario_id, scenario, width, status, created_by, created_at, started_at, finished_at, duration_ms, error, video_rel, steps_rel, poster_rel, tmp_dir`

func scanRun(r interface{ Scan(...any) error }) (Run, error) {
	var x Run
	var snap string
	if err := r.Scan(&x.ID, &x.ScenarioID, &snap, &x.Width, &x.Status, &x.CreatedBy, &x.CreatedAt, &x.StartedAt, &x.FinishedAt,
		&x.DurationMS, &x.Error, &x.VideoRel, &x.StepsRel, &x.PosterRel, &x.TmpDir); err != nil {
		return x, err
	}
	_ = json.Unmarshal([]byte(snap), &x.Scenario)
	if x.Scenario.Steps == nil {
		x.Scenario.Steps = []Step{}
	}
	x.Height = heightOf(x.Width)
	return x, nil
}

func (st *store) createRun(ctx context.Context, scenarioID string, snap Snapshot, by string, now time.Time) (Run, error) {
	b, _ := json.Marshal(snap)
	id := newID("run_", now)
	_, err := st.db.ExecContext(ctx, `INSERT INTO runs (id, scenario_id, scenario, width, status, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, scenarioID, string(b), snap.Width, statusQueued, by, ts(now))
	if err != nil {
		return Run{}, err
	}
	return st.run(ctx, id)
}

func (st *store) run(ctx context.Context, id string) (Run, error) {
	r, err := scanRun(st.db.QueryRowContext(ctx, `SELECT `+runCols+` FROM runs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("no run %q: %w", id, errNotFound)
	}
	return r, err
}

// runs lists runs, newest first: one scenario's ("" for every run), at most limit.
func (st *store) runs(ctx context.Context, scenarioID string, limit int) ([]Run, error) {
	q := `SELECT ` + runCols + ` FROM runs`
	var args []any
	if scenarioID != "" {
		q += ` WHERE scenario_id = ?`
		args = append(args, scenarioID)
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	return st.queryRuns(ctx, q, args...)
}

func (st *store) queryRuns(ctx context.Context, q string, args ...any) ([]Run, error) {
	rows, err := st.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// withStatus lists the runs in one status, oldest first.
func (st *store) withStatus(ctx context.Context, status string) ([]Run, error) {
	return st.queryRuns(ctx, `SELECT `+runCols+` FROM runs WHERE status = ? ORDER BY created_at, id`, status)
}

func (st *store) markRunning(ctx context.Context, id, tmp string, now time.Time) error {
	res, err := st.db.ExecContext(ctx, `UPDATE runs SET status = ?, started_at = ?, tmp_dir = ? WHERE id = ? AND status = ?`,
		statusRunning, ts(now), tmp, id, statusQueued)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("run %s is no longer queued", id)
	}
	return nil
}

// finish records how a run ended. Only a run not already finished changes.
func (st *store) finish(ctx context.Context, r Run) error {
	_, err := st.db.ExecContext(ctx, `UPDATE runs SET status = ?, finished_at = ?, duration_ms = ?, error = ?, video_rel = ?, steps_rel = ?, poster_rel = ?, tmp_dir = ''
		WHERE id = ? AND status IN (?, ?)`,
		r.Status, r.FinishedAt, r.DurationMS, r.Error, r.VideoRel, r.StepsRel, r.PosterRel, r.ID, statusQueued, statusRunning)
	return err
}

// beyond lists the finished runs past the newest keep, oldest last.
func (st *store) beyond(ctx context.Context, keep int) ([]Run, error) {
	return st.queryRuns(ctx, `SELECT `+runCols+` FROM runs WHERE status IN (?, ?, ?) ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?`,
		statusDone, statusFailed, statusCancelled, keep)
}

func (st *store) deleteRun(ctx context.Context, id string) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM runs WHERE id = ?`, id)
	return err
}
