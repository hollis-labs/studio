package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// The registry source of an item is read from Surface's public registry at Studio's pinned ref
// (ui.lock.json's template and ref, carried in catalogue.json): a free, public GET. Only this
// host and this path shape are ever fetched; an answer is kept for the life of the process,
// since the file at a tag does not change.
const (
	sourceHost = "raw.githubusercontent.com"
	// maxSourceBytes bounds one registry file's download.
	maxSourceBytes = 1 << 20
	// maxFileChars bounds one source file as the agent is given it.
	maxFileChars = 40000
)

var (
	itemName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	refName  = regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
)

// errSourceRefused: the URL is not one bench_source may fetch.
var errSourceRefused = errors.New("bench_source reads only https://" + sourceHost + "/hollis-labs/surface/<pinned ref>/registry/r/<item>.json")

// sourceURL is the registry URL for an item at the pinned ref, checked against the allow-list.
func (c *Catalogue) sourceURL(item string) (string, error) {
	if !itemName.MatchString(item) {
		return "", fmt.Errorf("%q is not a registry item name", item)
	}
	u := strings.NewReplacer("{ref}", c.Registry.Ref, "{name}", item).Replace(c.Registry.URL)
	if err := allowedSource(u, c.Registry.Ref); err != nil {
		return "", err
	}
	return u, nil
}

// allowedSource says whether u is a registry item file of Surface's at exactly ref, on the one
// host bench_source reads.
func allowedSource(u, ref string) error {
	if !refName.MatchString(ref) {
		return errSourceRefused
	}
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host != sourceHost || p.User != nil || p.RawQuery != "" || p.Fragment != "" ||
		p.RawPath != "" {
		return errSourceRefused
	}
	prefix := "/hollis-labs/surface/" + ref + "/registry/r/"
	name, ok := strings.CutPrefix(p.Path, prefix)
	if !ok {
		return errSourceRefused
	}
	name, ok = strings.CutSuffix(name, ".json")
	if !ok || !itemName.MatchString(name) {
		return errSourceRefused
	}
	return nil
}

// SourceFile is one file of a registry item.
type SourceFile struct {
	Path      string `json:"path"`
	Type      string `json:"type,omitempty"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Source is what bench_source returns: the registry item behind a specimen.
type Source struct {
	Item                 string       `json:"item"`
	Ref                  string       `json:"ref"`
	URL                  string       `json:"url"`
	Title                string       `json:"title,omitempty"`
	Description          string       `json:"description,omitempty"`
	Dependencies         []string     `json:"dependencies,omitempty"`
	RegistryDependencies []string     `json:"registry_dependencies,omitempty"`
	Files                []SourceFile `json:"files"`
	// InstalledAs is where Studio keeps its copy (web/src/components/ui/<file>), for reference only.
	InstalledAs []string `json:"installed_as,omitempty"`
}

// source reads an item's registry file, from the cache when it was read before.
func (m *mod) source(ctx context.Context, item string) (Source, error) {
	u, err := m.cat.sourceURL(item)
	if err != nil {
		return Source{}, err
	}
	m.mu.Lock()
	if s, ok := m.sources[item]; ok {
		m.mu.Unlock()
		return s, nil
	}
	m.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Source{}, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := m.httpClient.Do(req)
	if err != nil {
		return Source{}, fmt.Errorf("the registry could not be reached for %s: %w", item, err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return Source{}, fmt.Errorf("the registry at %s has no item %q", m.cat.Registry.Ref, item)
	case res.StatusCode != http.StatusOK:
		return Source{}, fmt.Errorf("the registry answered %s for %s", res.Status, item)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxSourceBytes+1))
	if err != nil {
		return Source{}, fmt.Errorf("reading %s from the registry: %w", item, err)
	}
	if len(body) > maxSourceBytes {
		return Source{}, fmt.Errorf("the registry file for %s is over %d bytes", item, maxSourceBytes)
	}
	var r struct {
		Name                 string   `json:"name"`
		Title                string   `json:"title"`
		Description          string   `json:"description"`
		Dependencies         []string `json:"dependencies"`
		RegistryDependencies []string `json:"registryDependencies"`
		Files                []struct {
			Path    string `json:"path"`
			Type    string `json:"type"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return Source{}, fmt.Errorf("the registry file for %s is not a registry item: %w", item, err)
	}
	if r.Name != item || len(r.Files) == 0 {
		return Source{}, fmt.Errorf("the registry file for %s is not that item's (name %q, %d files)", item, r.Name, len(r.Files))
	}
	s := Source{Item: item, Ref: m.cat.Registry.Ref, URL: u, Title: r.Title, Description: r.Description,
		Dependencies: r.Dependencies, RegistryDependencies: r.RegistryDependencies, Files: []SourceFile{}}
	for _, f := range r.Files {
		sf := SourceFile{Path: f.Path, Type: f.Type, Content: f.Content}
		if len(sf.Content) > maxFileChars {
			sf.Content, sf.Truncated = sf.Content[:maxFileChars], true
		}
		s.Files = append(s.Files, sf)
		if base := f.Path[strings.LastIndex(f.Path, "/")+1:]; f.Type == "registry:ui" {
			s.InstalledAs = append(s.InstalledAs, "web/src/components/ui/"+base)
		}
	}
	m.mu.Lock()
	m.sources[item] = s
	m.mu.Unlock()
	return s, nil
}

// noRedirects: a registry answer that redirects is not followed (it is reported as its status).
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
