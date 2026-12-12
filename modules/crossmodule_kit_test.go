package modules_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hollis-labs/studio/modules/media"
	"github.com/hollis-labs/studio/modules/projects"
	"github.com/hollis-labs/surface/module/moduletest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// kitSuite is a design suite with one Kit that answers the Kit reads and design_generate (a
// job that is never polled to the end here) and records what it was sent.
func kitSuite(t *testing.T) (url string, sent func(tool string) []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	got := map[string][]map[string]any{}
	s := mcp.NewServer(&mcp.Implementation{Name: "design-suite", Version: "test"}, nil)
	schema := json.RawMessage(`{"type":"object","additionalProperties":true}`)
	add := func(name string, out any) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: schema}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var a map[string]any
			_ = json.Unmarshal(req.Params.Arguments, &a)
			mu.Lock()
			got[name] = append(got[name], a)
			mu.Unlock()
			b, _ := json.Marshal(out)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
	}
	kit := map[string]any{"schema": 1, "slug": "glitch-kit", "version": 2, "title": "Glitch", "image_defaults": map[string]any{"provider": "retro-diffusion", "model": "rd_fast__default"}}
	add("design_kit_list", map[string]any{"home": "/x", "kits": []any{map[string]any{"slug": "glitch-kit", "version": 2, "title": "Glitch"}}})
	add("design_kit_get", map[string]any{"ref": "glitch-kit@2", "kit": kit, "versions": []int{1, 2}, "picks": []any{}})
	add("design_generate", map[string]any{"job_id": "job_1", "status": "succeeded", "asset_ids": []string{"ast_1"}, "cost_usd": 0.03})
	add("design_assets_get", map[string]any{"asset_id": "ast_1"})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(srv.Close)
	return srv.URL, func(tool string) []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return got[tool]
	}
}

// The two modules through their real commands: the project's Kit is checked with media.kits,
// shown with media.kit_get, and carried by projects.current to the media call, which pins it.
func TestProjectKitThroughCommands(t *testing.T) {
	ctx := context.Background()
	pm, mm := projects.New(), media.New()
	ph, mh := moduletest.Start(t, pm), moduletest.Start(t, mm)
	for _, id := range []string{"projects.current", "projects.get"} {
		mh.OnCommand(id, func(ctx context.Context, args map[string]any) (any, error) { return ph.RunCommand(ctx, id, args) })
	}
	for _, id := range []string{"media.spend", "media.kits", "media.kit_get"} {
		ph.OnCommand(id, func(ctx context.Context, args map[string]any) (any, error) { return mh.RunCommand(ctx, id, args) })
	}
	url, sent := kitSuite(t)
	if err := mh.Settings.Set(ctx, "design_url", url); err != nil {
		t.Fatal(err)
	}
	if _, err := ph.Tool("projects_create", `{"name":"Glitch","slug":"glitch"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := ph.Tool("projects_update", `{"slug":"glitch","kit":"nope"}`); err == nil || !strings.Contains(err.Error(), `no Kit "nope"`) {
		t.Fatalf("an unknown Kit: %v", err)
	}
	if _, err := ph.Tool("projects_update", `{"slug":"glitch","kit":"glitch-kit"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := ph.Tool("projects_activate", `{"slug":"glitch"}`); err != nil {
		t.Fatal(err)
	}
	d, err := ph.Tool("projects_get", `{"slug":"glitch"}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(d)
	if !strings.Contains(string(b), `"kit":"glitch-kit"`) || !strings.Contains(string(b), `"ref":"glitch-kit@2"`) {
		t.Fatalf("detail: %s", b)
	}
	res, err := mh.Tool("media_image_generate", `{"prompt":"the ghost","wait_seconds":1}`)
	if err != nil {
		t.Fatal(err)
	}
	gen := sent("design_generate")
	if len(gen) != 1 || gen[0]["kit"] != "glitch-kit@2" || gen[0]["provider"] != "retro-diffusion" {
		t.Fatalf("design_generate was sent %v", gen)
	}
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), `"kit":"glitch-kit@2"`) || !strings.Contains(string(b), `"estimate_usd":0.03`) {
		t.Fatalf("result: %s", b)
	}
}
