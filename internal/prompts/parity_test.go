package prompts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

// fakeLLM records every request and answers from a list (the last answer repeats).
type fakeLLM struct {
	answers []string
	calls   []map[string]any
	norm    func(string) string
}

func (f *fakeLLM) Chat(_ context.Context, system string, parts []llm.Part, temperature *float64, maxTokens *int) (string, error) {
	var ps []map[string]any
	missing := false
	for _, p := range parts {
		if p.Image != "" {
			ps = append(ps, map[string]any{"image": f.norm(p.Image)})
			if _, err := os.Stat(p.Image); err != nil {
				missing = true
			}
		} else {
			ps = append(ps, map[string]any{"text": p.Text})
		}
	}
	call := map[string]any{"system": system, "parts": ps, "temperature": nil, "max_tokens": nil}
	if temperature != nil {
		call["temperature"] = *temperature
	}
	if maxTokens != nil {
		call["max_tokens"] = *maxTokens
	}
	f.calls = append(f.calls, call)
	if missing {
		return "", llm.Error("picture missing")
	}
	a := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	return a, nil
}

type promptCase struct {
	Answers []string         `json:"answers"`
	Result  any              `json:"result"`
	Error   string           `json:"error"`
	Calls   []map[string]any `json:"calls"`
	// recipes
	Engine     string              `json:"engine"`
	Guides     bool                `json:"guides"`
	PE         bool                `json:"pe"`
	Recipe     string              `json:"recipe"`
	Idea       string              `json:"idea"`
	Inputs     map[string][]string `json:"inputs"`
	Seconds    float64             `json:"seconds"`
	Sound      string              `json:"sound"`
	VideoStart float64             `json:"video_start"`
	Aspect     string              `json:"aspect"`
	// director
	Kind     string      `json:"kind"`
	Story    string      `json:"story"`
	Total    float64     `json:"total"`
	Count    *int        `json:"count"`
	Shot     *model.Shot `json:"shot"`
	Prev     *model.Shot `json:"prev"`
	Chained  bool        `json:"chained"`
	Frame    *string     `json:"frame"`
	Extend   bool        `json:"extend"`
	Lang     string      `json:"lang"`
	Ideogram bool        `json:"ideogram"`
}

var engines = map[string]string{
	"user": `{"fl2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none", "styles": []},
		"ref2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none", "styles": []},
		"image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "none", "styles": []}}`,
	"native": `{"fl2va": {"checkpoint": "minimax_h3_fl2va_int8.safetensors", "lora": "pika_h3_6step.safetensors", "styles": []},
		"ref2va": {"checkpoint": "minimax_h3_ref2va_int8.safetensors", "lora": "none", "styles": []},
		"image": {"checkpoint": "minimax_h3_image_int8.safetensors", "lora": "none", "styles": []}}`,
	"video_only": `{"fl2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
		"ref2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
		"image": {"checkpoint": "", "lora": "none", "styles": []}}`,
}

var guideFiles = map[string]string{"SKILL.md": "SKILL TEXT", "base-en.txt": "BASE GUIDE", "ref-en.txt": "REF GUIDE"}
var peTexts = map[string]string{"t2i_system_prompt.txt": "  T2I SYSTEM  \n", "t2i_task_prompt.txt": "Expand {} please, keep {{braces}}.",
	"edit_task_prompt.txt": "EDIT TASK"}

const libraryJSON = `{
  "actor": [{"id": "a1", "name": "Lily", "note": "red coat", "created": 1, "updated": 1,
             "items": [{"id": "i1", "src": "u:pic_916.png", "type": "image", "label": "front"},
                       {"id": "i2", "src": "u:voice.wav", "type": "audio", "label": "voice"}]},
            {"id": "a2", "name": "Tom", "note": "", "created": 1, "updated": 1, "items": []}],
  "scene": [{"id": "s1", "name": "Alley", "note": "rainy night", "created": 1, "updated": 1,
             "items": [{"id": "i3", "src": "u:pic_169.jpg", "type": "image", "label": ""}]}],
  "prop": []}`

