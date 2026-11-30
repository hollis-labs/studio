package assets

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// expandHome turns a leading "~" into the user's home directory.
func expandHome(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q is not an absolute path", p)
	}
	return filepath.Clean(p), nil
}

// errOutside: the file is not where the suite keeps its assets (or is not there at all).
var errOutside = errors.New("assets: the file is not inside the suite's home")

// within reports whether path is home or inside it. Both must be clean and absolute.
func within(home, path string) bool {
	rel, err := filepath.Rel(home, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// resolveFile is the real path of an indexed asset's file, after symlinks, when it is a
// regular file inside its suite's configured home (itself resolved). The path comes from the
// suite's manifest, never from a request; anything outside the home, or not there, is
// errOutside.
func (m *mod) resolveFile(a Asset) (string, error) {
	if !knownSuite(a.Suite) || a.File == "" || !filepath.IsAbs(a.File) {
		return "", errOutside
	}
	home, err := expandHome(m.h.Config().String(a.Suite + "_home"))
	if err != nil {
		return "", errOutside
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", errOutside
	}
	realFile, err := filepath.EvalSymlinks(filepath.Clean(a.File))
	if err != nil || !within(realHome, realFile) {
		return "", errOutside
	}
	fi, err := os.Stat(realFile)
	if err != nil || !fi.Mode().IsRegular() {
		return "", errOutside
	}
	return realFile, nil
}

// contentType is the asset's type: the manifest's mime, else by its extension.
func contentType(a Asset, path string) string {
	if a.MIME != "" && a.MIME != "application/octet-stream" {
		return a.MIME
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); t != "" {
		return t
	}
	return "application/octet-stream"
}

// serveFile is GET /file/{suite}/{id}: the asset's bytes, with its type and Range support
// (http.ServeContent), so audio and video seek. The id is looked up in the index; the path
// is the manifest's, served only from inside the suite's home. Anything else is 404.
func (m *mod) serveFile(w http.ResponseWriter, r *http.Request) {
	suite, id := r.PathValue("suite"), r.PathValue("id")
	if !knownSuite(suite) {
		http.NotFound(w, r)
		return
	}
	a, err := m.st.get(r.Context(), suite, id)
	if err != nil || a.Missing {
		http.NotFound(w, r)
		return
	}
	path, err := m.resolveFile(a)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path) //nolint:gosec // path is the manifest's file, resolved and checked to be inside the suite's home
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType(a, path))
	h.Set("X-Content-Type-Options", "nosniff")
	// An SVG opened on its own must not run script on the app's origin.
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; media-src 'self'; sandbox")
	h.Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// openInViewer opens an asset's file in the Viewer.
//
// INTERIM, until Surface ships declared places: the Viewer opens a file in one of Files'
// places (its ref is viewer:<place>:<path>), and the only place Studio can count on is
// Files' default "home" (the user's home directory). So the asset's file, checked to be in
// its suite's home as for serving, is opened as a path relative to the user's home with
// the viewer.open command; a file outside the home is refused with a clear error. When the
// module can declare a place of its own (the suite's assets directory), this becomes
// viewer.open with that place and the path inside it, and the home lookup goes.
func (m *mod) openInViewer(ctx context.Context, a Asset) (map[string]any, error) {
	real, err := m.resolveFile(a)
	if err != nil {
		return nil, fmt.Errorf("the file of %s is not available to open (not on this host, or outside the %s suite's home)", a.ID, a.Suite)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("there is no home directory to open %s from: %w", a.ID, err)
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		realHome = home
	}
	if !within(realHome, real) {
		return nil, fmt.Errorf("the file of %s (%s) is outside your home directory, the only Files place the Viewer can open it from until declared places land", a.ID, real)
	}
	rel, err := filepath.Rel(realHome, real)
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	out, err := m.h.RunCommand(ctx, "viewer.open", map[string]any{"place": "home", "path": rel})
	if err != nil {
		return nil, fmt.Errorf("the Viewer could not open %s: %w", a.ID, err)
	}
	return map[string]any{"opened": a.ID, "place": "home", "path": rel, "window": out}, nil
}
