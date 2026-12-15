// Package testutil builds the fake model folder and other fixtures the tests share.
package testutil

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Testdata is the repository's testdata/ folder.
func Testdata() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata")
}

type modelFile struct {
	Path  string         `json:"path"`
	Meta  map[string]any `json:"meta"`
	Raw   string         `json:"raw"`
	Empty bool           `json:"empty"`
}

// Models builds the fake model folder described in testdata/parity/models.json (the Python fixture
// generator builds the same one) and returns its path.
func Models(t testing.TB) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Testdata(), "parity", "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct{ Files []modelFile }
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, f := range spec.Files {
		p := filepath.Join(root, f.Path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		var data []byte
		switch {
		case f.Empty:
		case f.Raw != "":
			data = []byte(f.Raw)
		default: // a safetensors header with optional metadata
			hdr := map[string]any{}
			if f.Meta != nil {
				hdr["__metadata__"] = f.Meta
			}
			j, _ := json.Marshal(hdr)
			data = binary.LittleEndian.AppendUint64(nil, uint64(len(j)))
			data = append(data, j...)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
