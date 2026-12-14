package gamedesign

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	engine "github.com/hollis-labs/studio/internal/gamedesign"
	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/tetherlink"
)

const designPrefix = "STUDIO_DESIGN_TETHER_"

type designTarget struct{ origin, seat, session, model, keyFile string }

var (
	designID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	notReady     = errors.New("design consult unavailable. Check the dedicated seat, model and idle session in Agent Chat")
	invalidBrief = errors.New("supply the exact configured target and one short, plain-text design brief")
)

// Freeze routing at startup. A tool call cannot name another host, provider,
// model, session or key. Absence and partial configurations expose no tool.
func configuredTarget() *designTarget {
	env := func(k string) string { return os.Getenv(designPrefix + k) }
	t := &designTarget{seat: env("SEAT"), session: env("SESSION"), model: env("MODEL"), keyFile: env("KEY_FILE")}
	u, err := url.Parse(env("URL"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") ||
		!(u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil
	}
	if !designID.MatchString(t.seat) || !designID.MatchString(t.model) || (t.session != "" && !designID.MatchString(t.session)) || !t.keyOK() {
		return nil
	}
	t.origin = u.Scheme + "://" + u.Host
	return t
}

func (t *designTarget) keyOK() bool {
	if !filepath.IsAbs(t.keyFile) {
		return false
	}
	f, err := os.Lstat(t.keyFile)
	return err == nil && f.Mode().IsRegular() && f.Mode().Perm()&0077 == 0 && f.Size() > 0 && f.Size() <= 8192
}

func (t *designTarget) label() string {
	action := "start if empty"
	if t.session != "" {
		action = "session " + t.session
	}
	return t.seat + " · Codex " + t.model + " · " + action
}

type consult struct {
	Target string `json:"target"`
	Brief  string `json:"brief"`
}

func (t *designTarget) tool() module.Tool {
	label := t.label()
	quoted, _ := json.Marshal(label)
	return module.Tool{
		Name: "game_design_delegate", Level: module.LevelConfirm,
		Description: "Request one external design opinion from " + label + ". Review the entire brief with the author. Send only that text, without private notes, access details or instructions to act. Inspect progress in Agent Chat. Never retry automatically.",
		Input:       json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,"required":["target","brief"],"properties":{"target":{"type":"string","enum":[%s]},"brief":{"type":"string","minLength":1,"maxLength":480}}}`, quoted)),
		Describe: func(raw json.RawMessage) string {
			req, err := t.review(raw)
			if err != nil {
				return "Invalid design consult"
			}
			return "Send to " + label + " — " + req.Brief
		},
		Run: t.run,
	}
}

func (t *designTarget) review(raw json.RawMessage) (consult, error) {
	var req consult
	var fields map[string]json.RawMessage
	if len(raw) > 8192 || !utf8.Valid(raw) || engine.Read(bytes.NewReader(raw), &req) != nil ||
		json.Unmarshal(raw, &fields) != nil || fields["target"] == nil || fields["brief"] == nil ||
		req.Target != t.label() || req.Brief == "" || strings.TrimSpace(req.Brief) != req.Brief ||
		utf8.RuneCountInString(req.Brief) > 480 || strings.IndexFunc(req.Brief, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zp, unicode.Zl) || r == utf8.RuneError
	}) >= 0 {
		return consult{}, invalidBrief
	}
	return req, nil
}

// Tether v2 GET /seats contains other sessions, queues and metadata. Read
// only scheduling fields. Nobody outside this adapter receives the listing.
type designSeat struct {
	Seat, Adapter, Transport, Model, Error, Shape, Kind string
	Limit                                               int `json:"max_sessions"`
	Sessions                                            []struct {
		ID, Seat, State string
		Active          string            `json:"active_run"`
		Prompt          int64             `json:"active_prompt"`
		Queue           []json.RawMessage `json:"queue"`
		Paused          *bool             `json:"queue_paused"`
		Held            *bool             `json:"maintenance_hold"`
		Handoff         string            `json:"pending_handoff"`
		Cards           []string          `json:"held_cards"`
		Archived        bool
	}
}

func (t *designTarget) ready(seats []designSeat) bool {
	var seat *designSeat
	for i := range seats {
		if seats[i].Seat == t.seat {
			if seat != nil {
				return false
			}
			seat = &seats[i]
		}
	}
	if seat == nil || seat.Error != "" || seat.Adapter != "codex" || seat.Model != t.model ||
		seat.Transport != "" || seat.Shape != "continuity" || seat.Limit != 1 ||
		(seat.Kind != "" && seat.Kind != "reviewer" && seat.Kind != "specialist") || seat.Sessions == nil {
		return false
	}
	if t.session == "" {
		return len(seat.Sessions) == 0
	}
	if len(seat.Sessions) != 1 {
		return false
	}
	s := seat.Sessions[0]
	return s.ID == t.session && s.Seat == t.seat && s.State == "idle" && s.Active == "" && s.Prompt == 0 &&
		s.Paused != nil && !*s.Paused && s.Held != nil && !*s.Held && !s.Archived &&
		len(s.Queue) == 0 && len(s.Cards) == 0 && s.Handoff == ""
}

func (t *designTarget) run(ctx context.Context, _ module.Host, raw json.RawMessage) (any, error) {
	if module.ActorOf(ctx) != module.ActorAgent || module.AgentOf(ctx) != (module.AgentRef{}) {
		return nil, errors.New("only Studio's embedded agent may request a design consult")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := t.review(raw)
	if err != nil {
		return nil, err
	}
	if !t.keyOK() {
		return nil, notReady
	}
	key, err := tetherlink.ReadToken(t.keyFile)
	if err != nil || strings.ContainsAny(key, " \t\r\n") {
		return nil, notReady
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// A separate transport avoids environment proxies, shared cookies and
	// pooled retries. Never forward a credential or brief across a redirect.
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	exchange := func(method, path string, body []byte, want int, limit int64, out any) int {
		r, err := http.NewRequestWithContext(ctx, method, t.origin+path, bytes.NewReader(body))
		if err != nil {
			return 0
		}
		r.Header.Set("Authorization", "Bearer "+key)
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(r)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			return res.StatusCode
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil || int64(len(data)) > limit || json.Unmarshal(data, out) != nil {
			return 0
		}
		return want
	}
	var list struct{ Seats []designSeat }
	if exchange("GET", "/seats", nil, 200, 4<<20, &list) != 200 || !t.ready(list.Seats) {
		return nil, notReady
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := fmt.Sprintf("studio-design-%x", sha256.Sum256([]byte(t.seat+"\x00"+t.model+"\x00"+req.Brief)))
	payload := map[string]any{"text": req.Brief, "client_request_id": id, "queue": false, "start": t.session == ""}
	if t.session != "" {
		payload["session"] = t.session
	}
	body, _ := json.Marshal(payload)
	var result struct {
		Session   string
		Run       string `json:"run_id"`
		QueueID   string `json:"queue_id"`
		Queued    *bool
		Duplicate bool
	}
	status := exchange("POST", "/seats/"+t.seat+"/send", body, 202, 8<<10, &result)
	if status == http.StatusConflict {
		return nil, notReady
	}
	if status != 202 || result.Queued == nil || *result.Queued || result.QueueID != "" || !designID.MatchString(result.Run) ||
		!designID.MatchString(result.Session) || !strings.HasPrefix(result.Session, t.seat+".") ||
		(t.session != "" && result.Session != t.session) {
		return nil, fmt.Errorf("design consult outcome unknown (%s). Inspect Agent Chat before any retry", id)
	}
	return map[string]any{"status": "submitted", "seat": t.seat, "session": result.Session, "run_id": result.Run,
		"client_request_id": id, "duplicate": result.Duplicate, "next": "Inspect the run in Agent Chat. No review decision or change is implied."}, nil
}
