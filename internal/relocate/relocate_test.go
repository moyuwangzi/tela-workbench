package relocate

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func works(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "outputs")
	os.MkdirAll(filepath.Join(dir, "film_1"), 0o755)
	for name, body := range map[string]string{"a.mp4": "AAAA", "a.json": "{}", "b.png": "BB", "film_1/cut.mp4": "CUT"} {
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
	}
	return dir
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestMove(t *testing.T) {
	from := works(t)
	to := filepath.Join(t.TempDir(), "new", "works")
	p, err := NewPlan(from, to, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Files != 4 || p.Bytes != 11 {
		t.Errorf("plan: %d files %d bytes", p.Files, p.Bytes)
	}
	var prog Progress
	if err := p.Prepare(Move, &prog); err != nil {
		t.Fatal(err)
	}
	p.Finish(Move)
	if read(t, filepath.Join(to, "a.mp4")) != "AAAA" || read(t, filepath.Join(to, "film_1", "cut.mp4")) != "CUT" {
		t.Error("files not in the new folder")
	}
	if ents, _ := os.ReadDir(from); len(ents) != 0 {
		t.Errorf("the old folder still holds %d entries", len(ents))
	}
	if prog.Files.Load() != 4 || prog.Bytes.Load() != 11 {
		t.Errorf("progress %d files %d bytes", prog.Files.Load(), prog.Bytes.Load())
	}
}

func TestLinkThenBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need developer mode on Windows")
	}
	from := works(t)
	to := filepath.Join(t.TempDir(), "linked")
	p, _ := NewPlan(from, to, nil)
	if err := p.Prepare(Link, &Progress{}); err != nil {
		t.Fatal(err)
	}
	p.Finish(Link)
	if st, err := os.Lstat(filepath.Join(to, "a.mp4")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("a.mp4 is not a link: %v", err)
	}
	if read(t, filepath.Join(to, "a.mp4")) != "AAAA" || read(t, filepath.Join(from, "a.mp4")) != "AAAA" {
		t.Error("the files should stay where they were, reachable from the new folder")
	}

	// a new work written to the new folder, then everything back to the first folder with a move: the
	// links resolve to files that are there already, the new one moves
	os.WriteFile(filepath.Join(to, "c.mp4"), []byte("NEW"), 0o644)
	back, err := NewPlan(to, from, nil)
	if err != nil {
		t.Fatalf("back to the first folder: %v", err)
	}
	if err := back.Prepare(Move, &Progress{}); err != nil {
		t.Fatal(err)
	}
	back.Finish(Move)
	if read(t, filepath.Join(from, "c.mp4")) != "NEW" || read(t, filepath.Join(from, "a.mp4")) != "AAAA" {
		t.Error("after moving back")
	}
	if ents, _ := os.ReadDir(to); len(ents) != 0 {
		t.Errorf("links left in the second folder: %d", len(ents))
	}

	// deleting a work that is a link frees the real file too
	again, _ := NewPlan(from, to, nil)
	again.Prepare(Link, &Progress{})
	if err := RemoveWork(filepath.Join(to, "b.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(from, "b.png")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the file behind the link was not removed")
	}
}

// A failure part way undoes what was done: the old folder is as it was.
func TestUndo(t *testing.T) {
	from := works(t)
	to := filepath.Join(t.TempDir(), "to")
	p, _ := NewPlan(from, to, nil)
	p.Entries = append(p.Entries, Entry{Name: "missing.mp4", Real: filepath.Join(from, "missing.mp4"), Files: 1})
	if err := p.Prepare(Move, &Progress{}); err == nil {
		t.Fatal("a missing file should fail the move")
	}
	for _, name := range []string{"a.mp4", "b.png", "film_1/cut.mp4"} {
		if _, err := os.Stat(filepath.Join(from, name)); err != nil {
			t.Errorf("%s not back in the old folder: %v", name, err)
		}
	}
	if ents, _ := os.ReadDir(to); len(ents) != 0 {
		t.Errorf("the new folder keeps %d entries after the undo", len(ents))
	}
}

func TestPlanRefuses(t *testing.T) {
	from := works(t)
	busy := t.TempDir()
	os.WriteFile(filepath.Join(busy, "a.mp4"), []byte("other"), 0o644)
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	for name, to := range map[string]string{
		"same": from, "inside": filepath.Join(from, "sub"), "parent": filepath.Dir(from),
		"name taken": busy, "a file": file, "relative": "rel/dir",
	} {
		var ue UserError
		if _, err := NewPlan(from, to, nil); !errors.As(err, &ue) {
			t.Errorf("%s: %v, want a UserError", name, err)
		}
	}
	// a folder with other files (no clash) is fine
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o644)
	if _, err := NewPlan(from, other, nil); err != nil {
		t.Errorf("a folder without clashes: %v", err)
	}
}
