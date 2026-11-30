// Package modules_test keeps Studio's module seam: a module here imports, of Surface, only
// the module contract and the helpers beside it, as Surface's own modules do
// (module/seam_test.go in hollis-labs/surface). Everything else of Surface (the core, the
// app runner) is how an app is assembled, and a module must not come to depend on it.
package modules_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const surface = "github.com/hollis-labs/surface"

var allowed = map[string]bool{
	surface + "/module":                   true,
	surface + "/module/moduletest":        true,
	surface + "/module/tetherlink":        true,
	surface + "/module/collab":            true,
	surface + "/module/collab/collabtest": true,
}

// offending lists, for every Go file under root, the Surface imports it may not have.
func offending(t *testing.T, root string) []string {
	t.Helper()
	var bad []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "web" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if (p == surface || strings.HasPrefix(p, surface+"/")) && !allowed[p] {
				bad = append(bad, filepath.ToSlash(path)+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad
}

func TestModulesImportOnlyTheContract(t *testing.T) {
	for _, b := range offending(t, ".") {
		t.Errorf("%s: a module may import of Surface only module, module/moduletest, module/tetherlink, module/collab and module/collab/collabtest", b)
	}
}

// TestSeamCheckFindsAViolation is the check's positive control: a file that imports the
// core is reported.
func TestSeamCheckFindsAViolation(t *testing.T) {
	dir := t.TempDir()
	src := "package x\n\nimport (\n\t_ \"" + surface + "/module\"\n\t_ \"" + surface + "/core/app\"\n)\n"
	if err := writeFile(filepath.Join(dir, "x", "x.go"), src); err != nil {
		t.Fatal(err)
	}
	bad := offending(t, dir)
	if len(bad) != 1 || !strings.HasSuffix(bad[0], "imports "+surface+"/core/app") {
		t.Fatalf("got %v, want the core import reported", bad)
	}
}

func writeFile(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o600)
}
