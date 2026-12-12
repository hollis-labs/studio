package assets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// fakeSuite is a design or audio suite over MCP (streamable HTTP) on a test server, with
// only the two reads this module makes: <prefix>_assets_list and <prefix>_assets_get. It
// keeps manifests in memory and counts every call. Nothing leaves the process.
type fakeSuite struct {
	prefix string
	srv    *httptest.Server
	gate   suiteauthtest.Gate // the suite's Warden check: records each request's Authorization

	mu        sync.Mutex
	manifests map[string]map[string]any
	calls     map[string]int
	gets      map[string]int // asset id -> times read
	down      bool           // answer every request with 503
}

// listKeys are the fields each suite's listing gives (shared-services at 4d344fe).
var listKeys = map[string][]string{
	"design": {"asset_id", "created_at", "kind", "format", "width", "height", "provider", "model", "prompt", "file", "parents"},
	"audio":  {"asset_id", "created_at", "kind", "format", "duration_s", "provider", "model", "tool", "prompt", "parents", "file"},
}

func newFakeSuite(t *testing.T, prefix string) *fakeSuite {
	t.Helper()
	f := &fakeSuite{prefix: prefix, manifests: map[string]map[string]any{}, calls: map[string]int{}, gets: map[string]int{}}
	s := mcp.NewServer(&mcp.Implementation{Name: prefix + "-suite", Version: "test"}, nil)
	schema := json.RawMessage(`{"type":"object","additionalProperties":true}`)
	add := func(name string, fn func(map[string]any) (any, string)) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: schema}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var a map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &a)
			f.mu.Lock()
			f.calls[name]++
			f.mu.Unlock()
			out, errText := fn(a)
			if errText != "" {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: errText}}}, nil
			}
			b, _ := json.Marshal(out)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	add(prefix+"_assets_list", func(a map[string]any) (any, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		limit := 30
		if l, ok := a["limit"].(float64); ok {
			limit = int(l)
		}
		var all []map[string]any
		for _, m := range f.manifests {
			item := map[string]any{}
			for _, k := range listKeys[prefix] {
				item[k] = m[k]
			}
			all = append(all, item)
		}
		sort.Slice(all, func(i, j int) bool { return all[i]["created_at"].(string) > all[j]["created_at"].(string) })
		if len(all) > limit {
			all = all[:limit]
		}
		return map[string]any{"count": len(all), "assets": all}, ""
	})
	add(prefix+"_assets_get", func(a map[string]any) (any, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id, _ := a["asset_id"].(string)
		m, ok := f.manifests[id]
		if !ok {
			return nil, "unknown asset: " + id
		}
		f.gets[id]++
		return m, ""
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	f.srv = httptest.NewServer(f.gate.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		down := f.down
		f.mu.Unlock()
		if down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	})))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSuite) put(m map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.manifests[m["asset_id"].(string)] = m
}

func (f *fakeSuite) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.manifests, id)
}

func (f *fakeSuite) edit(id string, fn func(m map[string]any)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.manifests[id])
}

func (f *fakeSuite) setDown(v bool) {
	f.mu.Lock()
	f.down = v
	f.mu.Unlock()
}

func (f *fakeSuite) count(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[tool]
}

func (f *fakeSuite) getsOf(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets[id]
}

func (f *fakeSuite) totalGets() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[f.prefix+"_assets_get"]
}
