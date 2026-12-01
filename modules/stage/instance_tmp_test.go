package stage

import (
	"os"
	"testing"
)

func TestWithTmpReplacesInherited(t *testing.T) {
	got := withTmp([]string{"A=1", "TMPDIR=/elsewhere", "B=2"}, "/run/root/tmp")
	n := 0
	for _, kv := range got {
		if len(kv) >= 7 && kv[:7] == "TMPDIR=" {
			n++
			if kv != "TMPDIR=/run/root/tmp" {
				t.Fatalf("TMPDIR %q", kv)
			}
		}
	}
	if n != 1 || len(got) != 3 {
		t.Fatalf("env %v", got)
	}
}

func TestRemoveChromeTmpOnlyOwnDirs(t *testing.T) {
	own, err := os.MkdirTemp("", chromeTmpPrefix)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir() // not directly in the temp dir with the prefix
	removeChromeTmp(other)
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("removed a dir it did not make: %v", err)
	}
	removeChromeTmp(own)
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatalf("own dir left: %v", err)
	}
}
