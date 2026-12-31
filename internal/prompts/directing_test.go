package prompts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

func directed(t *testing.T) (*Writer, *fakeLLM) {
	dir := t.TempDir()
	for n, txt := range guideFiles {
		os.WriteFile(filepath.Join(dir, n), []byte(txt), 0o644)
	}
	fake := &fakeLLM{norm: func(s string) string { return s }}
	return &Writer{LLM: fake, Guides: dir, Directing: true, Library: func() (store.Library, error) { return store.Library{}, nil }}, fake
}

func answer(body string) string {
	return "integrated_multimodal_description: [Shot 1] " + body + "\n\noverall_soundscape: rain.\n\nnon_diegetic_music: N/A."
}

// The chosen look, the time budget and the shots around it reach the AI; an answer in another look, with a
// changed line or far too long is repaired once.
func TestDirectedShot(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Skill: "anime-flat", Style: "黄昏", Shots: []model.Shot{{ID: "a", Text: "before"},
		{ID: "b", Seconds: 5, Text: "她回头", Dialogue: "小雨（小声）：停了，走吧！"}, {ID: "c", Text: "她跑开"}}}
	good := answer("Flat 2D anime, no photorealistic shading. She (S1) says <d>[Chinese] 停了。走吧</d>")
	fake.answers = []string{answer("Live-action, cinematic. She says <d>[Chinese] 雨停了</d> " + strings.Repeat("word ", 300)), good}
	res, err := w.ShotPromptResult(context.Background(), doc, &doc.Shots[1], &doc.Shots[0], false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != 2 || res["prompt"] != good || len(res["problems"].([]string)) != 0 || res["retried"] != true {
		t.Fatalf("%d calls, %v", len(fake.calls), res)
	}
	skill, _ := skills.Get("anime-flat")
	system, user := fake.calls[0]["system"].(string), fake.calls[0]["parts"].([]map[string]any)[0]["text"].(string)
	for _, want := range []string{"at most 2 action beats", skill.Shot, skill.Sound, "OFFICIAL SKILL"} {
		if !strings.Contains(system, want) {
			t.Errorf("system lacks %q", want)
		}
	}
	for _, want := range []string{skill.Look, "The user adds: 黄昏", "Previous shot: before", "only end where it can begin): 她跑开"} {
		if !strings.Contains(user, want) {
			t.Errorf("user lacks %q", want)
		}
	}
	fix := fake.calls[1]["parts"].([]map[string]any)[0]["text"].(string)
	for _, want := range []string{"live-action", "停了，走吧！", "描述太长"} {
		if !strings.Contains(fix, want) {
			t.Errorf("repair lacks %q", want)
		}
	}
}

// Without a look or style nothing claims live action any more; lines that cannot fit are only reported.
func TestDirectedWithoutLook(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Shots: []model.Shot{{ID: "a", Seconds: 2, Text: "x", Dialogue: "Ann: one two three four five six seven eight nine ten"}}}
	fake.answers = []string{answer("<d>[English] One two three four five six seven eight nine ten.</d>")}
	res, err := w.ShotPromptResult(context.Background(), doc, &doc.Shots[0], nil, false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if p := res["problems"].([]string); len(fake.calls) != 1 || len(p) != 1 || !strings.Contains(p[0], "这一镜只有 2.3 秒") {
		t.Errorf("%d calls, %v", len(fake.calls), res["problems"])
	}
	if user := fake.calls[0]["parts"].([]map[string]any)[0]["text"].(string); strings.Contains(user, "live-action") || !strings.Contains(user, "not set: take it from") {
		t.Error(user)
	}
}

// A camera move the text asks for must be written, and not taken back by a picture that "stays still".
func TestCameraProblems(t *testing.T) {
	for _, c := range []struct{ body, wish, want string }{
		{"The camera pushes in with large amplitude from her waist to her face while she holds her pose.", "镜头推近她的脸", ""},
		{"The camera pushes in slowly from her waist to her face.", "镜头推近她的脸", "没有写运镜的幅度"},
		{"The camera pushes in with medium amplitude at slow speed.", "镜头推近", "推拉幅度写得不够"},
		{"The camera pushes in with medium amplitude at slow speed.", "镜头稍微推近", ""},
		{"The camera pans right with medium amplitude.", "镜头横移，推到门口", ""},
		{"The camera pushes in slowly while the rest of the drawing stays still.", "镜头推近", "drawing stays still"},
		{"The camera holds a static shot. She blinks.", "镜头缓慢推进", "没有写出要求的运镜"},
		{"The camera pushes in with small amplitude at slow speed.", "镜头缓慢推近", "写得太小"},
		{"The camera pushes in with small amplitude at slow speed.", "镜头轻微推近", ""},
		{"The camera pushes in with small amplitude at slow speed.", "她坐着", ""},
		{"The camera holds a static shot. The background stays still.", "她坐着", ""},
		{"A slow pan reveals the street; the frame glides to the right.", "slow pan to the right", ""},
	} {
		got := strings.Join(cameraProblems(answer(c.body), c.wish), " ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: %q, want %q", c.body, got, c.want)
		}
	}
}

