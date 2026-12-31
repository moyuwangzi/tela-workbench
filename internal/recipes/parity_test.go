package recipes

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

type recipeCase struct {
	Engine       string         `json:"engine"`
	I            *int           `json:"i"`
	Recipe       string         `json:"recipe"`
	Config       map[string]any `json:"config"`
	Public       map[string]any `json:"public"`
	Params       model.Params   `json:"params"`
	Plan         map[string]any `json:"plan"`
	PlanError    string         `json:"plan_error"`
	Payload      map[string]any `json:"payload"`
	PayloadError string         `json:"payload_error"`
	ParamsAfter  map[string]any `json:"params_after"`
}

func copyFile(t *testing.T, src, dst string) {
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// planMap writes a Plan the way the Python code returned it (only the keys it set for that recipe).
func planMap(p *Plan) map[string]any {
	m := map[string]any{"recipe": p.Recipe.ID, "width": p.Width, "height": p.Height, "materials": p.Materials}
	if p.Materials == nil {
		m["materials"] = []Material{}
	}
	if p.Lift {
		m["lift"] = []int{p.Width * 2, p.Height * 2}
	}
	r := p.Recipe
	if r.Kind == "video" {
		switch {
		case r.WholeVideo:
			m["video_start"], m["clip_seconds"], m["source_duration"] = p.VideoStart, p.ClipSeconds, p.SourceDuration
		case r.GuideVideo:
			m["video_start"], m["guide_has_audio"] = p.VideoStart, p.GuideHasAudio
		}
		if p.TotalFrames != 0 {
			m["total_frames"] = p.TotalFrames
		}
		m["frames"], m["seconds"] = p.Frames, p.Seconds
	}
	return m
}

func generic(v any) any {
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}

// withoutBoard drops 分镜草稿, a recipe the Python version does not have.
func withoutBoard(v any) any {
	pub, _ := v.(map[string]any)
	list, _ := pub["recipes"].([]any)
	var out []any
	for _, x := range list {
		if r, _ := x.(map[string]any); r["id"] != "board" {
			out = append(out, x)
		}
	}
	pub["recipes"] = out
	return pub
}

// withoutSnapback is one difference from the Python version on purpose: for a checkpoint in a subfolder (the
// request names no model) tela serve refuses snapback=off, so it is not sent (see offSize).
func withoutSnapback(v any) any {
	body, _ := v.(map[string]any)
	opts, _ := body["options"].([]any)
	if _, named := body["model"]; named || len(opts) == 0 {
		return v
	}
	opts = slices.DeleteFunc(opts, func(o any) bool { return o == "snapback=off" })
	if body["options"] = opts; len(opts) == 0 {
		delete(body, "options")
	}
	return body
}

func TestParityRecipes(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffmpeg"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	b, err := os.ReadFile(filepath.Join(testutil.Testdata(), "parity", "recipes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []recipeCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	roots := refs.Roots{Uploads: filepath.Join(root, "uploads"), Outputs: filepath.Join(root, "outputs"), Derived: filepath.Join(root, "derived")}
	for _, d := range []string{roots.Uploads, roots.Outputs, roots.Derived} {
		os.MkdirAll(d, 0o755)
	}
	mdir := filepath.Join(testutil.Testdata(), "parity", "media")
	files, _ := os.ReadDir(mdir)
	for _, f := range files {
		copyFile(t, filepath.Join(mdir, f.Name()), filepath.Join(roots.Uploads, f.Name()))
	}
	copyFile(t, filepath.Join(mdir, "clip_5s.mp4"), filepath.Join(roots.Outputs, "take.mp4"))
	copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(roots.Derived, "frame.png"))
	copyFile(t, filepath.Join(mdir, "clip_5s.mp4"), filepath.Join(roots.Derived, "tail.mp4"))

	db, err := store.Open(filepath.Join(root, "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pl := Planner{Rules: engine.Rules{Models: modeldirs.Only(testutil.Models(t)), Settings: settings.Store{DB: db}},
		Media: &media.Tools{Dir: filepath.Dir(ffmpeg)}, Refs: roots}
	norm := strings.NewReplacer(roots.Uploads, "{u}", roots.Outputs, "{o}", roots.Derived, "{d}")
	normalize := func(v any) any {
		b, _ := json.Marshal(v)
		var out any
		json.Unmarshal([]byte(norm.Replace(string(b))), &out)
		return out
	}

	checked := 0
	for _, c := range cases {
		if c.I == nil { // an engine setup: save it and compare the public recipe list
			db.PutSetting("engine", c.Config)
			if got := withoutBoard(generic(pl.Public())); !reflect.DeepEqual(got, generic(c.Public)) {
				t.Errorf("%s: public recipes differ\n got  %v\n want %v", c.Engine, got, c.Public)
			}
			continue
		}
		name := c.Engine + "/" + c.Recipe + "#" + itoa(*c.I)
		plan, err := pl.Plan(c.Recipe, c.Params.Clone())
		switch {
		case c.PlanError != "":
			if err == nil || apperr.Message(err) != c.PlanError {
				t.Errorf("%s: plan error %v, want %q", name, err, c.PlanError)
			}
		case err != nil:
			t.Errorf("%s: plan failed: %v", name, err)
		default:
			if got := normalize(planMap(plan)); !reflect.DeepEqual(got, generic(c.Plan)) {
				t.Errorf("%s: plan\n got  %v\n want %v", name, got, c.Plan)
			}
		}

		j := &model.Job{ID: "J" + itoa(*c.I), Recipe: c.Recipe, Params: c.Params.Clone()}
		body, err := pl.Payload(j)
		switch {
		case c.PayloadError != "":
			if err == nil || apperr.Message(err) != c.PayloadError {
				t.Errorf("%s: payload error %v, want %q", name, err, c.PayloadError)
			}
		case err != nil:
			t.Errorf("%s: payload failed: %v", name, err)
		default:
			if model.ToFloat(c.Params["seed"], 7) < 0 {
				if s := body["seed"].(int64); s < 0 || s >= 1<<31 {
					t.Errorf("%s: random seed %d", name, s)
				}
				body["seed"] = "random"
			}
			want := withoutSnapback(generic(c.Payload))
			if got := withoutTuning(normalize(body)); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: payload\n got  %v\n want %v", name, got, want)
			}
			if got := normalize(j.Params); !reflect.DeepEqual(got, generic(c.ParamsAfter)) {
				t.Errorf("%s: params after\n got  %v\n want %v", name, got, c.ParamsAfter)
			}
		}
		checked++
	}
	if checked < 90 {
		t.Fatalf("only %d cases checked", checked)
	}
}

// withoutTuning drops what the Python version did not send: the timestep shift of the native models, and the
// stock negative prompt that goes with a CFG above 1.
func withoutTuning(v any) any {
	m := v.(map[string]any)
	list, ok := m["options"].([]any)
	if !ok {
		return v
	}
	keep := []any{}
	for _, o := range list {
		if s := o.(string); s != "shift=6/3" && s != "shift=3/3" && s != "prompt-neg="+DefaultNegative {
			keep = append(keep, o)
		}
	}
	if m["options"] = keep; len(keep) == 0 {
		delete(m, "options")
	}
	return m
}
