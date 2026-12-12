package projects

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// withKits makes the media module's Kit commands answer as the design suite would through
// it: media.kits lists kits (design_kit_list), media.kit_get reads one. It counts the asks.
func (r *rig) withKits(kits ...map[string]any) *int {
	asked := 0
	r.h.OnCommand("media.kits", func(_ context.Context, args map[string]any) (any, error) {
		asked++
		if args["include_archived"] != true {
			r.t.Errorf("media.kits asked without archived ones: %v", args)
		}
		return map[string]any{"kits": kits}, nil
	})
	r.h.OnCommand("media.kit_get", func(_ context.Context, args map[string]any) (any, error) {
		for _, k := range kits {
			if k["slug"] == args["slug"] {
				return map[string]any{"ref": "glitch-kit@3", "slug": k["slug"], "version": 3, "title": k["title"], "versions": []int{1, 2, 3},
					"identities": []any{map[string]any{"id": "pixel", "kind": "mascot"}}, "variants": []string{"crt", "clean"},
					"voice_cast": []any{map[string]any{"id": "host", "provider": "elevenlabs", "voice": "v_host"}}}, nil
			}
		}
		return nil, errors.New("design_kit_get failed: unknown kit")
	})
	return &asked
}

var (
	glitchKit   = map[string]any{"slug": "glitch-kit", "version": 3, "title": "Glitch / Channel 404", "archived": false}
	oldKit      = map[string]any{"slug": "old-kit", "version": 1, "title": "Old", "archived": true}
	brokenKit   = map[string]any{"slug": "broken-kit", "error": "kit broken-kit@2 has unknown schema 7"}
	glitchInput = `{"name":"Glitch","slug":"glitch"}`
)

func TestProjectKitIsCheckedAgainstTheDesignSuite(t *testing.T) {
	r := start(t)
	asked := r.withKits(glitchKit, oldKit, brokenKit)
	r.tool("projects_create", glitchInput)

	// A known Kit is accepted, through the tool and the route alike.
	out := r.tool("projects_update", `{"slug":"glitch","kit":"glitch-kit"}`)
	if p, _ := out.(Project); p.Kit != "glitch-kit" {
		t.Fatalf("kit not set: %+v", out)
	}
	if *asked != 1 {
		t.Fatalf("the Kit is checked once against design_kit_list, asked %d", *asked)
	}

	// Unknown, archived, unreadable or malformed: refused with a clear message, nothing changed.
	for _, c := range []struct{ kit, want string }{
		{"nope", `there is no Kit "nope" in the design suite (it has glitch-kit)`},
		{"old-kit", "is archived"},
		{"broken-kit", "cannot be read"},
		{"Bad Kit!", "named by its slug"},
		{"glitch-kit@2", "named by its slug"},
	} {
		_, err := r.h.Tool("projects_update", `{"slug":"glitch","kit":"`+c.kit+`"}`)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("kit %q: err %v, want %q", c.kit, err, c.want)
		}
	}
	if p, _ := r.m.st.get(context.Background(), "glitch"); p.Kit != "glitch-kit" {
		t.Fatalf("a refused kit changed the project: %+v", p)
	}

	// The route refuses the same way, with a 422 the page shows.
	code, body := r.h.Do("POST", "/project/glitch", `{"kit":"nope"}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `no Kit \"nope\"`) {
		t.Fatalf("route: %d %s", code, body)
	}

	// "" clears it without asking the suite.
	before := *asked
	code, body = r.h.Do("POST", "/project/glitch", `{"kit":""}`)
	if code != http.StatusOK || !strings.Contains(body, `"kit":""`) || *asked != before {
		t.Fatalf("clear: %d %s (asked %d)", code, body, *asked-before)
	}
	// Other changes do not touch the Kit or ask about it.
	r.tool("projects_update", `{"slug":"glitch","kit":"glitch-kit"}`)
	before = *asked
	r.tool("projects_update", `{"slug":"glitch","description":"the series"}`)
	if p, _ := r.m.st.get(context.Background(), "glitch"); p.Kit != "glitch-kit" || *asked != before {
		t.Fatalf("a description change touched the Kit: %+v", p)
	}
}

func TestKitCannotBeSetWhenTheSuiteCannotBeAsked(t *testing.T) {
	r := start(t) // no media.kits: moduletest answers "no command"
	r.tool("projects_create", glitchInput)
	_, err := r.h.Tool("projects_update", `{"slug":"glitch","kit":"glitch-kit"}`)
	if err == nil || !strings.Contains(err.Error(), "could not be checked") {
		t.Fatalf("err %v", err)
	}
	// Clearing needs no check.
	if _, err := r.h.Tool("projects_update", `{"slug":"glitch","kit":"none"}`); err != nil {
		t.Fatal(err)
	}
}

// projects.current and projects.get carry the Kit for the media module; the detail shows the
// Kit's current version from the design suite, and says so when it cannot be read.
func TestKitIsInTheCommandsAndTheDetail(t *testing.T) {
	r := start(t)
	r.withKits(glitchKit)
	r.withMedia()
	r.tool("projects_create", glitchInput)
	r.tool("projects_update", `{"slug":"glitch","kit":"glitch-kit"}`)
	r.tool("projects_activate", `{"slug":"glitch"}`)
	cur, err := r.h.RunCommand(context.Background(), "projects.current", nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := cur.(*Brief); b == nil || b.Kit != "glitch-kit" {
		t.Fatalf("projects.current: %+v", cur)
	}
	got, err := r.h.RunCommand(context.Background(), "projects.get", map[string]any{"slug": "glitch"})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := got.(map[string]any); g["kit"] != "glitch-kit" {
		t.Fatalf("projects.get: %+v", got)
	}
	var d Detail
	asJSON(t, r.tool("projects_get", `{"slug":"glitch"}`), &d)
	if d.Kit != "glitch-kit" || d.KitInfo == nil || d.KitInfo.Ref != "glitch-kit@3" || d.KitInfo.Version != 3 || d.KitInfo.Title != "Glitch / Channel 404" ||
		d.KitInfo.Identities[0].ID != "pixel" || d.KitInfo.VoiceCast[0].ID != "host" || d.KitNote != "" {
		t.Fatalf("detail: %+v %+v", d.Project, d.KitInfo)
	}
	around, err := r.m.around(context.Background(), r.h)
	if err != nil || !strings.Contains(around, "Its media Kit is glitch-kit") {
		t.Fatalf("around: %q %v", around, err)
	}
	code, body := r.h.Do("GET", "/kits", "")
	if code != http.StatusOK || !strings.Contains(body, `"slug":"glitch-kit"`) {
		t.Fatalf("GET /kits %d %s", code, body)
	}

	// The Kit gone from the suite: the project keeps its slug and the detail says why it shows no more.
	r.h.OnCommand("media.kit_get", func(context.Context, map[string]any) (any, error) {
		return nil, errors.New("the suite could not be reached")
	})
	d = Detail{}
	asJSON(t, r.tool("projects_get", `{"slug":"glitch"}`), &d)
	if d.KitInfo != nil || !strings.Contains(d.KitNote, "could not be read") || d.Kit != "glitch-kit" {
		t.Fatalf("unreadable Kit: %+v %q", d.KitInfo, d.KitNote)
	}
}
