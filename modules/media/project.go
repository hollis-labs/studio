package media

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// project is what a call is recorded under: the project's slug and name ("" for none) and the
// tags (the project's and the call's own).
type project struct {
	Slug, Name string
	Tags       []string
	// Kit is the project's media Kit slug ("" for none): the Kit its image and voice calls use.
	Kit string
	// kit is the ref the call was pinned to, for the result.
	kit string
}

func (p project) into(r *Result) {
	r.Project, r.ProjectName, r.Kit = p.Slug, p.Name, p.kit
	if len(p.Tags) > 0 {
		r.Tags = p.Tags
	}
}

// projectLookup bounds a question to the projects module: a call never waits long on it.
const projectLookup = 2 * time.Second

// projectInfo is what the projects module's projects.current and projects.get answer.
type projectInfo struct {
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Tags  []string `json:"tags"`
	Kit   string   `json:"kit"`
	Found *bool    `json:"found"`
}

// askProjects runs a command of the projects module and reads its answer. The modules do not
// import each other: the answer comes back as the other module's own value, read through JSON.
func (m *mod) askProjects(ctx context.Context, id string, args map[string]any) (projectInfo, error) {
	c, cancel := context.WithTimeout(ctx, projectLookup)
	defer cancel()
	out, err := m.h.RunCommand(c, id, args)
	if err != nil {
		return projectInfo{}, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return projectInfo{}, err
	}
	var p projectInfo
	err = json.Unmarshal(b, &p)
	return p, err
}

// projectOf is the project and tags a call is recorded under. An input's project wins ("" or
// "none": no project); without one, the current project (projects.current). When the projects
// module is not there or does not answer, a call has no project (an explicit one is kept as
// given) and carries on: a project never blocks a generation. Only an explicit project the
// projects module says does not exist is refused, before anything is spent.
func (m *mod) projectOf(ctx context.Context, in map[string]any) (project, error) {
	explicit := tagsOf(in["tags"])
	var p project
	if v, ok := in["project"]; ok && v != nil {
		slug := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		if slug != "" && slug != noProject {
			p.Slug, p.Name = slug, slug
			info, err := m.askProjects(ctx, "projects.get", map[string]any{"slug": slug})
			switch {
			case err != nil:
				m.h.Log().Info("media: the project could not be looked up; recording it as given", "project", slug, "err", err)
			case info.Found != nil && !*info.Found:
				return p, fmt.Errorf("there is no project %q (projects_list names them; pass project \"\" for none). Nothing was run", slug)
			default:
				p.Name = or(info.Name, slug)
				p.Tags, p.Kit = info.Tags, info.Kit
			}
		}
	} else if info, err := m.askProjects(ctx, "projects.current", nil); err == nil && info.Slug != "" {
		p = project{Slug: info.Slug, Name: or(info.Name, info.Slug), Tags: info.Tags, Kit: info.Kit}
	}
	p.Tags = union(p.Tags, explicit)
	return p, nil
}

// tagsOf reads a call's tags: a list of strings, or one string of comma-separated tags.
func tagsOf(v any) []string {
	var raw []string
	switch x := v.(type) {
	case string:
		raw = strings.Split(x, ",")
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				raw = append(raw, s)
			}
		}
	case []string:
		raw = x
	}
	return union(nil, raw)
}

// maxTags bounds the tags a call records.
const maxTags = 20

// union is a's tags then b's, each made a tag and kept once, in order.
func union(a, b []string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, s := range append(append([]string{}, a...), b...) {
		t := normTag(s)
		if t == "" || seen[t] || len(out) >= maxTags {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// normTag makes a tag: lower case letters and digits, any run of anything else one dash,
// at most 40 characters. The projects module makes its tags the same way.
func normTag(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			if b.Len() >= 40 {
				break
			}
			continue
		}
		dash = true
	}
	return b.String()
}
