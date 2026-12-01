package stage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// runFiles are the only files the file route serves: a name in the URL, the file in the run's
// directory, and its type.
var runFiles = map[string]struct{ file, typ string }{
	"video":  {videoFile, "video/mp4"},
	"steps":  {stepsFile, "application/json"},
	"poster": {posterFile, "image/png"},
}

// within reports whether path is dir or inside it. Both must be clean and absolute.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (m *mod) runsDir() string { return filepath.Join(m.h.DataDir(), "runs") }

var errNoFile = errors.New("no such file")

// runFile is the real path of one of a run's files (video, steps, poster): the run must exist,
// and the file, after symlinks, must be a regular file inside the run's directory, itself
// inside the runs directory (both resolved too).
func (m *mod) runFile(ctx context.Context, id, name string) (string, string, error) {
	f, ok := runFiles[name]
	if !ok || !runIDRe.MatchString(id) {
		return "", "", errNoFile
	}
	if _, err := m.st.run(ctx, id); err != nil {
		return "", "", errNoFile
	}
	runs, err := filepath.EvalSymlinks(m.runsDir())
	if err != nil {
		return "", "", errNoFile
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(runs, id))
	if err != nil || !within(runs, dir) || dir == runs {
		return "", "", errNoFile
	}
	real, err := filepath.EvalSymlinks(filepath.Join(dir, f.file))
	if err != nil || !within(dir, real) {
		return "", "", errNoFile
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return "", "", errNoFile
	}
	return real, f.typ, nil
}

// serveFile is GET /run/{id}/{name}: video, steps or poster, with Range support
// (http.ServeContent) so the video seeks. ?download=1 saves it instead.
func (m *mod) serveFile(w http.ResponseWriter, r *http.Request) {
	id, name := r.PathValue("id"), r.PathValue("name")
	path, typ, err := m.runFile(r.Context(), id, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path) //nolint:gosec // resolved and checked to be inside the run's directory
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
	h.Set("Content-Type", typ)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=60")
	if r.URL.Query().Get("download") == "1" {
		h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="stage-%s-%s"`, id, runFiles[name].file))
	}
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// openInViewer opens a run's video in the Viewer.
//
// INTERIM, until Surface ships declared places (as modules/assets does it): the Viewer opens a
// file in one of Files' places (its ref is viewer:<place>:<path>), and the only place Studio
// can count on is Files' default "home" (the user's home directory). So the video, checked as
// for serving, is opened as a path relative to the home with viewer.open; a data directory
// outside the home is refused with a clear error. When the module can declare a place of its
// own (its runs directory), this becomes viewer.open with that place.
func (m *mod) openInViewer(ctx context.Context, id string) (map[string]any, error) {
	real, _, err := m.runFile(ctx, id, "video")
	if err != nil {
		return nil, fmt.Errorf("run %s has no video to open", id)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("there is no home directory to open the video from: %w", err)
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		realHome = home
	}
	if !within(realHome, real) {
		return nil, fmt.Errorf("the video (%s) is outside your home directory, the only Files place the Viewer can open it from until declared places land", real)
	}
	rel, err := filepath.Rel(realHome, real)
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	out, err := m.h.RunCommand(ctx, "viewer.open", map[string]any{"place": "home", "path": rel})
	if err != nil {
		return nil, fmt.Errorf("the Viewer could not open run %s: %w", id, err)
	}
	return map[string]any{"opened": id, "place": "home", "path": rel, "ref": "viewer:home:" + rel, "window": out}, nil
}
