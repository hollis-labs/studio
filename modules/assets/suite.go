package assets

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

// The suites the index covers, by the prefix of their tools and settings.
const (
	suiteDesign = "design"
	suiteAudio  = "audio"
)

var suites = []string{suiteDesign, suiteAudio}

func knownSuite(s string) bool { return s == suiteDesign || s == suiteAudio }

// callTimeout bounds one read from a suite. A full listing reads every manifest on the
// suite's disk, so it gets longer than a single get.
const (
	listTimeout = 2 * time.Minute
	getTimeout  = 30 * time.Second
)

// suiteClient reads one suite over MCP (streamable HTTP). As in the media module, each call
// opens a session, makes the one request and closes it, and the endpoint is read from the
// settings at each call. This module only ever calls the suites' free reads
// (<suite>_assets_list and <suite>_assets_get): see readTools.
type suiteClient struct {
	endpoint string
	http     *http.Client
	// auth adds the suite's Warden token (audience <name>-suite) to every request; nil or
	// unconfigured, none is sent.
	auth     *suiteauth.Provider
	audience string
}

// readTools are the only suite tools this module calls. call refuses any other, so no path
// through the index can reach a paid tool.
var readTools = map[string]bool{
	"design_assets_list": true, "design_assets_get": true,
	"audio_assets_list": true, "audio_assets_get": true,
}

func (m *mod) suite(name string) *suiteClient {
	return &suiteClient{endpoint: m.h.Config().String(name + "_url"), http: m.httpClient, auth: m.auth, audience: suiteauth.Audience(name)}
}

// SuiteError is the suite's own refusal of a call (the tool reported an error: an unknown
// asset, bad arguments).
type SuiteError struct {
	Tool string
	Msg  string
}

func (e *SuiteError) Error() string { return e.Tool + " failed: " + e.Msg }

var errUnreachable = errors.New("the suite could not be reached")

// call runs a read tool and returns its result as JSON: the structured content when the
// server gives it, else the text content (the suites return a JSON object as text).
func (c *suiteClient) call(ctx context.Context, tool string, args map[string]any, timeout time.Duration) (json.RawMessage, error) {
	if !readTools[tool] {
		return nil, fmt.Errorf("assets: %s is not a read this module makes", tool)
	}
	if err := validEndpoint(c.endpoint); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// The suite's Warden token, before anything is sent: a mint failure fails the call here
	// (a *suiteauth.MintError) with nothing sent.
	if _, err := c.auth.Token(ctx, c.audience); err != nil {
		return nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "studio-assets", Version: "0.1.0"}, nil)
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
		return fmt.Errorf("assets: the suite endpoint %q is not an http(s) URL; set it in the Assets settings", s)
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
