// Package media is Studio's Media module: the one way the app's agents reach paid media
// generation (images from the design suite; voice, sound effects and music from the audio
// suite), with every call estimated, checked against the owner's spend limits, recorded in a
// ledger with its actual cost, and shown in the Spend view.
//
// Policy (the owner's): a call runs without asking while its estimate is at most the
// per-call limit and the day's spend plus the estimate is at most the daily limit. Above
// either, a blocking approval card asks the owner first, with the estimate and the day's
// spend on it. See README.md.
package media

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // day_timezone works on a host without a zoneinfo database

	"github.com/hollis-labs/surface/module"
)

//go:embed migrations/*.sql
var migrations embed.FS

func init() { module.Register(New()) }

// New returns the module, unstarted.
func New() module.Module {
	return &mod{now: time.Now, httpClient: &http.Client{}, poll: 30 * time.Second}
}

type mod struct {
	module.Base
	h          module.Host
	st         *store
	now        func() time.Time
	httpClient *http.Client

	// gate serializes the limit check and the in-flight row it inserts, so two calls made side
	// by side cannot both pass a check that only one of them fits under.
	gate sync.Mutex

	mu     sync.Mutex
	active map[string]bool // rows a live tool call is settling itself

	runnable map[string]module.Tool // the tools POST /run may run: this module's own

	poll time.Duration // how often in-flight rows are checked in the background
	stop context.CancelFunc
	done sync.WaitGroup
}

const (
	defaultDesignURL = "http://127.0.0.1:8110/design-suite"
	defaultAudioURL  = "http://127.0.0.1:8112/audio-suite"
)

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "media", Title: "Media", Version: "0.1.0",
		About: "Paid media generation (images, voice, sound effects, music) through the design and audio suites, within the owner's spend limits.",
		Views: []module.View{{
			ID: "media", Title: "Media spend", Icon: "receipt", Width: 760, Height: 620, Menu: true, Bare: true,
			Render: module.Component("media/spend"),
			Describe: func(ctx context.Context, h module.Host, w module.Window) (module.WindowContext, error) {
				s, err := m.summary(ctx, 0)
				if err != nil {
					return module.WindowContext{Kind: "data", Ref: "media:spend"}, err
				}
				return module.WindowContext{Kind: "data", Ref: "media:spend", Extra: map[string]any{
					"day": s.Day, "spend_today_usd": s.SpendTodayUSD, "daily_limit_usd": s.DailyLimitUSD}}, nil
			},
		}},
		Tools:    m.tools(),
		Store:    &module.Store{Migrations: migrations, Dir: "migrations"},
		Settings: settings,
		Slots: []module.Slot{{
			Name: "media", About: "paid media generation (images, voice, sound effects, music) and what it has cost today",
			Views: []string{"media"},
			Tools: []string{"media_spend", "media_image_generate", "media_image_edit", "media_vectorize", "media_voice", "media_sfx", "media_music"},
			Where: "the spend ledger (media_spend)",
			Instructions: "Paid generation goes through the media_* tools only. Each result carries its cost; say it when you report the result. " +
				"A call over the owner's limits waits for their approval on a card; if they deny it, do not try again unasked.",
		}},
	}
}

// settings are all the owner's: the agent may not move its own limits or point the calls
// elsewhere (settings_set refuses an Owner setting).
var settings = []module.Setting{
	{Key: "design_url", Title: "Design suite endpoint", About: "The design suite's MCP endpoint (streamable HTTP).", Type: module.SettingString, Default: defaultDesignURL, Owner: true, Validate: validURL},
	{Key: "audio_url", Title: "Audio suite endpoint", About: "The audio suite's MCP endpoint (streamable HTTP).", Type: module.SettingString, Default: defaultAudioURL, Owner: true, Validate: validURL},
	{Key: "per_call_limit_usd", Title: "Per-call limit (USD)", About: "A call estimated above this many whole dollars asks you first.", Type: module.SettingInt, Default: 10, Owner: true, Validate: validLimit},
	{Key: "daily_limit_usd", Title: "Daily limit (USD)", About: "A call that would take the day's spend above this many whole dollars asks you first.", Type: module.SettingInt, Default: 25, Owner: true, Validate: validLimit},
	{Key: "day_timezone", Title: "Day time zone", About: "The IANA time zone whose midnight starts a new spend day (UTC, Europe/London, America/New_York).", Type: module.SettingString, Default: "UTC", Owner: true, Validate: validZone},
}

func validURL(v any) error {
	s, _ := v.(string)
	return validEndpoint(s)
}

func validLimit(v any) error {
	var n float64
	switch x := v.(type) {
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	case float64:
		n = x
	default:
		return fmt.Errorf("a whole number of dollars, got %v", v)
	}
	if n < 0 || n > 100000 {
		return errors.New("between 0 and 100000 dollars")
	}
	return nil
}

func validZone(v any) error {
	s, _ := v.(string)
	if strings.TrimSpace(s) == "" {
		return errors.New("an IANA time zone name, such as UTC or Europe/London")
	}
	_, err := time.LoadLocation(s)
	return err
}

