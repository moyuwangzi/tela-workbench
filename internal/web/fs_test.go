package web

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestBrowseDirs(t *testing.T) {
	c := newTestServer(t)
	root := t.TempDir()
	for _, d := range []string{"ComfyUI/models/loras", "ComfyUI/custom_nodes", "plain", ".hidden", "Zeta"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "a-file.txt"), []byte("x"), 0o644)
	os.Symlink(filepath.Join(root, "plain"), filepath.Join(root, "link-to-plain"))

	type listing struct {
		Path   string `json:"path"`
		Parent string `json:"parent"`
		Models bool   `json:"models"`
		Dirs   []struct {
			Name   string `json:"name"`
			Path   string `json:"path"`
			Models bool   `json:"models"`
		} `json:"dirs"`
		Places []struct {
			Kind string `json:"kind"`
			Path string `json:"path"`
		} `json:"places"`
	}
	get := func(q url.Values) (listing, int) {
		var l listing
		code := c.do("GET", "/api/fs/dirs?"+q.Encode(), nil, &l)
		return l, code
	}

	l, code := get(url.Values{"path": {root}})
	if code != 200 || l.Path != root || l.Parent != filepath.Dir(root) || !l.Models { // it holds ComfyUI/models
		t.Fatalf("listing %s: %d %+v", root, code, l)
	}
	var names []string
	for _, d := range l.Dirs {
		names = append(names, d.Name)
		if d.Name == "ComfyUI" && !d.Models {
			t.Errorf("ComfyUI/ is not marked as holding a models folder")
		}
		if d.Name == "plain" && d.Models {
			t.Errorf("plain/ is marked as a models folder")
		}
	}
	if want := []string{"ComfyUI", "link-to-plain", "plain", "Zeta"}; len(names) != len(want) || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] || names[3] != want[3] {
		t.Errorf("subfolders %v, want %v (no files, no hidden ones, sorted ignoring case)", names, want)
	}
	if l, _ := get(url.Values{"path": {root}, "hidden": {"1"}}); len(l.Dirs) != 5 {
		t.Errorf("with hidden=1: %d folders, want 5", len(l.Dirs))
	}
	if l, _ := get(url.Values{"path": {filepath.Join(root, "ComfyUI", "models")}}); !l.Models {
		t.Errorf("the models folder itself is not marked usable")
	}
	if l, _ := get(url.Values{"path": {filepath.Join(root, "plain")}}); l.Models || len(l.Dirs) != 0 {
		t.Errorf("plain/: %+v", l)
	}
	if l, code := get(url.Values{}); code != 200 || len(l.Places) == 0 || l.Places[0].Kind != "home" {
		t.Errorf("no path: %d %+v", code, l)
	}
	for _, bad := range []string{filepath.Join(root, "missing"), filepath.Join(root, "a-file.txt"), "relative/dir"} {
		if _, code := get(url.Values{"path": {bad}}); code != 422 {
			t.Errorf("%s: %d, want 422", bad, code)
		}
	}
}
