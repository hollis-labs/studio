package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hollis-labs/surface/module"
)

// Media Kits: a project's versioned style bible, owned by the design suite (design_kit_* tools;
// shared-services design-suite/docs/KIT.md). Studio never writes a Kit and keeps nothing of one
// but its slug (on the project, in the projects module) and the ref a call was pinned to
// (slug@n, on the ledger row). A call whose project has a Kit (or that names one) resolves it
// once with design_kit_get (a free read), sends kit=slug@n so the estimate and the run use the
// same version, and fills the defaults the suite would fill (image_defaults; voice_cast for a
// character) into the call's arguments, so the pre-call estimate prices what will run.

// kitLookup bounds a Kit read made before a call (design_kit_get, design_kit_list).
const kitLookup = 15 * time.Second

// kitRefRe is a Kit as a call may name it: slug or slug@n (the suite's own rule for slugs).
var kitRefRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}(@[0-9]{1,9})?$`)

// kitDoc is a Kit version as design_kit_get returns it, as far as this module reads it.
type kitDoc struct {
	Slug          string         `json:"slug"`
	Version       int            `json:"version"`
	Title         string         `json:"title"`
	Archived      bool           `json:"archived"`
	ImageDefaults map[string]any `json:"image_defaults"`
	Identities    []struct {
		ID    string `json:"id"`
		Kind  string `json:"kind"`
		Title string `json:"title"`
	} `json:"identities"`
	Style struct {
		DefaultVariant string `json:"default_variant"`
		Variants       []struct {
			ID string `json:"id"`
		} `json:"variants"`
	} `json:"style"`
	FramingGuides []struct {
		ID     string `json:"id"`
		Aspect string `json:"aspect"`
	} `json:"framing_guides"`
	VoiceCast []KitVoice `json:"voice_cast"`
}

type KitVoice struct {
	ID       string         `json:"id"`
	Provider string         `json:"provider"`
	Voice    string         `json:"voice"`
	Model    string         `json:"model,omitempty"`
	Settings map[string]any `json:"settings,omitempty"`
}

// resolvedKit is design_kit_get's answer: the pinned ref and the version.
type resolvedKit struct {
	Ref      string `json:"ref"`
	Kit      kitDoc `json:"kit"`
	Versions []int  `json:"versions"`
	Picks    []any  `json:"picks"`
}

// kitGet reads a Kit (slug: its current version; slug@n: that one) from the design suite.
func (m *mod) kitGet(ctx context.Context, ref string, picks int) (resolvedKit, error) {
	if !kitRefRe.MatchString(ref) {
		return resolvedKit{}, fmt.Errorf("%q is not a Kit: a slug (lower case letters, digits, dashes) or slug@n", ref)
	}
	c, cancel := context.WithTimeout(ctx, kitLookup)
	defer cancel()
	b, err := m.suite(suiteDesign).call(c, "design_kit_get", map[string]any{"slug": ref, "picks": picks})
	if err != nil {
		return resolvedKit{}, err
	}
	var k resolvedKit
	if err := json.Unmarshal(b, &k); err != nil {
		return resolvedKit{}, fmt.Errorf("design_kit_get answered with something unreadable: %w", err)
	}
	if k.Ref == "" || k.Kit.Slug == "" || k.Kit.Version <= 0 {
		return resolvedKit{}, errors.New("design_kit_get answered without a ref and version")
	}
	return k, nil
}

// kitList is design_kit_list's kits (the store's home path is left out).
func (m *mod) kitList(ctx context.Context, archived bool) ([]map[string]any, error) {
	c, cancel := context.WithTimeout(ctx, kitLookup)
	defer cancel()
	b, err := m.suite(suiteDesign).call(c, "design_kit_list", map[string]any{"include_archived": archived})
	if err != nil {
		return nil, err
	}
	var out struct {
		Kits []map[string]any `json:"kits"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("design_kit_list answered with something unreadable: %w", err)
	}
	if out.Kits == nil {
		out.Kits = []map[string]any{}
	}
	return out.Kits, nil
}

// KitSummary is a Kit as Studio shows it (the Project view, Create, projects_get): what a call
// can name, never the Kit's text. Nothing of it is stored.
type KitSummary struct {
	Ref            string         `json:"ref"`
	Slug           string         `json:"slug"`
	Version        int            `json:"version"`
	Title          string         `json:"title"`
	Archived       bool           `json:"archived"`
	Versions       []int          `json:"versions"`
	Identities     []KitIdentity  `json:"identities"`
	Variants       []string       `json:"variants"`
	DefaultVariant string         `json:"default_variant,omitempty"`
	Framing        []string       `json:"framing"`
	VoiceCast      []KitVoice     `json:"voice_cast"`
	ImageDefaults  map[string]any `json:"image_defaults,omitempty"`
}

