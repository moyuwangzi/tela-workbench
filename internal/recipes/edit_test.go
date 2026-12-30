package recipes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
)

func TestEditOptions(t *testing.T) {
	root := t.TempDir()
	roots := refs.Roots{Uploads: filepath.Join(root, "u"), Outputs: filepath.Join(root, "o"), Derived: filepath.Join(root, "d")}
	os.MkdirAll(roots.Derived, 0o755)
	os.WriteFile(filepath.Join(roots.Derived, "mask_1.png"), []byte("png"), 0o644)
	pl := Planner{Refs: roots}
	plan := &Plan{Materials: []Material{{Slot: "source", Path: "/src.png", Kind: "image"}}}
	run := func(recipe string, p model.Params) (string, map[string]any) {
		body := map[string]any{"size": "1024x1024"}
		opts, err := pl.editOptions(ByID(recipe), plan, p, body, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(opts, " "), body
	}
	// 改图 at full strength: as before, no canvas, the planned size
	if got, body := run("imgedit", model.Params{"edit_strength": 1.0}); got != "" || body["size"] == nil {
		t.Errorf("imgedit free: %q %v", got, body)
	}
	if got, body := run("imgedit", model.Params{"edit_strength": 0.55}); got != "canvas=/src.png denoise=0.55" || body["size"] != nil {
		t.Errorf("imgedit light: %q %v", got, body)
	}
	mask := filepath.Join(roots.Derived, "mask_1.png")
	if got, _ := run("inpaint", model.Params{"mask_ref": "d:mask_1.png", "facefix": true}); got != "canvas=/src.png mask="+mask+maskSpec+" facefix=on" {
		t.Errorf("inpaint: %q", got)
	}
	if got, _ := run("inpaint", model.Params{"mask_ref": "d:mask_1.png", "edit_strength": 0.75}); got != "canvas=/src.png mask="+mask+maskSpec+" denoise=0.75" {
		t.Errorf("inpaint 0.75: %q", got)
	}
	// a refine pass of an edit keeps its own canvas
	if got, _ := run("inpaint", model.Params{"mask_ref": "d:mask_1.png", "canvas_ref": "o:x.png"}); got != "" {
		t.Errorf("refine pass: %q", got)
	}
}

// A reference exactly as large as the output would switch Ideogram's snapback on: it goes in a little larger.
func TestOffSize(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffmpeg"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	tools := &media.Tools{Dir: filepath.Dir(ffmpeg)}
	dir := t.TempDir()
	src, out := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	if err := tools.FFmpeg(time.Minute, "-f", "lavfi", "-i", "color=c=red:s=320x192", "-frames:v", "1", src); err != nil {
		t.Fatal(err)
	}
	pl := Planner{Media: tools}
	for _, c := range []struct{ size, want string }{{"640x384", src}, {"320x192", out}, {"192x320", out}} {
		got, err := pl.offSize(src, c.size, out)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.size, got, err, c.want)
		}
	}
	if info, err := tools.Probe(out); err != nil || info.Width != 322 || info.Height != 194 {
		t.Errorf("grown: %+v %v", info, err)
	}
}
