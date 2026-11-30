package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// listLimit is the limit a sync lists with. The suites have no cap of their own
// (store.list_assets in shared-services reads every manifest and slices to the limit), so
// this is "all of them" with room to spare; a suite past it would be indexed short, which
// the status says (listed == limit).
const listLimit = 100000

// readWorkers is how many manifests are read from one suite at once.
const readWorkers = 4

// SuiteStatus is how the last sync of one suite went, and what the index holds of it.
type SuiteStatus struct {
	Suite string `json:"suite"`
	// State is never (not synced since the app started), syncing, ok or down.
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	LastTry string `json:"last_try,omitempty"`
	LastOK  string `json:"last_ok,omitempty"`
	// Of the last sync: entries listed, new, changed, manifests read, newly missing, back.
	Listed   int `json:"listed"`
	Added    int `json:"added"`
	Updated  int `json:"updated"`
	Read     int `json:"read"`
	Gone     int `json:"gone"`
	Returned int `json:"returned"`
	// Of the index now: present, missing, present without their manifest read.
	Present int `json:"present"`
	Missing int `json:"missing"`
	Unread  int `json:"unread"`
}

func (s SuiteStatus) changes() int { return s.Added + s.Updated + s.Read + s.Gone + s.Returned }

// statuses are the suites' statuses now, design first.
func (m *mod) statuses() []SuiteStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SuiteStatus, 0, len(suites))
	for _, s := range suites {
		st, ok := m.status[s]
		if !ok {
			st = SuiteStatus{Suite: s, State: "never"}
		}
		out = append(out, st)
	}
	return out
}

func (m *mod) setStatus(s SuiteStatus) {
	m.mu.Lock()
	m.status[s.Suite] = s
	m.mu.Unlock()
}

// syncAll syncs both suites side by side (one that hangs or is down does not hold up the
// other) and publishes assets.changed when the index or a suite's state changed. One sync
// runs at a time; a second waits for the first and then runs.
func (m *mod) syncAll(ctx context.Context) []SuiteStatus {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	before := m.statuses()
	var wg sync.WaitGroup
	after := make([]SuiteStatus, len(suites))
	for i, s := range suites {
		wg.Add(1)
		go func() {
			defer wg.Done()
			after[i] = m.syncSuite(ctx, s)
		}()
	}
	wg.Wait()
	publish := false
	for i := range after {
		if after[i].changes() > 0 || after[i].State != before[i].State || after[i].Error != before[i].Error {
			publish = true
		}
	}
	if publish {
		m.h.Events().Publish("assets.changed", map[string]any{"suites": after})
	}
	return after
}

// syncSuite lists one suite, reads the manifests of the entries that are new or changed (or
// not read yet), and marks missing what it no longer lists.
func (m *mod) syncSuite(ctx context.Context, suite string) SuiteStatus {
	prev := m.statuses()[indexOf(suite)]
	st := SuiteStatus{Suite: suite, State: "syncing", LastTry: ts(m.now()), LastOK: prev.LastOK}
	m.setStatus(withCounts(ctx, m, st))
	st, err := m.syncOnce(ctx, suite, st)
	if err != nil {
		st.State, st.Error = "down", clip(err.Error(), 300)
		m.h.Log().Warn("assets: sync failed", "suite", suite, "err", err)
	} else {
		st.State, st.LastOK = "ok", ts(m.now())
	}
	st = withCounts(ctx, m, st)
	m.setStatus(st)
	return st
}

func indexOf(suite string) int {
	for i, s := range suites {
		if s == suite {
			return i
		}
	}
	return 0
}

func withCounts(ctx context.Context, m *mod, st SuiteStatus) SuiteStatus {
	if p, mi, u, err := m.st.counts(ctx, st.Suite); err == nil {
		st.Present, st.Missing, st.Unread = p, mi, u
	}
	return st
}