// KitIdentity is one identity a call can name.
type KitIdentity struct {
	ID    string `json:"id"`
	Kind  string `json:"kind,omitempty"`
	Title string `json:"title,omitempty"`
}

func (k resolvedKit) summary() KitSummary {
	s := KitSummary{Ref: k.Ref, Slug: k.Kit.Slug, Version: k.Kit.Version, Title: k.Kit.Title, Archived: k.Kit.Archived,
		Versions: k.Versions, Identities: []KitIdentity{}, Variants: []string{}, Framing: []string{}, VoiceCast: []KitVoice{},
		DefaultVariant: k.Kit.Style.DefaultVariant, ImageDefaults: k.Kit.ImageDefaults}
	if s.Versions == nil {
		s.Versions = []int{}
	}
	for _, i := range k.Kit.Identities {
		s.Identities = append(s.Identities, KitIdentity{ID: i.ID, Kind: i.Kind, Title: i.Title})
	}
	for _, v := range k.Kit.Style.Variants {
		s.Variants = append(s.Variants, v.ID)
	}
	for _, g := range k.Kit.FramingGuides {
		s.Framing = append(s.Framing, g.ID)
	}
	for _, v := range k.Kit.VoiceCast {
		s.VoiceCast = append(s.VoiceCast, KitVoice{ID: v.ID, Provider: v.Provider, Voice: v.Voice, Model: v.Model})
	}
	return s
}

// kitCommands are for the projects module (validate a project's Kit, show it) and the pages.
func (m *mod) kitCommands() []module.Command {
	return []module.Command{
		{
			ID: "media.kits", Title: "Media: the design suite's Kits", Section: "Media", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				archived, _ := args["include_archived"].(bool)
				kits, err := m.kitList(ctx, archived)
				if err != nil {
					return nil, err
				}
				return map[string]any{"kits": kits}, nil
			},
		},
		{
			ID: "media.kit_get", Title: "Media: a Kit", Section: "Media", Hidden: true,
			Run: func(ctx context.Context, _ module.Host, args map[string]any) (any, error) {
				k, err := m.kitGet(ctx, strings.ToLower(str(args, "slug")), 0)
				if err != nil {
					return nil, err
				}
				return k.summary(), nil
			},
		},
	}
}

// The tool inputs a Kit call may name, by how the spec uses a Kit.
const (
	kitImage = "image" // design_generate: identity, variant, framing
	kitEdit  = "edit"  // design_edit, op edit only
	kitVoice = "voice" // audio_tts: character
)

var kitNames = map[string][]string{kitImage: {"identity", "variant", "framing"}, kitEdit: {"identity", "variant", "framing"}, kitVoice: {"character"}}

// imageDefaultKeys are the image_defaults a Kit fills, per suite tool: design_edit takes no
// size or seed.
var imageDefaultKeys = map[string][]string{kitImage: {"provider", "model", "size", "quality", "seed"}, kitEdit: {"provider", "model", "quality"}}

// ttsSettings are the voice_cast settings audio_tts reads (audio-suite kit.TTS_SETTINGS).
var ttsSettings = []string{"speed", "instructions", "lang", "stability", "style"}

