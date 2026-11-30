package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// runRoute is POST /run {tool, input}: a view's way to make the calls the agent makes (the
// Assets page's Variations), through the very same code path: the tool's own Run, so the
// estimate, the spend gate and its approval card, the suite call and the ledger all apply.
// Only this module's media_* tools run; any other name is a 400 and reaches nothing.
//
// The call runs on a context detached from the request: a page that goes away mid-call
// does not cut a paid call off into an unknown outcome; the ledger settles it as for the
// agent.
func (m *mod) runRoute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool  string          `json:"tool"`
		Input json.RawMessage `json:"input"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the body must be {tool, input}"))
		return
	}
	tool, ok := m.runnable[req.Tool]
	if !ok || !strings.HasPrefix(req.Tool, "media_") {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%q is not a media tool", req.Tool))
		return
	}
	in := req.Input
	if len(in) == 0 || string(in) == "null" {
		in = json.RawMessage(`{}`)
	}
	var obj map[string]any
	if json.Unmarshal(in, &obj) != nil || obj == nil {
		writeErr(w, http.StatusBadRequest, errors.New("input must be a JSON object"))
		return
	}
	out, err := tool.Run(context.WithoutCancel(r.Context()), m.h, in)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
