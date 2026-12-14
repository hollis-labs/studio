package gamedesign

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"
)

const (
	idleSession = `{"id":"consult.test","seat":"consult","state":"idle","queue":[],"queue_paused":false,"maintenance_hold":false}`
	idleSeat    = `{"seat":"consult","shape":"continuity","max_sessions":1,"adapter":"codex","model":"test-model","sessions":[` + idleSession + `]}`
	testBrief   = "Compare the counter and table layouts."
)

func consultHost(t *testing.T, session string, handler http.HandlerFunc) (*moduletest.Host, string) {
	t.Helper()
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	path := filepath.Join(t.TempDir(), "test.key")
	if err := os.WriteFile(path, []byte("fixture-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"URL": host.URL, "KEY_FILE": path, "SEAT": "consult", "SESSION": session, "MODEL": "test-model"} {
		t.Setenv(designPrefix+k, v)
	}
	m := New().(*mod)
	if m.target == nil {
		t.Fatal("fixture target not configured")
	}
	h := moduletest.Start(t, m)
	input, _ := json.Marshal(consult{Target: m.target.label(), Brief: testBrief})
	return h, string(input)
}

func TestConsultDisabledWithoutExplicitRoute(t *testing.T) {
	for _, k := range []string{"URL", "KEY_FILE", "SEAT", "SESSION", "MODEL"} {
		t.Setenv(designPrefix+k, "")
	}
	absent := func() {
		for _, tool := range New().Manifest().Tools {
			if tool.Name == "game_design_delegate" {
				t.Fatal("consult exposed without a safe configuration")
			}
		}
	}
	absent()
	consultHost(t, "", func(http.ResponseWriter, *http.Request) { t.Error("configuration must not connect") })
	t.Setenv(designPrefix+"MODEL", "")
	absent()
	t.Setenv(designPrefix+"MODEL", "test-model")
	for _, url := range []string{"http://example.invalid", "http://127.0.0.1:90/other", "https://test@host.invalid", "https://example.invalid?seats=1"} {
		t.Setenv(designPrefix+"URL", url)
		absent()
	}
}

func TestConsultNeedsEmbeddedActorAndReviewedBrief(t *testing.T) {
	h, raw := consultHost(t, "", func(http.ResponseWriter, *http.Request) { t.Error("invalid consult reached the host") })
	for _, actor := range []module.Actor{"", module.ActorOwner, module.ActorReflex, module.ActorOutside} {
		if _, err := h.ToolAs(actor, "game_design_delegate", raw); err == nil {
			t.Errorf("accepted actor %q", actor)
		}
	}
	for _, bad := range []string{strings.Replace(raw, "consult", "another", 1), strings.Replace(raw, testBrief, " ", 1),
		strings.Replace(raw, testBrief, strings.Repeat("x", 481), 1), strings.TrimSuffix(raw, "}") + `,"session":"unsafe"}`} {
		if _, err := h.ToolAs(module.ActorAgent, "game_design_delegate", bad); err == nil {
			t.Fatal("accepted invalid consult")
		}
	}
	for _, tool := range h.Manifest().Tools {
		if tool.Name != "game_design_delegate" {
			continue
		}
		label := tool.Describe(json.RawMessage(raw))
		if tool.Level != module.LevelConfirm || !strings.Contains(label, testBrief) || !strings.Contains(label, "consult · Codex test-model") {
			t.Fatal("approval lacks target or text")
		}
		ctx := module.WithAgent(module.WithActor(context.Background(), module.ActorAgent), module.AgentRef{Name: "external"})
		if _, err := tool.Run(ctx, h, json.RawMessage(raw)); err == nil {
			t.Fatal("external agent was accepted")
		}
	}
}

func TestConsultRejectsWrongSeatOrBusySession(t *testing.T) {
	for name, body := range map[string]string{
		"provider":          strings.Replace(idleSeat, "codex", "other", 1),
		"model":             strings.Replace(idleSeat, "test-model", "other", 1),
		"terminal":          strings.Replace(idleSeat, `"seat"`, `"transport":"terminal","seat"`, 1),
		"duplicate seat":    idleSeat + "," + idleSeat,
		"busy":              strings.Replace(idleSeat, "idle", "running", 1),
		"maintenance":       strings.Replace(idleSeat, `"maintenance_hold":false`, `"maintenance_hold":true`, 1),
		"queued":            strings.Replace(idleSeat, `"queue":[]`, `"queue":[{}]`, 1),
		"unavailable":       strings.Replace(idleSeat, idleSession, "", 1),
		"multiple sessions": strings.Replace(idleSeat, idleSession, idleSession+","+idleSession, 1),
		"wrong session":     strings.Replace(idleSeat, "consult.test", "consult.other", 1),
	} {
		t.Run(name, func(t *testing.T) {
			h, input := consultHost(t, "consult.test", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("unexpected submission")
				}
				fmt.Fprintf(w, `{"seats":[%s]}`, body)
			})
			if _, err := h.ToolAs(module.ActorAgent, "game_design_delegate", input); err == nil {
				t.Fatal("seat preflight passed")
			}
		})
	}
}