func empty(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

// applyKit resolves the Kit a call uses (the input's kit; absent, the project's; "" or "none":
// none) and puts it into args: kit=slug@n, the ids the caller named, and the defaults the
// suite would fill (explicit arguments win, as in the suite). It returns the pinned ref, ""
// when the call uses no Kit. A Kit that cannot be read refuses the call: it is never dropped.
func (m *mod) applyKit(ctx context.Context, sp spec, in, args map[string]any, proj project) (string, error) {
	if sp.kit == "" {
		return "", nil
	}
	ref, explicit := proj.Kit, false
	if v, ok := in["kit"]; ok && v != nil {
		explicit = true
		ref = strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if ref == noProject {
			ref = ""
		}
	}
	names := kitNames[sp.kit]
	given := map[string]string{}
	var named []string
	for _, k := range names {
		if s := str(in, k); s != "" {
			given[k] = s
			named = append(named, k)
		}
	}
	if sp.kit == kitEdit && str(in, "op") != "edit" {
		if (explicit && ref != "") || len(named) > 0 {
			return "", errors.New("kit, identity, variant and framing apply to op edit only (remove_bg and upscale are local). Nothing was run")
		}
		return "", nil // a local op: the project's Kit has nothing to say
	}
	if ref == "" {
		if len(named) > 0 {
			return "", fmt.Errorf("%s needs a Kit, and the call has none (its project has no Kit; pass kit). Nothing was run", strings.Join(named, " and "))
		}
		return "", nil
	}
	k, err := m.kitGet(ctx, ref, 0)
	if err != nil {
		return "", fmt.Errorf("the Kit %q could not be read from the design suite (%v). Nothing was run; pass kit \"none\" to make the call without a Kit", ref, err)
	}
	doc := k.Kit
	switch sp.kit {
	case kitImage, kitEdit:
		if id := given["identity"]; id != "" && !slices.Contains(k.summaryIDs("identity"), id) {
			return "", fmt.Errorf("the Kit %s has no identity %q (it has: %s). Nothing was run", k.Ref, id, strings.Join(k.summaryIDs("identity"), ", "))
		}
		if id := given["variant"]; id != "" && !slices.Contains(k.summaryIDs("variant"), id) {
			return "", fmt.Errorf("the Kit %s has no style variant %q (it has: %s). Nothing was run", k.Ref, id, strings.Join(k.summaryIDs("variant"), ", "))
		}
		if id := given["framing"]; id != "" && !slices.Contains(k.summaryIDs("framing"), id) {
			return "", fmt.Errorf("the Kit %s has no framing guide %q (it has: %s). Nothing was run", k.Ref, id, strings.Join(k.summaryIDs("framing"), ", "))
		}
		for _, key := range imageDefaultKeys[sp.kit] {
			if v, ok := doc.ImageDefaults[key]; ok && !empty(v) && empty(args[key]) {
				args[key] = v
			}
		}
	case kitVoice:
		if c := given["character"]; c != "" {
			i := slices.IndexFunc(doc.VoiceCast, func(v KitVoice) bool { return v.ID == c })
			if i < 0 {
				return "", fmt.Errorf("the Kit %s has no voice_cast entry %q (it has: %s). Nothing was run", k.Ref, c, strings.Join(k.summaryIDs("voice"), ", "))
			}
			cast := doc.VoiceCast[i]
			fill := map[string]any{"provider": cast.Provider, "voice": cast.Voice, "model": cast.Model}
			for _, s := range ttsSettings {
				if v, ok := cast.Settings[s]; ok && v != nil {
					fill[s] = v
				}
			}
			for key, v := range fill {
				if !empty(v) && empty(args[key]) {
					args[key] = v
				}
			}
		}
	}
	args["kit"] = k.Ref
	for key, v := range given {
		args[key] = v
	}
	return k.Ref, nil
}

// summaryIDs are the ids of one kind the Kit has.
func (k resolvedKit) summaryIDs(kind string) []string {
	s := k.summary()
	switch kind {
	case "identity":
		out := []string{}
		for _, i := range s.Identities {
			out = append(out, i.ID)
		}
		return out
	case "variant":
		return s.Variants
	case "framing":
		return s.Framing
	case "voice":
		out := []string{}
		for _, v := range s.VoiceCast {
			out = append(out, v.ID)
		}
		return out
	}
	return nil
}

// ---- the owner's pick --------------------------------------------------------------------------

// pickRequest is POST /kit_pick: the person's pick among the images one call made.
type pickRequest struct {
	CallID   string   `json:"call_id"`
	Shown    []string `json:"shown"`
	Picked   []string `json:"picked"`
	Reason   string   `json:"reason"`
	Blind    *bool    `json:"blind"`
	Identity string   `json:"identity"`
	Variant  string   `json:"variant"`
}

// pickError is a refusal of a pick, with its status.
type pickError struct {
	code int
	msg  string
}

func (e *pickError) Error() string { return e.msg }

func refuse(code int, format string, a ...any) error {
	return &pickError{code: code, msg: fmt.Sprintf(format, a...)}
}

// kitPickRoute is POST /kit_pick: the signed-in person records which of the candidates a call
// made they pick, and why, in the Kit's taste log (one design_kit_pick). It is a route for the
// page only: there is no tool or command for it, so no agent or model judge can pick, and a
// machine caller (an API key) or a delegate is refused.
func (m *mod) kitPickRoute(w http.ResponseWriter, r *http.Request) {
	var req pickRequest
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the body must be {call_id, shown, picked, reason, blind}"))
		return
	}
	out, err := m.kitPick(r.Context(), req)
	if err != nil {
		code := http.StatusUnprocessableEntity
		var pe *pickError
		if errors.As(err, &pe) {
			code = pe.code
		}
		writeErr(w, code, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// kitPick checks a pick and records it: the person, the call and its candidates, the project's
// Kit. Every refusal comes before the suite is asked.
func (m *mod) kitPick(ctx context.Context, req pickRequest) (map[string]any, error) {
	user, ok := module.UserOf(ctx)
	if !ok || !user.Person() || module.ActorOf(ctx).Delegate() {
		return nil, refuse(http.StatusForbidden, "a pick is the signed-in person's own: make it at the page (an API key, an agent or a model judge cannot pick)")
	}
	by := or(strings.TrimSpace(user.Username), or(strings.TrimSpace(user.DisplayName), user.ID))
	if by == "" {
		return nil, refuse(http.StatusForbidden, "the signed-in person has no name to record the pick under")
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, refuse(http.StatusBadRequest, "say why: a pick needs a reason")
	}
	if len([]rune(reason)) > 2000 {
		return nil, refuse(http.StatusBadRequest, "the reason is at most 2000 characters")
	}
	row, err := m.st.get(ctx, strings.TrimSpace(req.CallID))
	if err != nil {
		return nil, refuse(http.StatusNotFound, "there is no media call %q", req.CallID)
	}
	if row.Suite != suiteDesign || row.Status != StatusDone {
		return nil, refuse(http.StatusUnprocessableEntity, "a pick is among the images a finished design call made; %s is a %s %s call", row.ID, row.Status, row.Tool)
	}
	shown := req.Shown
	if len(shown) == 0 {
		shown = row.AssetIDs
	}
	seen := map[string]bool{}
	for _, id := range shown {
		if !slices.Contains(row.AssetIDs, id) {
			return nil, refuse(http.StatusBadRequest, "shown: %s is not one of the images call %s made", id, row.ID)
		}
		if seen[id] {
			return nil, refuse(http.StatusBadRequest, "shown: %s is listed twice", id)
		}
		seen[id] = true
	}
	if len(shown) < 2 {
		return nil, refuse(http.StatusUnprocessableEntity, "a pick is among two or more candidates; call %s showed %d", row.ID, len(shown))
	}
	if len(req.Picked) == 0 {
		return nil, refuse(http.StatusBadRequest, "picked: name the image or images picked")
	}
	picked := map[string]bool{}
	for _, id := range req.Picked {
		if !seen[id] || picked[id] {
			return nil, refuse(http.StatusBadRequest, "picked must be a subset of shown, each once: %s", id)
		}
		picked[id] = true
	}
	if row.Project == "" {
		return nil, refuse(http.StatusUnprocessableEntity, "call %s was made under no project: a pick goes to the project's Kit", row.ID)
	}
	info, err := m.askProjects(ctx, "projects.get", map[string]any{"slug": row.Project})
	if err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "the project %q could not be read (%v): nothing was recorded", row.Project, err)
	}
	if info.Found != nil && !*info.Found {
		return nil, refuse(http.StatusUnprocessableEntity, "there is no project %q any more: nothing was recorded", row.Project)
	}
	if info.Kit == "" {
		return nil, refuse(http.StatusUnprocessableEntity, "the project %q has no Kit: set one in Projects first. Nothing was recorded", row.Project)
	}
	// The Kit the candidates were made with (the ref pinned on the call); a call made before
	// the project had a Kit goes to the project's Kit as it is now.
	kit := or(row.Kit, info.Kit)
	blind := false
	if req.Blind != nil {
		blind = *req.Blind
	}
	args := map[string]any{"kit": kit, "shown": shown, "picked": req.Picked, "reason": reason, "by": by, "blind": blind,
		"source_ref": "studio.media.call:" + row.ID}
	pctx := map[string]any{}
	for k, v := range map[string]string{"identity": strings.TrimSpace(req.Identity), "variant": strings.TrimSpace(req.Variant), "job_id": row.JobID} {
		if v != "" {
			pctx[k] = v
		}
	}
	if len(pctx) > 0 {
		args["context"] = pctx
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), kitLookup)
	defer cancel()
	b, err := m.suite(suiteDesign).call(c, "design_kit_pick", args)
	if err != nil {
		var se *SuiteError
		if errors.As(err, &se) {
			return nil, refuse(http.StatusUnprocessableEntity, "the design suite refused the pick: %s", se.Msg)
		}
		return nil, refuse(http.StatusBadGateway, "the design suite could not record the pick: %v", err)
	}
	var line map[string]any
	if err := json.Unmarshal(b, &line); err != nil || line == nil {
		line = map[string]any{}
	}
	m.h.Events().Publish("media.kit_pick", map[string]any{"call_id": row.ID, "kit": kit})
	return map[string]any{"recorded": true, "kit": kit, "by": by, "call_id": row.ID, "pick": line}, nil
}
