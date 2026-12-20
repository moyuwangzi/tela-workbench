package prompts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// 局部重绘: the AI gets the mask as the last picture, and with 细节放大重画 it is told to describe the painted part
// alone (a whole-scene prompt painted a second face into the close-up crop on a real GPU).
func TestInpaintPrompt(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffmpeg"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	root := t.TempDir()
	roots := refs.Roots{Uploads: filepath.Join(root, "uploads"), Outputs: filepath.Join(root, "outputs"), Derived: filepath.Join(root, "derived")}
	for _, d := range []string{roots.Uploads, roots.Outputs, roots.Derived} {
		os.MkdirAll(d, 0o755)
	}
	mdir := filepath.Join(testutil.Testdata(), "parity", "media")
	copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(roots.Uploads, "pic.png"))
	copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(roots.Derived, "mask_ab12.png"))
	db, err := store.Open(filepath.Join(root, "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fake := &fakeLLM{norm: strings.NewReplacer(roots.Uploads, "{u}", roots.Derived, "{d}").Replace,
		answers: []string{`{"expanded_caption": "Close-up of two hands holding white tulips.", "target_aspect_ratio": "9:16"}`}}
	w := &Writer{LLM: fake, Guides: filepath.Join(root, "guides"), Derived: roots.Derived,
		Planner: recipes.Planner{Rules: engine.Rules{Models: modeldirs.Only(testutil.Models(t)), Settings: settings.Store{DB: db}},
			Media: &media.Tools{Dir: filepath.Dir(ffmpeg)}, Refs: roots},
		Library: func() (store.Library, error) { return store.Library{}, nil }}
	inputs := map[string][]string{"source": {"u:pic.png"}}

	for _, closeUp := range []bool{false, true} {
		fake.calls = nil
		if _, err := w.ForRecipe(context.Background(), "inpaint", "flowers instead of the cup", inputs, 5, "none", 0, "auto",
			Inpaint{Mask: "d:mask_ab12.png", CloseUp: closeUp}); err != nil {
			t.Fatal(err)
		}
		if len(fake.calls) != 1 {
			t.Fatalf("close-up %v: %d AI calls", closeUp, len(fake.calls))
		}
		call := fake.calls[0]
		var pics []string
		for _, p := range call["parts"].([]map[string]any) {
			if img, ok := p["image"].(string); ok {
				pics = append(pics, img)
			}
		}
		if len(pics) != 2 || pics[1] != "{d}/mask_ab12.png" {
			t.Errorf("close-up %v: pictures %v, want the mask last", closeUp, pics)
		}
		system := call["system"].(string)
		if got := strings.Contains(system, "CLOSE-UP INPAINT"); got != closeUp {
			t.Errorf("close-up %v: close-up rules in the system prompt = %v", closeUp, got)
		}
		if !strings.Contains(system, "LAST attached image") {
			t.Errorf("close-up %v: the system prompt does not explain the mask", closeUp)
		}
	}
}