const projectJSON = `{"id": "p1", "title": "短片", "style": "", "logline": "A girl finds a cat.", "story": "", "aspect": "9:16",
  "cards": [{"id": "c1", "type": "image", "src": "u:pic_916.png", "name": "Look", "role": "style", "note": "film grain"},
            {"id": "c2", "type": "audio", "src": "u:voice.wav", "name": "Song", "role": "music", "note": ""},
            {"id": "c3", "type": "audio", "src": "u:voice.wav", "name": "Thunder", "role": "sound", "note": "far away"},
            {"id": "c4", "type": "image", "src": "u:pic_169.jpg", "name": "Old", "role": "character", "note": ""}],
  "cast": {"actor": ["a1", "a2"], "scene": ["s1"], "prop": []}, "shots": []}`

func copyFile(t *testing.T, src, dst string) {
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func generic(v any) any {
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}

func TestParityPrompts(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffmpeg"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	b, err := os.ReadFile(filepath.Join(testutil.Testdata(), "parity", "prompts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Recipes, Director []promptCase }
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	roots := refs.Roots{Uploads: filepath.Join(root, "uploads"), Outputs: filepath.Join(root, "outputs"), Derived: filepath.Join(root, "derived")}
	guides := filepath.Join(root, "guides")
	for _, d := range []string{roots.Uploads, roots.Outputs, roots.Derived} {
		os.MkdirAll(d, 0o755)
	}
	mdir := filepath.Join(testutil.Testdata(), "parity", "media")
	files, _ := os.ReadDir(mdir)
	for _, f := range files {
		copyFile(t, filepath.Join(mdir, f.Name()), filepath.Join(roots.Uploads, f.Name()))
	}
	copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(roots.Derived, "frame.png"))
	db, err := store.Open(filepath.Join(root, "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var lib store.Library
	if err := json.Unmarshal([]byte(libraryJSON), &lib); err != nil {
		t.Fatal(err)
	}
	norm := strings.NewReplacer(roots.Uploads, "{u}", roots.Outputs, "{o}", roots.Derived, "{d}", guides, "{g}")
	fake := &fakeLLM{norm: norm.Replace}
	w := &Writer{LLM: fake, Guides: guides, Derived: roots.Derived,
		Planner: recipes.Planner{Rules: engine.Rules{Models: modeldirs.Only(testutil.Models(t)), Settings: settings.Store{DB: db}},
			Media: &media.Tools{Dir: filepath.Dir(ffmpeg)}, Refs: roots},
		Library: func() (store.Library, error) { return lib, nil }}

	setGuides := func(on, pe bool) {
		os.RemoveAll(guides)
		os.MkdirAll(guides, 0o755)
		if on {
			for n, s := range guideFiles {
				os.WriteFile(filepath.Join(guides, n), []byte(s), 0o644)
			}
		}
		if pe {
			os.MkdirAll(filepath.Join(guides, "h3_image_pe"), 0o755)
			for n, s := range peTexts {
				os.WriteFile(filepath.Join(guides, "h3_image_pe", n), []byte(s), 0o644)
			}
		}
	}
	clearDerived := func() {
		list, _ := os.ReadDir(roots.Derived)
		for _, f := range list {
			if f.Name() != "frame.png" {
				os.Remove(filepath.Join(roots.Derived, f.Name()))
			}
		}
	}
	setEngine := func(name string) {
		var cfg any
		json.Unmarshal([]byte(engines[name]), &cfg)
		if err := db.PutSetting("engine", cfg); err != nil {
			t.Fatal(err)
		}
	}
	compare := func(name string, c promptCase, got any, err error) {
		t.Helper()
		if c.Error != "" {
			switch {
			case err == nil:
				t.Errorf("%s: no error, want %q", name, c.Error)
			case strings.HasPrefix(c.Error, "could not convert"): // a Python ValueError: any error will do
			case apperr.Message(err) != reworded(c.Error):
				t.Errorf("%s: error %q, want %q", name, apperr.Message(err), reworded(c.Error))
			}
		} else if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if g := generic(got); !reflect.DeepEqual(g, generic(c.Result)) {
			t.Errorf("%s: result\n got  %v\n want %v", name, g, c.Result)
		}
		gotCalls, wantCalls := generic(fake.calls), generic(c.Calls)
		if !reflect.DeepEqual(gotCalls, wantCalls) {
			gl, _ := gotCalls.([]any)
			wl, _ := wantCalls.([]any)
			if len(gl) != len(wl) {
				t.Errorf("%s: %d AI calls, want %d", name, len(gl), len(wl))
				return
			}
			for i := range gl {
				if !reflect.DeepEqual(gl[i], wl[i]) {
					t.Errorf("%s: call %d differs\n got  %s\n want %s", name, i, firstDiff(gl[i], wl[i]), firstDiff(wl[i], gl[i]))
				}
			}
		}
	}
	start := func(answers []string) {
		fake.answers, fake.calls = append([]string{}, answers...), nil
	}
	ctx := context.Background()

	for i, c := range fixture.Recipes {
		setEngine(c.Engine)
		setGuides(c.Guides, c.PE)
		clearDerived()
		start(c.Answers)
		res, err := w.ForRecipe(ctx, c.Recipe, c.Idea, c.Inputs, c.Seconds, c.Sound, c.VideoStart, c.Aspect, Inpaint{})
		compare(fmt.Sprintf("%s/pe=%v/guides=%v/%s#%d", c.Engine, c.PE, c.Guides, c.Recipe, i), c, res, err)
	}

	setEngine("native")
	setGuides(true, false)
	for i, c := range fixture.Director {
		var doc model.Project
		json.Unmarshal([]byte(projectJSON), &doc)
		start(c.Answers)
		name := fmt.Sprintf("%s#%d", c.Kind, i)
		var res any
		var err error
		switch c.Kind {
		case "split":
			count := 0
			if c.Count != nil {
				count = *c.Count
			}
			res, err = w.SplitStory(ctx, &doc, c.Story, c.Total, count)
		case "shot":
			frame := ""
			if c.Frame != nil {
				frame = filepath.Join(roots.Derived, *c.Frame)
			}
			res, err = w.ShotPromptResult(ctx, &doc, c.Shot, c.Prev, c.Chained, frame, c.Extend)
		case "analyze":
			res, err = w.AnalyzeCard(ctx, filepath.Join(roots.Uploads, "pic_916.png"), c.Lang)
		case "frame_edit":
			var p string
			p, err = w.FrameEditPrompt(ctx, c.Idea, filepath.Join(roots.Derived, "frame.png"), c.Ideogram)
			if err == nil {
				want, _ := c.Result.(map[string]any)
				c.Result = want["prompt"]
				res = p
			}
		}
		compare(name, c, res, err)
	}
	t.Logf("%d recipe cases, %d director cases", len(fixture.Recipes), len(fixture.Director))
}

// firstDiff shows where a call differs (the system prompts are long).
func firstDiff(a, b any) string {
	ma, _ := a.(map[string]any)
	mb, _ := b.(map[string]any)
	for _, k := range []string{"system", "temperature", "max_tokens", "parts"} {
		if !reflect.DeepEqual(ma[k], mb[k]) {
			sa, _ := json.Marshal(ma[k])
			sb, _ := json.Marshal(mb[k])
			i := 0
			for i < len(sa) && i < len(sb) && sa[i] == sb[i] {
				i++
			}
			from := max(0, i-80)
			return fmt.Sprintf("%s: …%s", k, string(sa[from:min(len(sa), i+120)]))
		}
	}
	return ""
}

// reworded maps an old message to its deliberate new wording (the old one named a script that is gone).
func reworded(old string) string {
	if name, ok := strings.CutPrefix(old, "缺少官方 prompt 指南 "); ok {
		if name, ok := strings.CutSuffix(name, "，请先运行 scripts/fetch_prompt_guides.sh"); ok {
			return "缺少官方 prompt 指南 " + name + "：工作台启动时会自动下载，检查网络后重新打开工作台，或运行 workbench fetch-guides"
		}
	}
	return old
}
