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
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // day_timezone works on a host without a zoneinfo database

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/studio/internal/suiteauth"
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
	// auth is the suites' Warden token provider: the process-wide suiteauth.Default() unless a
	// test set one before Start.
	auth *suiteauth.Provider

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
				s, err := m.summary(ctx, 0, Filter{})
				if err != nil {
					return module.WindowContext{Kind: "data", Ref: "media:spend"}, err
				}
				return module.WindowContext{Kind: "data", Ref: "media:spend", Extra: map[string]any{
					"day": s.Day, "spend_today_usd": s.SpendTodayUSD, "daily_limit_usd": s.DailyLimitUSD}}, nil
			},
		}},
		Tools: m.tools(),
		Commands: append([]module.Command{{
			ID: "media.spend", Title: "Media: spend summary", Section: "Media", Hidden: true,
			// For other modules (Projects): the same summary as media_spend and GET /spend.
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				f := Filter{Project: str(args, "project"), Tag: str(args, "tag"), Since: str(args, "since"), Asset: str(args, "asset")}
				limit := 0
				switch n := args["limit"].(type) {
				case float64:
					limit = int(n)
				case int:
					limit = n
				}
				return m.summary(ctx, min(max(limit, 0), 200), f)
			},
		}}, m.kitCommands()...),
		Store:    &module.Store{Migrations: migrations, Dir: "migrations"},
		Settings: settings,
		Slots: []module.Slot{{
			Name: "media", About: "paid media generation (images, voice, sound effects, music) and what it has cost today",
			Views: []string{"media"},
			Tools: []string{"media_spend", "media_image_generate", "media_image_edit", "media_vectorize", "media_voice", "media_sfx", "media_music"},
			Where: "the spend ledger (media_spend)",
			Instructions: "Paid generation goes through the media_* tools only. Each result carries its cost; say it when you report the result. " +
				"When the project has a media Kit, image and voice calls use it (pinned to its current version); name identity, variant and framing (images) or character (voice) from projects_get's kit. " +
				"Each call is recorded under the current project (or the project you pass) with its tags; media_spend breaks spend down by project and by tag. " +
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
	if m.auth == nil {
		m.auth = suiteauth.Default() // read from the environment once, shared by every suite module
	}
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
	// The owner's pick among a call's candidates: a page route only (no tool, no command).
	h.Handle("POST /kit_pick", http.HandlerFunc(m.kitPickRoute))
	h.Handle("GET /kit", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k, err := m.kitGet(r.Context(), strings.ToLower(strings.TrimSpace(r.URL.Query().Get("slug"))), 0)
		if err != nil {
			code := http.StatusBadGateway
			var se *SuiteError
			if errors.As(err, &se) || !errors.Is(err, errUnreachable) && !errors.Is(err, suiteauth.ErrNoToken) {
				code = http.StatusUnprocessableEntity
			}
			writeErr(w, code, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(k.summary())
	}))
	h.Handle("GET /spend", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit := 50
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n >= 0 {
			limit = min(n, 200)
		}
		s, err := m.summary(r.Context(), limit, Filter{Project: q.Get("project"), Tag: q.Get("tag"), Since: q.Get("since"), Asset: q.Get("asset")})
		w.Header().Set("Content-Type", "application/json")
		var bad *badFilter
		if errors.As(err, &bad) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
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

// Summary is the day's spend and the limits (always the whole day: the limits are on it), and
// the spend of a period (today unless asked) by provider, by project and by tag, narrowed to a
// project or a tag when asked, with the recent calls: the Spend view, media_spend and the
// media.spend command.
type Summary struct {
	Day             string  `json:"day"`
	Timezone        string  `json:"timezone"`
	SpendTodayUSD   float64 `json:"spend_today_usd"`
	DailyLimitUSD   float64 `json:"daily_limit_usd"`
	PerCallLimitUSD float64 `json:"per_call_limit_usd"`
	RemainingUSD    float64 `json:"remaining_today_usd"`
	// Filter is the question as understood; Period* are its answer.
	Filter      Filter  `json:"filter"`
	PeriodUSD   float64 `json:"period_usd"`
	PeriodCalls int     `json:"period_calls"`
	// ByProvider, ByProject and ByTag cover the period and the filter.
	ByProvider []ProviderSpend `json:"by_provider"`
	ByProject  []GroupSpend    `json:"by_project"`
	ByTag      []GroupSpend    `json:"by_tag"`
	// Assets are what the period's finished calls made, when the filter names a project or an asset.
	Assets []LedgerAsset `json:"assets,omitempty"`
	// Recent are the latest calls of the project or tag asked for (any period).
	Recent []Call `json:"recent"`
	Note   string `json:"note"`
}

// Filter narrows a spend question. Project is a slug, or "none" for calls made under no
// project; Since is "today" (the default), "all", a date (2026-11-30, the day's start in
// day_timezone), a time (RFC 3339) or an age in days or hours (7d: today and the six days
// before it; 12h). Asset is "<suite>/<asset id>": the calls that made it.
type Filter struct {
	Project string `json:"project,omitempty"`
	Tag     string `json:"tag,omitempty"`
	Since   string `json:"since"`
	Asset   string `json:"asset,omitempty"`
	// From is where the period starts (UTC); "" for all time.
	From string `json:"from,omitempty"`
}

type badFilter struct{ msg string }

func (e *badFilter) Error() string { return e.msg }

// period turns since into created_at bounds: from (inclusive) and to (exclusive), "" for open.
func (m *mod) period(since string) (norm, from, to string, err error) {
	_, start, end, _ := m.today()
	loc := start.Location()
	switch s := strings.ToLower(strings.TrimSpace(since)); {
	case s == "" || s == "today":
		return "today", ts(start), ts(end), nil
	case s == "all":
		return "all", "", "", nil
	default:
		if t, err := time.Parse(time.RFC3339, since); err == nil {
			return since, ts(t), "", nil
		}
		if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
			return s, ts(t), "", nil
		}
		if n, err := strconv.Atoi(s[:len(s)-1]); err == nil && n > 0 && n <= 3660 && len(s) > 1 {
			switch s[len(s)-1] {
			case 'd':
				return s, ts(start.AddDate(0, 0, -(n - 1))), "", nil
			case 'h':
				return s, ts(m.now().Add(-time.Duration(n) * time.Hour)), "", nil
			}
		}
	}
	return "", "", "", &badFilter{fmt.Sprintf("since is today, all, a date (2026-11-30), a time (RFC 3339) or an age (7d, 12h), not %q", since)}
}

func (m *mod) summary(ctx context.Context, recent int, f Filter) (Summary, error) {
	day, from, to, zone := m.today()
	perCall, daily := m.limits()
	spend, err := m.st.spend(ctx, from, to)
	if err != nil {
		return Summary{}, err
	}
	f.Project, f.Tag, f.Asset = strings.ToLower(strings.TrimSpace(f.Project)), normTag(f.Tag), strings.TrimSpace(f.Asset)
	if f.Asset != "" && !strings.Contains(f.Asset, "/") {
		return Summary{}, &badFilter{"asset is <suite>/<asset id>, such as design/ast_01"}
	}
	var pFrom, pTo string
	if f.Since, pFrom, pTo, err = m.period(f.Since); err != nil {
		return Summary{}, err
	}
	f.From = pFrom
	q := match{project: f.Project, tag: f.Tag, asset: f.Asset, from: pFrom, to: pTo}
	out := Summary{Day: day, Timezone: zone, SpendTodayUSD: round4(spend), DailyLimitUSD: daily, PerCallLimitUSD: perCall,
		RemainingUSD: round4(max(0, daily-spend)), Filter: f, Recent: []Call{},
		Note: "Spend counts finished calls at their reported cost (their estimate when the suite gave none) and calls still running at their estimate. " +
			"The limits are on the whole day; the period, by provider, by project and by tag follow the filter. A call with two tags counts under each tag."}
	if out.PeriodUSD, out.PeriodCalls, err = m.st.total(ctx, q); err != nil {
		return Summary{}, err
	}
	out.PeriodUSD = round4(out.PeriodUSD)
	if out.ByProvider, err = m.st.byProvider(ctx, q); err != nil {
		return Summary{}, err
	}
	if out.ByProject, err = m.st.byProject(ctx, q); err != nil {
		return Summary{}, err
	}
	if out.ByTag, err = m.st.byTag(ctx, q); err != nil {
		return Summary{}, err
	}
	if (f.Project != "" && f.Project != noProject) || f.Asset != "" {
		if out.Assets, err = m.st.assets(ctx, q, 500); err != nil {
			return Summary{}, err
		}
	}
	if recent > 0 {
		if out.Recent, err = m.st.recent(ctx, recent, match{project: f.Project, tag: f.Tag, asset: f.Asset}); err != nil {
			return Summary{}, err
		}
	}
	return out, nil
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
