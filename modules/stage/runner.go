package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Files of a run, inside its directory (<data>/modules/stage/runs/<id>/).
const (
	videoFile  = "video.mp4"
	stepsFile  = "steps.json"
	posterFile = "poster.png"
	tmpPrefix  = "studio-stage-"
)

var (
	errCancelled = errors.New("cancelled")
	errTimeLimit = fmt.Errorf("the run took longer than %s", runLimit)
)

// StepResult is one played step in steps.json.
type StepResult struct {
	N     int    `json:"n"`
	TMS   int64  `json:"t_ms"`
	EndMS int64  `json:"end_ms"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Step  Step   `json:"step"`
}

// Report is steps.json: the run, and each step it played with when (from the video's start).
type Report struct {
	Run        string       `json:"run"`
	Title      string       `json:"title"`
	Width      int          `json:"width"`
	Height     int          `json:"height"`
	FPS        int          `json:"fps"`
	StartedAt  string       `json:"started_at"`
	DurationMS int64        `json:"duration_ms"`
	Status     string       `json:"status"`
	Error      string       `json:"error,omitempty"`
	StepsTotal int          `json:"steps_total"`
	Steps      []StepResult `json:"steps"`
	Dropped    int64        `json:"dropped_frames,omitempty"`
}

// runner plays the queued runs one at a time.
type runner struct {
	m    *mod
	wake chan struct{}

	mu     sync.Mutex
	cur    string                  // the run playing now
	cancel context.CancelCauseFunc // cancels it

	ctx  context.Context
	stop context.CancelFunc
	done sync.WaitGroup
}

func newRunner(m *mod) *runner {
	r := &runner{m: m, wake: make(chan struct{}, 1)}
	r.ctx, r.stop = context.WithCancel(context.Background())
	return r
}

func (r *runner) start() {
	r.done.Add(1)
	go func() {
		defer r.done.Done()
		r.loop()
	}()
}

func (r *runner) shutdown() {
	r.stop()
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel(errors.New("Studio is stopping"))
	}
	r.mu.Unlock()
	r.done.Wait()
}

func (r *runner) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runner) loop() {
	for {
		for {
			if r.ctx.Err() != nil {
				return
			}
			queued, err := r.m.st.withStatus(r.ctx, statusQueued)
			if err != nil || len(queued) == 0 {
				break
			}
			r.process(queued[0])
		}
		select {
		case <-r.ctx.Done():
			return
		case <-r.wake:
		}
	}
}

// cancelRun cancels a queued run at once, or the playing one (which keeps its recording so far).
func (r *runner) cancelRun(ctx context.Context, id string) (Run, error) {
	run, err := r.m.st.run(ctx, id)
	if err != nil {
		return run, err
	}
	switch run.Status {
	case statusQueued:
		run.Status, run.Error, run.FinishedAt = statusCancelled, "cancelled before it started", ts(r.m.now())
		if err := r.m.st.finish(ctx, run); err != nil {
			return run, err
		}
		r.m.changed(run.ID, run.Status)
	case statusRunning:
		r.mu.Lock()
		if r.cur == id && r.cancel != nil {
			r.cancel(errCancelled)
		}
		r.mu.Unlock()
	}
	return r.m.st.run(ctx, id)
}

// process plays one run: the throwaway root, the recording, the row, the retention.
func (r *runner) process(run Run) {
	m := r.m
	tmp, err := os.MkdirTemp(m.tempRoot(), tmpPrefix+run.ID+"-")
	if err != nil {
		run.Status, run.Error, run.FinishedAt = statusFailed, "make the run's throwaway directory: "+err.Error(), ts(m.now())
		_ = m.st.finish(r.ctx, run)
		m.changed(run.ID, run.Status)
		return
	}
	started := m.now()
	if err := m.st.markRunning(r.ctx, run.ID, tmp, started); err != nil {
		m.removeTmp(tmp)
		return
	}
	run.Status, run.StartedAt = statusRunning, ts(started)
	m.changed(run.ID, run.Status)

	ctx, cancel := context.WithCancelCause(r.ctx)
	ctx, cancelLimit := context.WithTimeoutCause(ctx, runLimit, errTimeLimit)
	r.mu.Lock()
	r.cur, r.cancel = run.ID, cancel
	r.mu.Unlock()

	out := m.record(ctx, run, tmp)

	r.mu.Lock()
	r.cur, r.cancel = "", nil
	r.mu.Unlock()
	cancelLimit()
	cancel(nil)
	m.removeTmp(tmp)

	run.Status, run.Error = out.status, out.err
	run.FinishedAt = ts(m.now())
	run.DurationMS = out.length.Milliseconds()
	run.VideoRel, run.StepsRel, run.PosterRel = out.video, out.steps, out.poster
	if err := m.st.finish(context.Background(), run); err != nil {
		m.h.Log().Error("stage: record the run's end", "run", run.ID, "err", err)
	}
	m.h.Log().Info("stage: run finished", "run", run.ID, "status", run.Status, "error", run.Error, "duration_ms", run.DurationMS)
	m.changed(run.ID, run.Status)
	m.prune(context.Background())
}

// outcome is how a recording went.
type outcome struct {
	status, err          string
	length               time.Duration
	video, steps, poster string // names inside the run's directory, of the files there are
}

// record plays a run in a disposable instance and records it. Everything it starts it stops
// before it returns (in reverse order), whatever happened.
func (m *mod) record(ctx context.Context, run Run, tmp string) (out outcome) {
	fail := func(err error) outcome {
		o := outcome{status: statusFailed, err: err.Error()}
		switch cause := context.Cause(ctx); {
		case errors.Is(cause, errCancelled):
			o.status, o.err = statusCancelled, "cancelled"
		case errors.Is(cause, errTimeLimit):
			o.err = errTimeLimit.Error()
		}
		return o
	}
	if m.disposable {
		return fail(errors.New("this is a disposable instance Stage started: it does not record"))
	}
	dir := filepath.Join(m.runsDir(), run.ID)
	if !runIDRe.MatchString(run.ID) {
		return fail(errors.New("bad run id"))
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fail(err)
	}
	width, height := run.Width, heightOf(run.Width)

	seat, err := startSeatHost()
	if err != nil {
		return fail(err)
	}
	defer seat.close()

	inst, err := m.startInstance(ctx, tmp)
	if err != nil {
		return fail(err)
	}
	defer inst.Stop()
	cred := inst.Credential()
	if cred.Key == "" || cred.Session == nil {
		return fail(errors.New("the disposable Studio gave no credentials (a key and a session): not recording"))
	}
	api := apiClient{base: inst.Base(), key: cred.Key, http: &http.Client{Timeout: apiTimeout}}
	realHome := ""
	if !m.noRealHome {
		realHome, _ = os.UserHomeDir()
	}
	must, may := instanceSettings(seat.url, realHome)
	if err := prepareInstance(ctx, api, must, may); err != nil {
		return fail(err)
	}
	var app struct {
		Views []appView `json:"views"`
	}
	if err := api.json(ctx, http.MethodGet, "/api/app", nil, &app); err != nil {
		return fail(err)
	}
	views := map[string]appView{}
	for _, v := range app.Views {
		views[v.ID] = v
	}
	// A clean desk to start from.
	var desk struct {
		Wins []struct {
			ID string `json:"id"`
		} `json:"wins"`
	}
	if err := api.json(ctx, http.MethodGet, "/api/desk", nil, &desk); err == nil {
		for _, w := range desk.Wins {
			_ = api.json(ctx, http.MethodPost, "/api/desk/actions", map[string]any{"type": "close", "id": w.ID, "force": true}, nil)
		}
	}

	br, err := m.startBrowser(ctx, tmp, width, height)
	if err != nil {
		return fail(err)
	}
	defer br.Stop()
	wsURL, err := br.Page(ctx)
	if err != nil {
		return fail(err)
	}

	videoPath := filepath.Join(dir, videoFile)
	rec, err := newRecorder(m.ffmpegPath(), width, height, videoPath)
	if err != nil {
		return fail(err)
	}
	recording := true
	defer func() {
		if recording {
			rec.stop()
		}
	}()
	c, err := dialCDP(ctx, wsURL, func(c *cdp, method string, params json.RawMessage) {
		switch method {
		case "Page.screencastFrame":
			rec.onFrame(c, params)
		case "Page.javascriptDialogOpening":
			c.notify(context.Background(), "Page.handleJavaScriptDialog", map[string]any{"accept": true})
		}
	})
	if err != nil {
		return fail(err)
	}
	defer c.close()

	for _, call := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		// Signed in before the page loads: the owner's session cookie, so the page draws the
		// desk and never its sign-in.
		{"Network.setCookie", sessionCookie(inst.Base(), cred.Session)},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": pageJS}},
		{"Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}},
		{"Page.navigate", map[string]any{"url": inst.Base() + "/"}},
	} {
		if err := c.call(ctx, call.method, call.params, nil); err != nil {
			return fail(err)
		}
	}
	if err := waitForDesk(ctx, c); err != nil {
		return fail(err)
	}
	if err := c.call(ctx, "Page.startScreencast", map[string]any{"format": "jpeg", "quality": 80, "maxWidth": width, "maxHeight": height, "everyNthFrame": 1}, nil); err != nil {
		return fail(err)
	}
	// The first frame starts the recording's clock; a change in the page makes Chrome send one.
	_ = c.eval(ctx, "__stage.cursor(-40, -40)", nil)
	select {
	case <-rec.first:
	case <-time.After(10 * time.Second):
		return fail(errors.New("the browser sent no frames"))
	case <-ctx.Done():
		return fail(context.Cause(ctx))
	}

	steps := run.Scenario.Steps
	report := Report{Run: run.ID, Title: run.Scenario.Title, Width: width, Height: height, FPS: fps, StartedAt: run.StartedAt, StepsTotal: len(steps), Steps: []StepResult{}}
	s := &session{c: c, api: api, rec: rec, views: views}
	var stepErr error
	for i, st := range steps {
		res := StepResult{N: i + 1, TMS: rec.since().Milliseconds(), Step: st}
		err := s.play(ctx, st)
		res.EndMS = rec.since().Milliseconds()
		if err == nil {
			res.OK = true
		} else {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
			res.Error = err.Error()
			stepErr = fmt.Errorf("step %d (%s): %w", i+1, st.Op, err)
		}
		report.Steps = append(report.Steps, res)
		if st.Op != "api" && st.Op != "wait" && st.Op != "caption" {
			rec.markPoster(rec.since() + 500*time.Millisecond)
		}
		if stepErr != nil {
			break
		}
	}
	// Hold the last frame, and any caption still showing, before the end.
	if stepErr == nil && ctx.Err() == nil {
		hold := max(s.captionEnd-rec.since(), 0) + endHoldMS*time.Millisecond
		_ = sleep(ctx, hold)
	} else {
		_ = sleep(context.Background(), 600*time.Millisecond) // a moment of the failure on screen
	}
	end := rec.since()
	stopCtx, cancelStop := context.WithTimeout(context.Background(), 3*time.Second)
	_ = c.call(stopCtx, "Page.stopScreencast", nil, nil)
	cancelStop()
	recording = false
	length, encErr := rec.finish(end, 90*time.Second)
	report.Dropped = rec.dropped.Load()

	out = outcome{status: statusDone, length: length}
	switch {
	case stepErr != nil:
		out = fail(stepErr)
		out.err = stepErr.Error()
		out.length = length
	case ctx.Err() != nil:
		out = fail(context.Cause(ctx))
		out.length = length
	}
	if encErr != nil {
		if out.status == statusDone {
			out.status = statusFailed
		}
		out.err = strings.TrimSpace(out.err + "; video: " + encErr.Error())
	}
	if fi, err := os.Stat(videoPath); err == nil && fi.Size() > 0 && encErr == nil {
		out.video = videoFile
	}
	if err := rec.writePoster(filepath.Join(dir, posterFile)); err == nil {
		out.poster = posterFile
	}
	report.Status, report.Error, report.DurationMS = out.status, out.err, length.Milliseconds()
	if b, err := json.MarshalIndent(report, "", "  "); err == nil {
		if os.WriteFile(filepath.Join(dir, stepsFile), b, 0o600) == nil {
			out.steps = stepsFile
		}
	}
	return out
}

// sessionCookie is Network.setCookie's parameters for the instance's session cookie, as
// /api/login set it (HttpOnly, SameSite=Strict, the instance's origin).
func sessionCookie(base string, c *http.Cookie) map[string]any {
	p := map[string]any{"name": c.Name, "value": c.Value, "url": base + "/", "path": "/", "httpOnly": true, "sameSite": "Strict"}
	if c.Secure {
		p["secure"] = true
	}
	return p
}

// deskState is "desk" once the desk has drawn (Surface's desk root carries data-layout),
// "signin" while the page shows its sign-in (or another sign-in screen), "" while it loads.
const deskState = `(() => {
	if (document.readyState !== "complete" || !window.__stage || !document.body) return ""
	if (document.querySelector("[data-layout]")) return "desk"
	if (document.querySelector("form input[type=password], form input[autocomplete=current-password]")) return "signin"
	return ""
})()`

// waitForDesk waits for the page to load and the desk to draw. A page that shows its sign-in
// fails the run: the browser is not signed in, and the sign-in is never recorded.
func waitForDesk(ctx context.Context, c *cdp) error {
	end := time.Now().Add(30 * time.Second)
	signin := 0
	for {
		var state string
		err := c.eval(ctx, deskState, &state)
		if err == nil && state == "desk" {
			_ = c.eval(ctx, "__stage.overlay(), true", nil)
			return sleep(ctx, 800*time.Millisecond)
		}
		if err == nil && state == "signin" {
			if signin++; signin > 10 { // not a moment's flash while the session is read
				return errors.New("the disposable Studio's page shows its sign-in: the browser is not signed in, not recording")
			}
		}
		if time.Now().After(end) {
			return errors.New("the disposable Studio's page did not draw its desk in 30 s")
		}
		if err := sleep(ctx, 150*time.Millisecond); err != nil {
			return err
		}
	}
}

// tempRoot is where runs make their throwaway directories.
func (m *mod) tempRoot() string {
	if m.tmpRoot != "" {
		return m.tmpRoot
	}
	return os.TempDir()
}

// removeTmp deletes a run's throwaway directory: only one this module made (directly inside
// the temp root, named tmpPrefix…), never anything else.
func (m *mod) removeTmp(dir string) {
	if dir == "" {
		return
	}
	root, err := filepath.Abs(m.tempRoot())
	if err != nil {
		return
	}
	clean := filepath.Clean(dir)
	if filepath.Dir(clean) != root || !strings.HasPrefix(filepath.Base(clean), tmpPrefix) {
		m.h.Log().Warn("stage: not removing a directory it did not make", "dir", dir)
		return
	}
	fi, err := os.Lstat(clean)
	if err != nil || !fi.IsDir() {
		return
	}
	if err := os.RemoveAll(clean); err != nil {
		// Chrome may still be writing for a moment after its group was stopped.
		time.Sleep(300 * time.Millisecond)
		if err := os.RemoveAll(clean); err != nil {
			m.h.Log().Warn("stage: could not remove a run's throwaway directory", "dir", clean, "err", err)
		}
	}
}

// recover settles runs a previous process left: a run that was playing failed (its processes
// died with that process), its throwaway directory goes; queued runs play.
func (m *mod) recoverRuns(ctx context.Context) {
	left, err := m.st.withStatus(ctx, statusRunning)
	if err != nil {
		return
	}
	for _, run := range left {
		m.removeTmp(run.TmpDir)
		run.Status, run.Error, run.FinishedAt = statusFailed, "Studio stopped during the run", ts(m.now())
		run.VideoRel, run.PosterRel = "", ""
		if _, err := os.Stat(filepath.Join(m.runsDir(), run.ID, stepsFile)); err == nil {
			run.StepsRel = stepsFile
		}
		_ = m.st.finish(ctx, run)
	}
}

// prune deletes the finished runs beyond keep_runs, oldest first: their rows and their
// directories, only inside the runs directory.
func (m *mod) prune(ctx context.Context) {
	keep := m.h.Config().Int("keep_runs")
	if keep < 1 {
		keep = defaultKeepRuns
	}
	old, err := m.st.beyond(ctx, keep)
	if err != nil {
		return
	}
	for _, run := range old {
		if err := m.removeRunDir(run.ID); err != nil {
			m.h.Log().Warn("stage: could not delete an old run's files", "run", run.ID, "err", err)
			continue
		}
		_ = m.st.deleteRun(ctx, run.ID)
	}
	if len(old) > 0 {
		m.changed("", "pruned")
	}
}

// removeRunDir deletes <runs>/<id> when id is a run id and the directory, resolved, is inside
// the runs directory.
func (m *mod) removeRunDir(id string) error {
	if !runIDRe.MatchString(id) {
		return fmt.Errorf("bad run id %q", id)
	}
	runs, err := filepath.EvalSymlinks(m.runsDir())
	if err != nil {
		return nil // no runs directory: nothing to delete
	}
	dir := filepath.Join(runs, id)
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a run directory", dir)
	}
	if !within(runs, dir) {
		return fmt.Errorf("%s is outside the runs directory", dir)
	}
	return os.RemoveAll(dir)
}
