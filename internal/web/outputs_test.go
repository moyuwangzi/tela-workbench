package web

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

func TestOutputsMove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need developer mode on Windows")
	}
	c := newTestServer(t)
	var v struct {
		Path, Default string
		Custom        bool
		Task          map[string]any
	}
	c.do("GET", "/api/settings/outputs", nil, &v)
	if v.Path != v.Default || v.Custom {
		t.Fatalf("start: %+v", v)
	}
	from := v.Path
	os.WriteFile(filepath.Join(from, "j1.mp4"), []byte("VIDEO"), 0o644)
	os.WriteFile(filepath.Join(from, "j1.json"), []byte("{}"), 0o644)
	to := filepath.Join(t.TempDir(), "works")

	var plan map[string]any
	if code := c.do("POST", "/api/settings/outputs/plan", map[string]any{"path": to}, &plan); code != 200 || plan["files"].(float64) != 2 {
		t.Fatalf("plan: %d %v", code, plan)
	}
	if code := c.do("POST", "/api/settings/outputs/plan", map[string]any{"path": filepath.Join(from, "inside")}, nil); code != 422 {
		t.Errorf("a folder inside the works folder: %d, want 422", code)
	}

	// refused while something waits to render
	q := &model.Job{ID: "queued1", Recipe: "t2v", Kind: "video", Status: model.Queued, Created: 1}
	c.db.InsertJob(q)
	if code := c.do("POST", "/api/settings/outputs", map[string]any{"path": to, "mode": "link"}, nil); code != 422 {
		t.Errorf("with a queued job: %d, want 422", code)
	}
	c.db.DeleteJob(q.ID)

	if code := c.do("POST", "/api/settings/outputs", map[string]any{"path": to, "mode": "link"}, &v); code != 200 {
		t.Fatalf("start: %d %+v", code, v)
	}
	deadline := time.Now().Add(5 * time.Second)
	for v.Task == nil || v.Task["phase"] == "moving" {
		if time.Now().After(deadline) {
			t.Fatalf("the move did not finish: %+v", v)
		}
		time.Sleep(20 * time.Millisecond)
		c.do("GET", "/api/settings/outputs", nil, &v)
	}
	// run by hand (not in the background): it says to restart, and holds changes until then
	if v.Task["phase"] != "restart_needed" {
		t.Fatalf("after the move: %+v", v.Task)
	}
	if st, err := os.Lstat(filepath.Join(to, "j1.mp4")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("j1.mp4 is not linked in the new folder: %v", err)
	}
	if code := c.do("POST", "/api/downloads/target", map[string]any{"to": "main"}, nil); code != 409 {
		t.Errorf("a change before the restart: %d, want 409", code)
	}
	// the setting is saved: the next start reads the new folder
	var got string
	c.db.GetSetting("outputs_dir", &got)
	if got != to {
		t.Errorf("outputs_dir = %q, want %q", got, to)
	}
}