// listing parses <suite>_assets_list's result: {count, assets: [...]}, as the suite
// returns it or wrapped in {"result": ...}.
func listing(raw json.RawMessage) ([]map[string]any, error) {
	var out struct {
		Assets []map[string]any `json:"assets"`
		Result *struct {
			Assets []map[string]any `json:"assets"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("the listing is not {count, assets}: %w", err)
	}
	if out.Assets == nil && out.Result != nil {
		out.Assets = out.Result.Assets
	}
	if out.Assets == nil {
		return nil, errors.New("the listing has no assets field")
	}
	return out.Assets, nil
}

func (m *mod) syncOnce(ctx context.Context, suite string, st SuiteStatus) (SuiteStatus, error) {
	c := m.suite(suite)
	raw, err := c.call(ctx, suite+"_assets_list", map[string]any{"limit": listLimit}, listTimeout)
	if err != nil {
		return st, err
	}
	items, err := listing(raw)
	if err != nil {
		return st, err
	}
	known, err := m.st.known(ctx, suite)
	if err != nil {
		return st, err
	}
	now := m.now()
	present := make([]string, 0, len(items))
	var unchanged, toRead []string
	for _, rawItem := range items {
		b, _ := json.Marshal(rawItem)
		var it listItem
		if json.Unmarshal(b, &it) != nil || it.AssetID == "" {
			continue
		}
		present = append(present, it.AssetID)
		h := hashOf(rawItem)
		k, ok := known[it.AssetID]
		switch {
		case !ok:
			st.Added++
		case k.hash != h:
			st.Updated++
		default:
			unchanged = append(unchanged, it.AssetID)
			if !k.manifestOK {
				toRead = append(toRead, it.AssetID)
			}
			continue
		}
		if err := m.st.listed(ctx, suite, it, h, now); err != nil {
			return st, err
		}
		toRead = append(toRead, it.AssetID)
	}
	st.Listed = len(present)
	if st.Returned, err = m.st.seen(ctx, suite, unchanged, now); err != nil {
		return st, err
	}
	read, failed, firstErr := m.readManifests(ctx, c, suite, toRead)
	st.Read = read
	if st.Gone, err = m.st.gone(ctx, suite, present); err != nil {
		return st, err
	}
	if failed > 0 {
		st.Error = fmt.Sprintf("%d manifest(s) could not be read (tried again at the next sync): %s", failed, clip(firstErr.Error(), 200))
	}
	if st.Listed >= listLimit {
		st.Error = fmt.Sprintf("the suite listed %d assets, the most one sync takes: older ones are not indexed", st.Listed)
	}
	return st, nil
}

// readManifests reads the full manifest of each id, a few at a time, and records it.
func (m *mod) readManifests(ctx context.Context, c *suiteClient, suite string, ids []string) (read, failed int, firstErr error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	work := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range min(readWorkers, len(ids)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range work {
				err := m.readOne(ctx, c, suite, id)
				mu.Lock()
				if err != nil {
					failed++
					if firstErr == nil {
						firstErr = err
					}
				} else {
					read++
				}
				mu.Unlock()
			}
		}()
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		work <- id
	}
	close(work)
	wg.Wait()
	return read, failed, firstErr
}

func (m *mod) readOne(ctx context.Context, c *suiteClient, suite, id string) error {
	raw, err := c.call(ctx, suite+"_assets_get", map[string]any{"asset_id": id}, getTimeout)
	if err != nil {
		return err
	}
	var mf manifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return fmt.Errorf("%s: the manifest is not an object: %w", id, err)
	}
	if mf.AssetID != "" && mf.AssetID != id {
		return fmt.Errorf("%s: the suite answered with the manifest of %s", id, mf.AssetID)
	}
	return m.st.read(ctx, suite, id, mf, m.now())
}

// loop syncs at start and then every sync_minutes (read at each round; 0 stops the timer
// until the setting changes), until ctx ends.
func (m *mod) loop(ctx context.Context) {
	m.syncAll(ctx)
	for {
		var tick <-chan time.Time
		var t *time.Timer
		if mins := m.h.Config().Int("sync_minutes"); mins > 0 {
			t = time.NewTimer(time.Duration(mins) * m.minute)
			tick = t.C
		}
		select {
		case <-ctx.Done():
			if t != nil {
				t.Stop()
			}
			return
		case <-m.poke:
			if t != nil {
				t.Stop()
			}
		case <-tick:
			m.syncAll(ctx)
		}
	}
}

// indexOne brings one asset the index does not have yet into it from its suite's manifest
// (a free read), without waiting for a full sync: the Create view asks for what it just made.
// Its list hash is left empty, so the next sync reads the entry once more and settles it.
func (m *mod) indexOne(ctx context.Context, suite, id string) error {
	if !knownSuite(suite) || suiteOfID(id) != suite {
		return errNotFound
	}
	c := m.suite(suite)
	raw, err := c.call(ctx, suite+"_assets_get", map[string]any{"asset_id": id}, getTimeout)
	if err != nil {
		return err
	}
	var mf manifest
	if err := json.Unmarshal(raw, &mf); err != nil || mf.AssetID != id {
		return errNotFound
	}
	now := m.now()
	if err := m.st.listed(ctx, suite, mf.listItem, "", now); err != nil {
		return err
	}
	if err := m.st.read(ctx, suite, id, mf, now); err != nil {
		return err
	}
	m.h.Events().Publish("assets.changed", map[string]any{"added": []string{id}})
	return nil
}
