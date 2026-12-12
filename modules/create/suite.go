package create

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hollis-labs/studio/internal/suiteauth"
)

// The suites, by the setting that holds their endpoint.
const (
	suiteDesign = "design"
	suiteAudio  = "audio"
)

// readTimeout bounds one read from a suite.
const readTimeout = 20 * time.Second

// readTools are the only suite tools this module calls: free reads of what the suites offer.
// call refuses any other name, so no path through this module reaches a paid tool. Making
// anything goes through the media module (POST /api/m/media/run) and its spend gate.
var readTools = map[string]bool{
	"design_providers": true, "design_models": true,
	"audio_providers": true, "audio_voices": true,
}

// suiteClient reads one suite over MCP (streamable HTTP). As in the media and assets modules,
// each call opens a session, makes the one request and closes it, and the endpoint is read
// from the settings at each call.
type suiteClient struct {
	endpoint string
	http     *http.Client
	// auth adds the suite's Warden token (audience <name>-suite) to every request; nil or
	// unconfigured, none is sent.
	auth     *suiteauth.Provider
	audience string
}

func (m *mod) suite(name string) *suiteClient {
	return &suiteClient{endpoint: m.h.Config().String(name + "_url"), http: m.httpClient, auth: m.auth, audience: suiteauth.Audience(name)}
}

// SuiteError is the suite's own refusal of a read.
type SuiteError struct {
	Tool string
	Msg  string
}

func (e *SuiteError) Error() string { return e.Tool + " failed: " + e.Msg }

var errUnreachable = errors.New("the suite could not be reached")

// call runs a read tool and returns its result as JSON.
func (c *suiteClient) call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	if !readTools[tool] {
		return nil, fmt.Errorf("create: %s is not a read this module makes", tool)
	}
	if err := validEndpoint(c.endpoint); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	// The suite's Warden token, before anything is sent: a mint failure fails the call here
	// (a *suiteauth.MintError) with nothing sent.
	if _, err := c.auth.Token(ctx, c.audience); err != nil {
		return nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "studio-create", Version: "0.1.0"}, nil)
	t := &mcp.StreamableClientTransport{Endpoint: c.endpoint, HTTPClient: c.auth.Client(c.http, c.audience), DisableStandaloneSSE: true, MaxRetries: -1}
	cs, err := client.Connect(ctx, t, &mcp.ClientSessionOptions{ProtocolVersion: "2025-06-18"})
	if err != nil {
		return nil, fmt.Errorf("%w: %s", errUnreachable, clip(err.Error(), 200))
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		var rpc *jsonrpc.Error
		if errors.As(err, &rpc) {
			return nil, &SuiteError{Tool: tool, Msg: clip(rpc.Message, 300)}
		}
		return nil, fmt.Errorf("%w: %s", errUnreachable, clip(err.Error(), 200))
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	if res.IsError {
		return nil, &SuiteError{Tool: tool, Msg: clip(strings.TrimSpace(text.String()), 300)}
	}
	if res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil && string(raw) != "null" {
			return raw, nil
		}
	}
	s := strings.TrimSpace(text.String())
	if !json.Valid([]byte(s)) {
		return nil, &SuiteError{Tool: tool, Msg: "the result is not JSON: " + clip(s, 200)}
	}
	return json.RawMessage(s), nil
}

func validEndpoint(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("create: the suite endpoint %q is not an http(s) URL; set it in the Create settings", s)
	}
	return nil
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