func (m *mod) Start(_ context.Context, h module.Host) error {
	m.h, m.st, m.active = h, &store{db: h.Store()}, map[string]bool{}
	// A row left in flight with no job id was cut off before the suite answered (the app
	// stopped mid-call): no live call can settle it, so it is failed now, cost unknown.
	if err := m.failOrphans(context.Background(), 0); err != nil {
		return err
	}
	m.runnable = map[string]module.Tool{}
	for _, t := range m.tools() {
		m.runnable[t.Name] = t
	}
	h.Handle("POST /run", http.HandlerFunc(m.runRoute))
	h.Handle("POST /estimate", http.HandlerFunc(m.estimateRoute))
	h.Handle("GET /spend", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := m.summary(r.Context(), 50)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(s)
	}))
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec // kept in m.stop, called by Stop
	m.stop = cancel
	m.done.Add(1)
	go func() { defer m.done.Done(); m.reconcileLoop(ctx) }()
	return nil
}

func (m *mod) Stop(context.Context) error {
	if m.stop != nil {
		m.stop()
	}
	m.done.Wait()
	return nil
}

// limits are the owner's limits now, in dollars.
func (m *mod) limits() (perCall, daily float64) {
	return float64(m.h.Config().Int("per_call_limit_usd")), float64(m.h.Config().Int("daily_limit_usd"))
}

// today is the current spend day in day_timezone: its name and its bounds.
func (m *mod) today() (day string, from, to time.Time, zone string) {
	zone = m.h.Config().String("day_timezone")
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		loc, zone = time.UTC, "UTC"
	}
	now := m.now().In(loc)
	from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	return from.Format("2006-01-02"), from, from.AddDate(0, 0, 1), zone
}

// Summary is the day's spend, the limits and the recent calls: the Spend view and media_spend.
type Summary struct {
	Day             string          `json:"day"`
	Timezone        string          `json:"timezone"`
	SpendTodayUSD   float64         `json:"spend_today_usd"`
	DailyLimitUSD   float64         `json:"daily_limit_usd"`
	PerCallLimitUSD float64         `json:"per_call_limit_usd"`
	RemainingUSD    float64         `json:"remaining_today_usd"`
	ByProvider      []ProviderSpend `json:"by_provider"`
	Recent          []Call          `json:"recent"`
	Note            string          `json:"note"`
}

func (m *mod) summary(ctx context.Context, recent int) (Summary, error) {
	day, from, to, zone := m.today()
	perCall, daily := m.limits()
	spend, err := m.st.spend(ctx, from, to)
	if err != nil {
		return Summary{}, err
	}
	by, err := m.st.byProvider(ctx, from, to)
	if err != nil {
		return Summary{}, err
	}
	calls := []Call{}
	if recent > 0 {
		if calls, err = m.st.recent(ctx, recent); err != nil {
			return Summary{}, err
		}
	}
	return Summary{Day: day, Timezone: zone, SpendTodayUSD: round4(spend), DailyLimitUSD: daily, PerCallLimitUSD: perCall,
		RemainingUSD: round4(max(0, daily-spend)), ByProvider: by, Recent: calls,
		Note: "Spend counts finished calls at their reported cost (their estimate when the suite gave none) and calls still running at their estimate."}, nil
}

func (m *mod) changed(id, status string) {
	m.h.Events().Publish("media.changed", map[string]any{"id": id, "status": status})
}

func (m *mod) claim(id string) {
	m.mu.Lock()
	m.active[id] = true
	m.mu.Unlock()
}

func (m *mod) release(id string) {
	m.mu.Lock()
	delete(m.active, id)
	m.mu.Unlock()
}

func (m *mod) isActive(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active[id]
}

// orphanAfter is how long a job-less in-flight row may stand before the background check
// takes it for one cut off mid-call.
const orphanAfter = 15 * time.Minute

// failOrphans fails in-flight rows with no job id that no live call is settling and that
// are older than age.
func (m *mod) failOrphans(ctx context.Context, age time.Duration) error {
	open, err := m.st.open(ctx)
	if err != nil {
		return err
	}
	cutoff := ts(m.now().Add(-age))
	for _, c := range open {
		if c.JobID != "" || m.isActive(c.ID) || c.CreatedAt > cutoff {
			continue
		}
		err := m.st.finish(ctx, c.ID, StatusUnknown, finish{note: "interrupted before the suite answered; whether it ran is unknown, so it counts at the estimate",
			err: "the call was cut off (the app stopped or the request broke) before the suite answered"}, m.now())
		if err == nil {
			m.changed(c.ID, StatusUnknown)
		}
	}
	return nil
}

func (m *mod) reconcileLoop(ctx context.Context) {
	t := time.NewTicker(m.poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.reconcile(ctx)
		}
	}
}

// reconcile settles in-flight rows whose tool call stopped waiting while the suite's job ran
// on: it reads each job once (no waiting) and records its outcome when it has one.
func (m *mod) reconcile(ctx context.Context) {
	_ = m.failOrphans(ctx, orphanAfter)
	open, err := m.st.open(ctx)
	if err != nil {
		return
	}
	for _, c := range open {
		if c.JobID == "" || m.isActive(c.ID) || ctx.Err() != nil {
			continue
		}
		job, err := m.jobGet(ctx, c.Suite, c.JobID, 0)
		var se *SuiteError
		switch {
		case errors.As(err, &se):
			m.settle(ctx, c, nil, err)
		case err != nil:
			continue // the suite is away; try again on the next round
		case job.finished():
			m.settle(ctx, c, &job, nil)
		}
	}
}