func TestConsultReceiptAndUnknownDispatch(t *testing.T) {
	for _, mode := range []string{"pinned", "launch", "unknown", "redirect", "conflict", "no latest"} {
		t.Run(mode, func(t *testing.T) {
			session, seat := "consult.test", idleSeat
			if mode == "launch" {
				session = ""
				seat = strings.Replace(seat, idleSession, "", 1)
			}
			if mode == "no latest" {
				session = ""
			}
			h, raw := consultHost(t, session, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture-only" {
					t.Error("missing test auth")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /seats":
					fmt.Fprintf(w, `{"seats":[%s]}`, seat)
				case "POST /seats/consult/send":
					if mode == "no latest" {
						t.Error("selected an unpinned session")
					}
					var payload map[string]any
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Error(err)
					}
					key, _ := payload["client_request_id"].(string)
					if payload["queue"] != false || payload["text"] != testBrief || payload["start"] != (session == "") || !strings.HasPrefix(key, "studio-design-") {
						t.Error("unsafe send parameters")
					}
					if (session == "" && payload["session"] != nil) || (session != "" && payload["session"] != session) {
						t.Error("unexpected session target")
					}
					for k := range payload {
						switch k {
						case "text", "queue", "start", "session", "client_request_id":
						default:
							t.Error("unexpected context")
						}
					}
					switch mode {
					case "unknown":
						http.Error(w, "do-not-echo", 500)
					case "redirect":
						http.Redirect(w, r, "/elsewhere", 307)
					case "conflict":
						http.Error(w, "do-not-echo", 409)
					default:
						w.WriteHeader(202)
						fmt.Fprint(w, `{"session":"consult.test","run_id":"r_123","queued":false,"details":"do-not-echo"}`)
					}
				default:
					t.Error("unexpected route")
				}
			})
			out, err := h.ToolAs(module.ActorAgent, "game_design_delegate", raw)
			switch mode {
			case "launch", "pinned":
				if err != nil {
					t.Fatal(err)
				}
				receipt := out.(map[string]any)
				if receipt["run_id"] != "r_123" || receipt["status"] != "submitted" || strings.Contains(fmt.Sprint(receipt), "do-not-echo") {
					t.Fatal("unsafe receipt")
				}
			case "unknown", "redirect":
				if err == nil || !strings.Contains(err.Error(), "unknown") || strings.Contains(err.Error(), "do-not-echo") {
					t.Fatal("outcome must be uncertain without upstream details")
				}
			default:
				if err == nil || strings.Contains(err.Error(), "do-not-echo") {
					t.Fatal("expected sanitized refusal")
				}
			}
		})
	}
}
