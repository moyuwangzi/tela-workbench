package guides

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a local stand-in for GitHub (skill) and Hugging Face (PE, with its manifest of sha256 sums)
func fakeUpstream(t *testing.T, corrupt string) {
	files := map[string]string{}
	for _, f := range skillFiles {
		files["/skill/"+f] = "skill " + f
	}
	manifest := map[string]map[string]map[string]map[string]string{}
	for _, f := range peFiles {
		body := "pe " + f
		sum := sha256.Sum256([]byte(body))
		mode := strings.Split(f, "/")[1]
		if manifest[mode] == nil {
			manifest[mode] = map[string]map[string]map[string]string{"files": {}}
		}
		manifest[mode]["files"][f] = map[string]string{"sha256": hex.EncodeToString(sum[:])}
		if f == corrupt {
			body += " (changed)"
		}
		files["/pe/"+f] = body
	}
	mb, _ := json.Marshal(manifest)
	files["/pe/prompt/manifest.json"] = string(mb)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[r.URL.Path]; ok {
			w.Write([]byte(b))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	oldS, oldP := SkillBase, PEBase
	SkillBase, PEBase = srv.URL+"/skill", srv.URL+"/pe"
	t.Cleanup(func() { SkillBase, PEBase = oldS, oldP })
}

func TestFetch(t *testing.T) {
	fakeUpstream(t, "")
	dest := t.TempDir()
	if !Missing(dest) {
		t.Fatal("empty folder should be missing files")
	}
	got, err := Fetch(context.Background(), http.DefaultClient, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8 || Missing(dest) {
		t.Fatalf("wrote %d files, missing=%v", len(got), Missing(dest))
	}
	// the names internal/prompts reads
	for _, name := range []string{"SKILL.md", "base-en.txt", "ref-en.txt", "h3_image_pe/t2i_system_prompt.txt",
		"h3_image_pe/t2i_task_prompt.txt", "h3_image_pe/edit_task_prompt.txt", "h3_image_pe/manifest.json"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Error(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "base-en.txt")); string(b) != "skill references/base-en.txt" {
		t.Errorf("base-en.txt: %q", b)
	}
}

// a file that does not match the manifest is not kept, and the set stays incomplete
func TestFetchChecksum(t *testing.T) {
	fakeUpstream(t, "prompt/t2i/task_prompt.txt")
	dest := t.TempDir()
	_, err := Fetch(context.Background(), http.DefaultClient, dest)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "h3_image_pe", "t2i_task_prompt.txt")); err == nil {
		t.Error("the bad file was kept")
	}
	if !Missing(dest) {
		t.Error("an incomplete set reports nothing missing")
	}
}
