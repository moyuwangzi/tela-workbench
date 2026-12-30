package prompts

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// Keyframes go to the AI numbered as tela numbers them (frames in between, then the opening, then the closing
// frame), and the prompt opens with their alignment line in time order.
func TestKeyframePrompt(t *testing.T) {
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
	for _, n := range []string{"first.png", "mid.png", "last.png"} {
		copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(roots.Uploads, n))
	}
	db, err := store.Open(filepath.Join(root, "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	os.MkdirAll(filepath.Join(root, "guides"), 0o755)
	for n, txt := range guideFiles {
		os.WriteFile(filepath.Join(root, "guides", n), []byte(txt), 0o644)
	}
	answer := "integrated_multimodal_description: [Shot 1] She turns.\n\noverall_soundscape: rain.\n\nnon_diegetic_music: N/A."
	fake := &fakeLLM{norm: strings.NewReplacer(roots.Uploads, "{u}", roots.Derived, "{d}").Replace}
	w := &Writer{LLM: fake, Guides: filepath.Join(root, "guides"), Derived: roots.Derived,
		Planner: recipes.Planner{Rules: engine.Rules{Models: modeldirs.Only(testutil.Models(t)), Settings: settings.Store{DB: db}},
			Media: &media.Tools{Dir: filepath.Dir(ffmpeg)}, Refs: roots},
		Library: func() (store.Library, error) { return store.Library{}, nil }}
	end := f2(float64(media.FramesFor(4)) / media.FPS)
	doc := &model.Project{}
	prev := &model.Shot{Text: "before"}

	for _, c := range []struct {
		name    string
		shot    model.Shot
		chained bool
		frame   string
		line    string
		images  []string
	}{
		{"all three", model.Shot{Seconds: 4, Keys: []model.ShotKey{{Src: "u:first.png", Pos: "first"}, {Src: "u:last.png", Pos: "last"}, {Src: "u:mid.png", Pos: "mid", At: 2}}},
			false, "", "Picture 2 (from Shot 1) aligns with the 0.00-second mark of the target video; Picture 1 (from Shot 1) aligns with the 2.00-second mark of the target video; Picture 3 (from Shot 1) aligns with the " + end + "-second mark",
			[]string{"{u}/mid.png", "{u}/first.png", "{u}/last.png"}},
		{"chained, asked ahead", model.Shot{Seconds: 4, Link: "chain", Keys: []model.ShotKey{{Src: "u:first.png", Pos: "first"}, {Src: "u:last.png", Pos: "last"}}},
			true, "", "Picture 1 (from Shot 1) aligns with the 0.00-second mark of the target video; Picture 2 (from Shot 1) aligns with the " + end + "-second mark",
			[]string{"{u}/last.png"}},
		{"chained, rendering", model.Shot{Seconds: 4, Link: "chain", Keys: []model.ShotKey{{Src: "u:last.png", Pos: "last"}}},
			true, filepath.Join(roots.Uploads, "first.png"), "Picture 1 (from Shot 1) aligns with the 0.00-second mark",
			[]string{"{u}/first.png", "{u}/last.png"}},
		{"opening only", model.Shot{Seconds: 4, Keys: []model.ShotKey{{Src: "u:first.png", Pos: "first"}}},
			false, "", "For the target video, at 0.00 seconds", []string{"{u}/first.png"}},
	} {
		fake.answers, fake.calls = []string{answer}, nil
		res, err := w.ShotPromptResult(context.Background(), doc, &c.shot, prev, c.chained, c.frame, false)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p := res["prompt"].(string); !strings.Contains(strings.SplitN(p, "\n", 2)[0], c.line) {
			t.Errorf("%s: first line %q, want %q", c.name, strings.SplitN(p, "\n", 2)[0], c.line)
		}
		var pics []string
		for _, p := range fake.calls[0]["parts"].([]map[string]any) {
			if img, ok := p["image"].(string); ok {
				pics = append(pics, img)
			}
		}
		if strings.Join(pics, " ") != strings.Join(c.images, " ") {
			t.Errorf("%s: pictures %v, want %v", c.name, pics, c.images)
		}
	}

	// a reference voice in a shot that carries on, with no picture of its own: the end of the shot before is
	// <Picture 1> as well as the frame it starts from
	doc.Cards = []model.Card{{ID: "v", Type: "audio", Role: "voice", Name: "Ann", Src: "u:v.wav"}}
	frame := filepath.Join(roots.Uploads, "first.png")
	for _, c := range []struct {
		name, link, frame string
		images            int
		note              string
	}{
		{"rendering", "chain", frame, 2, "<Picture 1>: card 'end of the previous shot'"},
		{"extend, rendering", "extend", frame, 2, "<Picture 1>: card 'end of the previous shot'"},
		{"asked ahead", "chain", "", 0, "belongs to a person in it, not attached here"},
	} {
		ref := "subject_definitions: <Subject 1> is the woman in <Picture 1>, speaking with <Audio 1>.\n\ndetailed_description: [Shot 1] She speaks."
		fake.answers, fake.calls = []string{ref, ref, ref}, nil
		shot := model.Shot{Seconds: 4, Link: c.link, Cards: []string{"v"}, Text: "she speaks"}
		if _, err := w.ShotPromptResult(context.Background(), doc, &shot, prev, true, c.frame, c.link == "extend"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if sent := fmt.Sprint(fake.calls[0]); !strings.Contains(sent, c.note) || strings.Count(sent, "{u}/first.png") != c.images {
			t.Errorf("%s: %s", c.name, sent)
		}
	}
}
