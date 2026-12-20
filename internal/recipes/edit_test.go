package recipes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
