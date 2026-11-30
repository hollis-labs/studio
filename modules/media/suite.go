package media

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
)

// The suites, by the setting that holds their endpoint.
const (
	suiteDesign = "design"
	suiteAudio  = "audio"
)

const (
	// estimateTimeout bounds a read made only to estimate (design_models).
	estimateTimeout = 15 * time.Second
	// callTimeout bounds one request to a suite (a submit, or one job poll of up to a minute).
	callTimeout = 3 * time.Minute
)

// suiteClient calls one suite's tools over MCP (streamable HTTP). Each call opens a session,
// makes the one request and closes it: the suites are local and stateless, and the endpoint
// is read from the settings at each call, so a change to it takes effect at once.
type suiteClient struct {
	endpoint string
	http     *http.Client
}

// suite is the client for a suite at the endpoint its setting names now.
func (m *mod) suite(name string) *suiteClient {
	return &suiteClient{endpoint: m.h.Config().String(name + "_url"), http: m.httpClient}
}

// SuiteError is the suite's own refusal or failure of a call (the tool reported an error).
type SuiteError struct {
	Tool string
	Msg  string
}

func (e *SuiteError) Error() string { return e.Tool + " failed: " + e.Msg }

// errUnreachable wraps a failure to reach the suite at all.
var errUnreachable = errors.New("the suite could not be reached")

// call runs a tool and returns its result as JSON: the structured content when the server
// gives it, else the text content (the suites return a JSON object as text).
func (c *suiteClient) call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	if err := validEndpoint(c.endpoint); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "studio-media", Version: "0.1.0"}, nil)
	t := &mcp.StreamableClientTransport{Endpoint: c.endpoint, HTTPClient: c.http, DisableStandaloneSSE: true,
		MaxRetries: -1} // a paid submit is never sent twice
	cs, err := client.Connect(ctx, t, &mcp.ClientSessionOptions{ProtocolVersion: "2025-06-18"})
	if err != nil {
		return nil, fmt.Errorf("%w: %s", errUnreachable, clip(err.Error(), 200))
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		var rpc *jsonrpc.Error
		if errors.As(err, &rpc) { // the suite answered with a protocol error (unknown tool, bad arguments)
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
		return fmt.Errorf("media: the suite endpoint %q is not an http(s) URL; set it in the Media settings", s)
	}
	return nil
}