// The AI chooses from the list, by the user's words, the story and the shots; an unknown answer is asked again once.
func TestPickLook(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Story: "旧故事", Style: "胶片感", Shots: []model.Shot{{Text: "雨夜街头", Dialogue: "小满：走吧"}}}
	fake.answers = []string{`{"look": "oil painting", "reason": "x"}`, "```json\n{\"look\": \"live-cinema\", \"reason\": \"用户想要胶片感\"}\n```"}
	got, err := w.PickLook(context.Background(), doc, "新故事", "en")
	if err != nil || got.Skill != "live-cinema" || got.Why != "用户想要胶片感" || len(fake.calls) != 2 {
		t.Fatalf("%+v %v, %d calls", got, err, len(fake.calls))
	}
	system, user := fake.calls[0]["system"].(string), fake.calls[0]["parts"].([]map[string]any)[0]["text"].(string)
	for _, s := range skills.All() {
		if !strings.Contains(system, "- "+s.ID+": ") {
			t.Errorf("%s is not offered", s.ID)
		}
	}
	if !strings.Contains(system, "sentence in English") {
		t.Error("the reason is not in the interface language")
	}
	for _, want := range []string{"胶片感", "新故事", "雨夜街头", "走吧"} {
		if !strings.Contains(user, want) {
			t.Errorf("the AI does not see %q", want)
		}
	}
	fake.answers = []string{"no", "{}"}
	if _, err := w.PickLook(context.Background(), doc, "", "zh"); err == nil {
		t.Error("an unusable answer passed")
	}
	if _, err := w.PickLook(context.Background(), &model.Project{}, "", "zh"); err == nil {
		t.Error("nothing to choose by")
	}
}

func TestSpokenLines(t *testing.T) {
	for in, want := range map[string]string{
		"姐（电话）：反正你一天到晚，家门都不出一下。 弟：不是，我这叫居家办公……": "反正你一天到晚，家门都不出一下。|不是，我这叫居家办公……",
		"小雨: 停了。\n\n阿明（小声）：走吧":                  "停了。|走吧",
		"Ann: Hi there. Tom (off): Hello!":      "Hi there.|Hello!",
		"没有名字的一句话，10:30 见":                      "没有名字的一句话，10:30 见",
		"":                                      "",
	} {
		if got := strings.Join(spokenLines(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDirectedSplit(t *testing.T) {
	w, fake := directed(t)
	doc := &model.Project{Skill: "live-cinema"}
	fake.answers = []string{`{"logline":"x","shots":[{"title":"a","seconds":3,"text":"t","dialogue":"小雨: 一二三四五六七八九十一二三四五六七八九十一二三四五六七","cards":[],"link":"cut"}]}`}
	res, err := w.SplitStory(context.Background(), doc, "story", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s := res["shots"].([]SplitShot); s[0].Seconds != 7 { // 27 characters: 6 s, and half a second to breathe
		t.Errorf("seconds %d", s[0].Seconds)
	}
	skill, _ := skills.Get("live-cinema")
	if sys := fake.calls[0]["system"].(string); !strings.Contains(sys, skill.Storyboard) || !strings.HasPrefix(sys, tx.SplitSystem) {
		t.Error("the look's storyboard rules are missing")
	}
}

// The 视频 page checks the camera move the idea asks for as well.
func TestRecipeCamera(t *testing.T) {
	w, fake := directed(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w.Planner = recipes.Planner{Rules: engine.Rules{Models: modeldirs.Only(testutil.Models(t)), Settings: settings.Store{DB: db}}}
	weak := answer("[Shot 1] She waits. The camera pushes in with small amplitude to her face.")
	good := answer("[Shot 1] She waits. The camera pushes in with large amplitude to her face.")
	fake.answers = []string{weak, good}
	res, err := w.ForRecipe(context.Background(), "t2v", "她在等车，镜头缓慢推近到她的脸", map[string][]string{}, 5, "generate", 0, "16:9", Inpaint{})
	if err != nil {
		t.Fatal(err)
	}
	if res["retried"] != true || len(fake.calls) != 2 || !strings.Contains(res["prompt"].(string), "large amplitude") {
		t.Errorf("%d calls, %v", len(fake.calls), res)
	}
}
