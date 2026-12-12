package media

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hollis-labs/studio/internal/suiteauth/suiteauthtest"
)

// fakeSuite is a design or audio suite over MCP (streamable HTTP) on a test server: it takes
// submits, answers job and asset reads and counts every call. Nothing leaves the process.
type fakeSuite struct {
	prefix string // "design" or "audio"
	srv    *httptest.Server
	gate   suiteauthtest.Gate // the suite's Warden check: records each request's Authorization

	mu         sync.Mutex
	calls      map[string]int
	args       map[string][]map[string]any
	jobs       map[string]string // job id -> status to report
	n          int
	cost       float64 // cost_usd of a finished job
	costNote   string  // the asset manifest's cost_note
	estimate   float64 // estimated_cost_usd on submit; design_models' estimate_usd
	failSubmit string  // a submit returns this error
	failJob    string  // a job ends failed with this error
	hold       chan struct{}
	// kits are the media Kits the design suite has, by slug: the version document as
	// design_kit_get returns it (slug and version set).
	kits map[string]map[string]any
}

func newFakeSuite(t *testing.T, prefix string) *fakeSuite {
	t.Helper()
	f := &fakeSuite{prefix: prefix, calls: map[string]int{}, args: map[string][]map[string]any{}, jobs: map[string]string{},
		cost: 0.04, costNote: "OpenRouter usage.cost", estimate: 0.04}
	s := mcp.NewServer(&mcp.Implementation{Name: prefix + "-suite", Version: "test"}, nil)
	schema := json.RawMessage(`{"type":"object","additionalProperties":true}`)
	add := func(name string, fn func(map[string]any) (any, string)) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: schema}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var a map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &a)
			f.mu.Lock()
			f.calls[name]++
			f.args[name] = append(f.args[name], a)
			f.mu.Unlock()
			out, errText := fn(a)
			if errText != "" {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: errText}}}, nil
			}
			b, _ := json.Marshal(out)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	submit := func(a map[string]any) (any, string) {
		f.mu.Lock()
		hold, fail := f.hold, f.failSubmit
		f.mu.Unlock()
		if hold != nil {
			<-hold
		}
		if fail != "" {
			return nil, fail
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.n++
		id := fmt.Sprintf("job_%d", f.n)
		f.jobs[id] = "succeeded"
		if f.failJob != "" {
			f.jobs[id] = "failed"
		}
		return map[string]any{"job_id": id, "status": "queued", "estimated_cost_usd": f.estimate}, ""
	}
	for _, tool := range []string{"design_generate", "design_edit", "audio_tts", "audio_sfx", "audio_music"} {
		if len(tool) > len(prefix) && tool[:len(prefix)] == prefix {
			add(tool, submit)
		}
	}
	if prefix == "design" {
		add("design_kit_list", func(a map[string]any) (any, string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			out := []map[string]any{}
			for slug, k := range f.kits {
				archived, _ := k["archived"].(bool)
				if archived && a["include_archived"] != true {
					continue
				}
				out = append(out, map[string]any{"slug": slug, "version": k["version"], "title": k["title"], "archived": archived})
			}
			return map[string]any{"home": "/kits", "kits": out}, ""
		})
		add("design_kit_get", func(a map[string]any) (any, string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			ref, _ := a["slug"].(string)
			slug, ver, _ := strings.Cut(ref, "@")
			k, ok := f.kits[slug]
			if !ok {
				return nil, fmt.Sprintf("unknown kit %q", slug)
			}
			if ver != "" && ver != fmt.Sprint(k["version"]) {
				return nil, fmt.Sprintf("kit %s has no version %s", slug, ver)
			}
			return map[string]any{"ref": fmt.Sprintf("%s@%v", slug, k["version"]), "kit": k, "versions": []int{1, 2, 3}, "picks": []any{}}, ""
		})
		add("design_kit_pick", func(a map[string]any) (any, string) {
			return map[string]any{"v": 1, "pick_id": "pick_test", "kit": a["kit"], "shown": a["shown"], "picked": a["picked"]}, ""
		})
		add("design_vectorize", func(a map[string]any) (any, string) {
			return map[string]any{"job_id": "job_v", "asset_id": "ast_vec", "file": "x.svg", "format": "svg"}, ""
		})
		add("design_models", func(a map[string]any) (any, string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			q, _ := a["query"].(string)
			return map[string]any{"count": 1, "models": []map[string]any{{"id": q, "estimate_usd": f.estimate}}}, ""
		})
	}
	add(prefix+"_job_get", func(a map[string]any) (any, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id, _ := a["job_id"].(string)
		st, ok := f.jobs[id]
		if !ok {
			return nil, "unknown job " + id
		}
		out := map[string]any{"job_id": id, "status": st, "asset_ids": []string{}, "cost_usd": 0.0, "error": nil}
		if st == "succeeded" {
			out["asset_ids"], out["cost_usd"] = []string{"ast_" + id}, f.cost
		}
		if st == "failed" {
			out["error"] = f.failJob
		}
		return out, ""
	})
	add(prefix+"_assets_get", func(a map[string]any) (any, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return map[string]any{"asset_id": a["asset_id"], "cost_note": f.costNote, "provider": "fakeprov", "model": "fakemodel"}, ""
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	f.srv = httptest.NewServer(f.gate.Wrap(h))
	t.Cleanup(f.srv.Close)
	return f
}

// argsOf is what the suite was sent on its i-th call of tool.
func (f *fakeSuite) argsOf(tool string, i int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.args[tool]) {
		return nil
	}
	return f.args[tool][i]
}

func (f *fakeSuite) count(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[tool]
}

func (f *fakeSuite) set(fn func(f *fakeSuite)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}
