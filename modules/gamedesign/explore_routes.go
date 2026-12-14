package gamedesign

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
)

func registerExplore(h module.Host) {
	h.Handle("GET /blank", route(func(r *http.Request) (any, error) {
		n, err := strconv.ParseUint(r.URL.Query().Get("seed"), 10, 32)
		if err != nil {
			return nil, errors.New("choose an integer seed between 0 and 4294967295")
		}
		return engine.Blank(uint32(n))
	}))
	h.Handle("POST /explore", route(func(r *http.Request) (any, error) {
		var req struct {
			Pack  json.RawMessage  `json:"pack"`
			Edits []engine.Command `json:"edits"`
		}
		if err := engine.Read(r.Body, &req); err != nil {
			return nil, err
		}
		return engine.Explore(req.Pack, req.Edits)
	}))
}
